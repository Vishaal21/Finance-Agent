package controller

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"portfoliolens/backend/internal/broker"
	"portfoliolens/backend/internal/broker/angelone"
	"portfoliolens/backend/internal/repository"
	"portfoliolens/backend/internal/service"
)

const (
	accountPrefix       = "/api/account/"
	accountCookie       = "portfolio_lens_account"
	brokerBrowserCookie = "portfolio_lens_broker_browser"
	accountLifetime     = 8 * time.Hour
	appTokenIssuer      = "portfolio-lens"
)

type accountResponse struct {
	Enabled  bool   `json:"enabled"`
	Email    string `json:"email,omitempty"`
	Username string `json:"username,omitempty"`
	Saved    bool   `json:"saved"`
	Error    string `json:"error,omitempty"`
}

type accountSession struct {
	mu          sync.Mutex
	user        repository.User
	expires     time.Time
	revoked     bool
	connection  service.Connection
	broker      http.Handler
	savedBroker service.SavedAngelOne
}

type accountRoutes struct {
	accounts   *service.Accounts
	client     *angelone.Client
	address    string
	mu         sync.Mutex
	sessions   map[string]*accountSession
	signingKey [32]byte
}

func RegisterAccountRoutes(router *http.ServeMux, accounts *service.Accounts, client *angelone.Client, address string, questions service.Questions) error {
	if accounts == nil {
		router.HandleFunc("GET "+accountPrefix+"status", func(w http.ResponseWriter, r *http.Request) {
			writeAccount(w, http.StatusOK, accountResponse{})
		})
		connection := &service.Connection{}
		router.Handle(angelOnePrefix, newAngelOne(client, address, connection, ""))
		registerQuestionRoute(router, address, questions, connection)
		return nil
	}

	a := &accountRoutes{accounts: accounts, client: client, address: address, sessions: make(map[string]*accountSession)}
	if _, err := rand.Read(a.signingKey[:]); err != nil {
		return err
	}
	account := http.NewServeMux()
	account.HandleFunc("GET "+accountPrefix+"status", a.status)
	account.HandleFunc("POST "+accountPrefix+"register", a.authenticate(true))
	account.HandleFunc("POST "+accountPrefix+"sign-in", a.authenticate(false))
	account.HandleFunc("POST "+accountPrefix+"sign-out", a.signOut)
	account.HandleFunc("GET "+accountPrefix+"broker-setup", a.requireSession(a.brokerSetup))
	account.HandleFunc("POST "+accountPrefix+"broker-setup", a.requireSession(a.brokerSetup))
	account.HandleFunc("DELETE "+accountPrefix+"broker-setup", a.requireSession(a.brokerSetup))
	a.registerConversations(account, questions)
	registerQuestionRoute(router, address, questions, nil)
	router.Handle(accountPrefix, localBrowser(account, address, true))
	router.Handle(angelOnePrefix, localBrowser(a.requireSession(func(w http.ResponseWriter, r *http.Request, session *accountSession, key string) {
		if r.Method == http.MethodGet && r.URL.Path == angelOnePrefix+"status" {
			session.connection.Restore(r.Context(), key, session.savedBroker.Resume)
		}
		if r.Method == http.MethodPost && r.URL.Path == angelOnePrefix+"disconnect" {
			err := session.savedBroker.Forget(r.Context())
			if err != nil && !errors.Is(err, broker.ErrBroker) {
				view := session.connection.View(key)
				view.Err = err
				writeConnection(w, true, view)
				return
			}
			session.connection.Clear()
			writeConnection(w, true, service.ConnectionView{Err: err})
			return
		}
		session.broker.ServeHTTP(w, r)
	}), address, true))
	return nil
}

func (a *accountRoutes) status(w http.ResponseWriter, r *http.Request) {
	key, session := a.lookup(r)
	if session != nil {
		session.mu.Lock()
		defer session.mu.Unlock()
		if session.valid() {
			writeAccount(w, http.StatusOK, accountResponse{Enabled: true, Email: session.user.Email, Username: session.user.Username})
			return
		}
		a.remove(key)
	}
	writeAccount(w, http.StatusOK, accountResponse{Enabled: true})
}

func (a *accountRoutes) authenticate(register bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if !readJSON(w, r, &body) {
			writeAccountError(w, repository.ErrInvalid)
			return
		}
		key, err := newSessionKey()
		if err != nil {
			writeAccountError(w, repository.ErrUnavailable)
			return
		}
		authenticate := a.accounts.SignIn
		if register {
			authenticate = a.accounts.Register
		}
		user, err := authenticate(r.Context(), body.Email, body.Password)
		if err != nil {
			writeAccountError(w, err)
			return
		}
		expires := time.Now().Add(accountLifetime)
		claims := jwt.RegisteredClaims{
			Issuer: appTokenIssuer, Subject: strconv.FormatInt(user.ID, 10), ID: key,
			ExpiresAt: jwt.NewNumericDate(expires),
		}
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(a.signingKey[:])
		if err != nil {
			writeAccountError(w, repository.ErrUnavailable)
			return
		}
		var browserID string
		if cookie, err := r.Cookie(brokerBrowserCookie); err == nil && isSessionKey(cookie.Value) {
			browserID = cookie.Value
		} else {
			browserID, err = newSessionKey()
			if err != nil {
				writeAccountError(w, repository.ErrUnavailable)
				return
			}
		}
		a.endSession(r)
		session := &accountSession{user: user, expires: expires}
		session.savedBroker = service.NewSavedAngelOne(a.accounts, a.client, user.ID, browserID)
		session.broker = newAngelOne(session.savedBroker, a.address, &session.connection, key)
		a.mu.Lock()
		for token, previous := range a.sessions {
			if time.Now().After(previous.expires) {
				delete(a.sessions, token)
			}
		}
		a.sessions[key] = session
		a.mu.Unlock()
		setAccountCookie(w, token, int(accountLifetime/time.Second))
		setBrokerBrowserCookie(w, browserID, int((24*time.Hour)/time.Second))
		writeAccount(w, http.StatusOK, accountResponse{Enabled: true, Email: user.Email, Username: user.Username})
	}
}

