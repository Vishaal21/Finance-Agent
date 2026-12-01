package controller

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"time"

	"portfoliolens/backend/internal/broker"
	"portfoliolens/backend/internal/broker/angelone"
	"portfoliolens/backend/internal/portfolio"
	"portfoliolens/backend/internal/service"
)

const (
	angelOnePrefix = "/api/angel-one/"
	ownerCookie    = "portfolio_lens_connection"
	viteHost       = "127.0.0.1:5173"
)

type angelOneLogin interface {
	Configured() bool
	Connect(context.Context, angelone.Login) (broker.Session, error)
}

func NewAngelOne(client angelOneLogin, serverAddress string) http.Handler {
	return newAngelOne(client, serverAddress, &service.Connection{}, "")
}

func newAngelOne(client angelOneLogin, serverAddress string, connection *service.Connection, sessionOwner string) http.Handler {
	configured := IsLoopbackAddress(serverAddress) && client.Configured()
	owner := func(r *http.Request) string {
		if sessionOwner != "" {
			return sessionOwner
		}
		return browserOwner(r)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET "+angelOnePrefix+"status", func(w http.ResponseWriter, r *http.Request) {
		writeConnection(w, configured, connection.View(owner(r)))
	})
	mux.HandleFunc("POST "+angelOnePrefix+"connect", func(w http.ResponseWriter, r *http.Request) {
		if !configured {
			writeConnection(w, configured, service.ConnectionView{Err: broker.ErrSetup})
			return
		}
		var login angelone.Login
		if !readJSON(w, r, &login) {
			writeConnection(w, configured, service.ConnectionView{Err: broker.ErrLogin})
			return
		}
		key := sessionOwner
		if key == "" {
			var err error
			key, err = newSessionKey()
			if err != nil {
				writeConnection(w, configured, service.ConnectionView{Err: broker.ErrBroker})
				return
			}
			setOwnerCookie(w, key, 0)
		}
		writeConnection(w, configured, connection.Connect(r.Context(), key, func(ctx context.Context) (broker.Session, error) {
			return client.Connect(ctx, login)
		}))
	})
	mux.HandleFunc("POST "+angelOnePrefix+"refresh", func(w http.ResponseWriter, r *http.Request) {
		writeConnection(w, configured, connection.GetSnapshot(r.Context(), owner(r)))
	})
	mux.HandleFunc("POST "+angelOnePrefix+"disconnect", func(w http.ResponseWriter, r *http.Request) {
		err := connection.Disconnect(r.Context(), owner(r))
		if sessionOwner == "" {
			setOwnerCookie(w, "", -1)
		}
		writeConnection(w, configured, service.ConnectionView{Err: err})
	})
	return localBrowser(mux, serverAddress, configured)
}

func IsLoopbackAddress(address string) bool {
	host, _, _ := net.SplitHostPort(address)
	return net.ParseIP(host).IsLoopback()
}

func localBrowser(next http.Handler, serverAddress string, requireLocal bool) http.Handler {
	local := IsLoopbackAddress(serverAddress)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		allowedHost := r.Host == viteHost || r.Host == "localhost:5173" || (local && r.Host == serverAddress)
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			// For local browser requests Vite preserves the incoming Host.
			// Require a local Host, matching Origin, and JSON for all mutations.
			mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if !allowedHost || r.Header.Get("Origin") != "http://"+r.Host || mediaType != "application/json" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
		} else if requireLocal && !allowedHost {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func readJSON(w http.ResponseWriter, r *http.Request, value any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	return decoder.Decode(value) == nil && decoder.Decode(new(any)) == io.EOF
}

func newSessionKey() (string, error) {
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(key[:]), nil
}

func isSessionKey(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32
}

func browserOwner(r *http.Request) string {
	cookie, err := r.Cookie(ownerCookie)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func setOwnerCookie(w http.ResponseWriter, owner string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: ownerCookie, Value: owner, Path: angelOnePrefix,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: maxAge,
	})
}

func writeConnection(w http.ResponseWriter, configured bool, view service.ConnectionView) {
	code, status := "", http.StatusOK
	switch {
	case errors.Is(view.Err, service.ErrSavedSetupIncomplete):
		code, status = "saved_setup_incomplete", http.StatusConflict
	case errors.Is(view.Err, service.ErrSavedSetupMissing):
		code, status = "saved_setup_missing", http.StatusConflict
	case errors.Is(view.Err, service.ErrSavedSetupUnreadable):
		code, status = "saved_setup_unavailable", http.StatusServiceUnavailable
	case errors.Is(view.Err, broker.ErrSetup):
		code, status = "setup_required", http.StatusServiceUnavailable
	case errors.Is(view.Err, broker.ErrLogin):
		code, status = "login_failed", http.StatusUnauthorized
	case errors.Is(view.Err, broker.ErrExpired):
		code, status = "session_expired", http.StatusUnauthorized
	case errors.Is(view.Err, broker.ErrInvalidHoldings):
		code, status = "invalid_holdings", http.StatusBadGateway
	case view.Err != nil:
		code, status = "broker_error", http.StatusBadGateway
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Configured bool                `json:"configured"`
		Connected  bool                `json:"connected"`
		Snapshot   *portfolio.Snapshot `json:"snapshot"`
		Stale      bool                `json:"stale"`
		Error      string              `json:"error,omitempty"`
	}{configured, view.Connected, view.Snapshot, view.Stale, code})
}