func (a *accountRoutes) signOut(w http.ResponseWriter, r *http.Request) {
	a.endSession(r)
	setAccountCookie(w, "", -1)
	setBrokerBrowserCookie(w, "", -1)
	writeAccount(w, http.StatusOK, accountResponse{Enabled: true})
}

func (a *accountRoutes) endSession(r *http.Request) {
	key, session := a.lookup(r)
	if session == nil {
		return
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	session.revoked = true
	a.remove(key)
	_ = session.savedBroker.Forget(r.Context())
	session.connection.Clear()
}

func (a *accountRoutes) brokerSetup(w http.ResponseWriter, r *http.Request, session *accountSession, key string) {
	response := accountResponse{Enabled: true, Email: session.user.Email, Username: session.user.Username}
	var err error
	switch r.Method {
	case http.MethodGet:
		_, err = a.accounts.BrokerSetup(r.Context(), session.user.ID)
		response.Saved = err == nil
		if errors.Is(err, repository.ErrNotFound) {
			err = nil
		}
	case http.MethodPost:
		var input struct {
			ClientCode string `json:"clientCode"`
			APIKey     string `json:"apiKey"`
		}
		if !readJSON(w, r, &input) {
			writeAccountError(w, repository.ErrInvalid)
			return
		}
		err = a.accounts.SaveBrokerSetup(r.Context(), session.user.ID, repository.BrokerCredentials{
			ClientCode: input.ClientCode, APIKey: input.APIKey,
		})
		response.Saved = err == nil
		if err == nil {
			_ = session.connection.Disconnect(r.Context(), key)
		}
	case http.MethodDelete:
		err = a.accounts.RemoveBrokerSetup(r.Context(), session.user.ID)
		if err == nil {
			_ = session.connection.Disconnect(r.Context(), key)
		}
	}
	if err != nil {
		writeAccountError(w, err)
		return
	}
	writeAccount(w, http.StatusOK, response)
}

func (a *accountRoutes) requireSession(next func(http.ResponseWriter, *http.Request, *accountSession, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key, session := a.lookup(r)
		if session != nil {
			session.mu.Lock()
			defer session.mu.Unlock()
			if session.valid() {
				next(w, r, session, key)
				return
			}
			a.remove(key)
		}
		writeAccount(w, http.StatusUnauthorized, accountResponse{Enabled: true, Error: "sign_in_required"})
	}
}

func (a *accountRoutes) lookup(r *http.Request) (string, *accountSession) {
	cookie, err := r.Cookie(accountCookie)
	if err != nil {
		return "", nil
	}
	var claims jwt.RegisteredClaims
	token, err := jwt.ParseWithClaims(cookie.Value, &claims, func(_ *jwt.Token) (any, error) {
		return a.signingKey[:], nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(appTokenIssuer), jwt.WithExpirationRequired())
	if err != nil || !token.Valid || claims.ID == "" {
		return "", nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	session := a.sessions[claims.ID]
	if session == nil || claims.Subject != strconv.FormatInt(session.user.ID, 10) {
		return "", nil
	}
	return claims.ID, session
}

func (a *accountRoutes) remove(key string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.sessions, key)
}

func (s *accountSession) valid() bool {
	return !s.revoked && time.Now().Before(s.expires)
}

func setAccountCookie(w http.ResponseWriter, key string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: accountCookie, Value: key, Path: "/api/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
}

func setBrokerBrowserCookie(w http.ResponseWriter, key string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: brokerBrowserCookie, Value: key, Path: accountPrefix, MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
}

func writeAccountError(w http.ResponseWriter, err error) {
	status, code := http.StatusServiceUnavailable, "storage_unavailable"
	switch {
	case errors.Is(err, service.ErrAppLogin):
		status, code = http.StatusUnauthorized, "invalid_sign_in"
	case errors.Is(err, repository.ErrInvalid):
		status, code = http.StatusBadRequest, "invalid_input"
	case errors.Is(err, repository.ErrConflict):
		status, code = http.StatusConflict, "account_exists"
	case errors.Is(err, repository.ErrCredentials):
		status, code = http.StatusServiceUnavailable, "saved_setup_unavailable"
	}
	writeAccount(w, status, accountResponse{Enabled: true, Error: code})
}

func writeAccount(w http.ResponseWriter, status int, response accountResponse) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(response)
}
