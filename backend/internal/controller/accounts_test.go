package controller_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"portfoliolens/backend/internal/broker/angelone"
	"portfoliolens/backend/internal/controller"
	"portfoliolens/backend/internal/repository"
	"portfoliolens/backend/internal/service"
)

type brokerTransport func(*http.Request) (*http.Response, error)

func (fn brokerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

type accountFixture struct {
	users  map[string]repository.User
	hashes map[string][]byte
	setups map[int64]repository.BrokerCredentials
}

func (a *accountFixture) CreateAccount(_ context.Context, email string, hash []byte) (repository.User, error) {
	user := repository.User{ID: int64(len(a.users) + 1), Email: email}
	a.users[email], a.hashes[email] = user, hash
	return user, nil
}

func (a *accountFixture) AccountPassword(_ context.Context, email string) (repository.User, []byte, error) {
	user, exists := a.users[email]
	if !exists {
		return repository.User{}, nil, repository.ErrNotFound
	}
	return user, a.hashes[email], nil
}

func (a *accountFixture) SaveBrokerCredentials(_ context.Context, user int64, _ string, setup repository.BrokerCredentials) error {
	a.setups[user] = setup
	return nil
}

func (a *accountFixture) LoadBrokerCredentials(_ context.Context, user int64, _ string) (repository.BrokerCredentials, error) {
	setup, exists := a.setups[user]
	if !exists {
		return repository.BrokerCredentials{}, repository.ErrNotFound
	}
	return setup, nil
}

func (a *accountFixture) CompareAndSwapBrokerCredentials(ctx context.Context, user int64, broker string, before, after repository.BrokerCredentials) error {
	if a.setups[user] != before {
		return repository.ErrConflict
	}
	return a.SaveBrokerCredentials(ctx, user, broker, after)
}

func (a *accountFixture) DeleteBrokerCredentials(_ context.Context, user int64, _ string) error {
	delete(a.setups, user)
	return nil
}

func TestAccountControlsBrokerSetupAccess(t *testing.T) {
	fixture := &accountFixture{
		users: map[string]repository.User{}, hashes: map[string][]byte{},
		setups: map[int64]repository.BrokerCredentials{},
	}
	accounts, err := service.NewAccounts(fixture)
	if err != nil {
		t.Fatal(err)
	}
	router := http.NewServeMux()
	if err := controller.RegisterAccountRoutes(router, accounts, angelone.NewClient(angelone.Config{}), "127.0.0.1:8080", service.NewQuestions(service.NewResearch(), nil)); err != nil {
		t.Fatal(err)
	}
	localhost := httptest.NewRequest(http.MethodPost, "http://localhost:5173/api/account/sign-in", strings.NewReader("{}"))
	localhost.Header.Set("Origin", "http://localhost:5173")
	localhost.Header.Set("Content-Type", "application/json")
	localhostResponse := httptest.NewRecorder()
	router.ServeHTTP(localhostResponse, localhost)
	if localhostResponse.Code != http.StatusUnauthorized {
		t.Fatal("localhost should reach the sign-in handler")
	}

	const origin = "http://127.0.0.1:5173"
	const credentials = `{"clientCode":"FICTIONAL","apiKey":"fictional-key","userId":2}`
	call := func(method, path, body, requestOrigin string, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		r.Header.Set("Origin", requestOrigin)
		r.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s: status %d, want %d with no-store", method, path, w.Code, status)
		}
		if strings.Contains(w.Body.String(), "fictional-key") {
			t.Fatal("response contains broker key")
		}
		return w
	}
	const setupPath = "/api/account/broker-setup"
	call("POST", setupPath, credentials, origin, nil, 401)
	const chats = "/api/account/conversations"
	const turn = chats + "/11111111-1111-4111-8111-111111111111/turns/11111111-1111-4111-8111-111111111112"
	call("GET", chats, "", "", nil, 401)
	call("PUT", turn, `{"question":"Test question"}`, origin, nil, 401)
	call("GET", "/api/angel-one/status", "", "", nil, 401)

	const alice = `{"email":"alice@example.invalid","password":"fictional-alice-password"}`
	const bob = `{"email":"bob@example.invalid","password":"fictional-bob-password"}`
	register := func(body string) *http.Cookie {
		t.Helper()
		cookies := call("POST", "/api/account/register", body, origin, nil, 200).Result().Cookies()
		if len(cookies) != 2 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode ||
			!cookies[1].HttpOnly || cookies[1].SameSite != http.SameSiteStrictMode {
			t.Fatal("expected a protected account cookie")
		}
		return cookies[0]
	}
	aliceCookie := register(alice)
	if strings.Count(aliceCookie.Value, ".") != 2 {
		t.Fatal("expected a signed JWT in the session cookie")
	}
	tampered := *aliceCookie
	signature := strings.LastIndex(tampered.Value, ".") + 1
	change := "A"
	if tampered.Value[signature] == 'A' {
		change = "B"
	}
	tampered.Value = tampered.Value[:signature] + change + tampered.Value[signature+1:]
	call("GET", setupPath, "", "", &tampered, 401)
	bobCookie := register(bob)
	if strings.Contains(string(fixture.hashes["alice@example.invalid"]), "fictional-alice-password") {
		t.Fatal("repository received an unhashed password")
	}
	call("POST", setupPath, credentials, "https://external.invalid", aliceCookie, 403)
	call("PUT", turn, `{"question":"Test question"}`, "https://external.invalid", aliceCookie, 403)
	call("PUT", chats+"/invalid/turns/invalid", `{"question":"Test question"}`, origin, aliceCookie, 400)
	call("POST", setupPath, credentials, origin, aliceCookie, 200)
	if _, exists := fixture.setups[2]; exists || fixture.setups[1].APIKey != "fictional-key" {
		t.Fatal("setup owner must come from the authenticated session")
	}
	bobResponse := call("GET", setupPath, "", "", bobCookie, 200)
	var view struct{ Saved bool }
	if json.Unmarshal(bobResponse.Body.Bytes(), &view) != nil || view.Saved {
		t.Fatal("second account must not see the first account's setup")
	}
	call("POST", "/api/account/sign-out", "{}", origin, aliceCookie, 200)
	call("GET", setupPath, "", "", aliceCookie, 401)
	signedIn := call("POST", "/api/account/sign-in", alice, origin, nil, 200).Result().Cookies()
	loaded := call("GET", setupPath, "", "", signedIn[0], 200)
	if json.Unmarshal(loaded.Body.Bytes(), &view) != nil || !view.Saved {
		t.Fatal("returning account should see its saved setup")
	}
}

func TestSavedBrokerTokenAfterRestart(t *testing.T) {
	fixture := &accountFixture{
		users: map[string]repository.User{}, hashes: map[string][]byte{},
		setups: map[int64]repository.BrokerCredentials{},
	}
	accounts, err := service.NewAccounts(fixture)
	if err != nil {
		t.Fatal(err)
	}
	oldTransport := http.DefaultTransport
	defer func() { http.DefaultTransport = oldTransport }()
	var logins, holdings, logouts int
	rejectToken := false
	http.DefaultTransport = brokerTransport(func(r *http.Request) (*http.Response, error) {
		const root = "/rest/secure/angelbroking/"
		status, body := http.StatusOK, `{"status":true}`
		switch r.URL.Path {
		case "/rest/auth/angelbroking/user/v1/loginByPassword":
			logins++
			body = `{"status":true,"data":{"jwtToken":"fictional-broker-token"}}`
		case root + "portfolio/v1/getAllHolding":
			holdings++
			if r.Header.Get("Authorization") != "Bearer fictional-broker-token" {
				t.Fatal("expected saved broker token on holdings request")
			}
			body = `{"status":true,"data":{"holdings":[]}}`
			if rejectToken {
				status, body = http.StatusUnauthorized, `{"status":false,"errorcode":"AG8002"}`
			}
		case root + "user/v1/logout":
			logouts++
		default:
			t.Fatal("unexpected broker request")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	start := func() *http.ServeMux {
		router := http.NewServeMux()
		client := angelone.NewClient(angelone.Config{LocalIP: "192.0.2.1", PublicIP: "198.51.100.1", MACAddress: "02:00:00:00:00:01"})
		if err := controller.RegisterAccountRoutes(router, accounts, client, "127.0.0.1:8080", service.NewQuestions(service.NewResearch(), nil)); err != nil {
			t.Fatal(err)
		}
		return router
	}
	router := start()
	const origin = "http://127.0.0.1:5173"
	const login = `{"email":"synthetic@example.invalid","password":"synthetic-app-password"}`
	const verify = `{"password":"0123","totp":"012345"}`
	call := func(method, path, body string, code int, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		request.Header.Set("Origin", origin)
		request.Header.Set("Content-Type", "application/json")
		for _, cookie := range cookies {
			request.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != code || strings.Contains(response.Body.String(), "fictional-broker-token") {
			t.Fatalf("unexpected status or leaked token for %s: %d", path, response.Code)
		}
		return response
	}
	cookies := call("POST", "/api/account/register", login, 200).Result().Cookies()
	call("POST", "/api/account/broker-setup", `{"clientCode":"SYNTHETIC","apiKey":"fictional-key"}`, 200, cookies...)
	call("POST", "/api/angel-one/connect", verify, 200, cookies...)
	router = start()
	call("GET", "/api/angel-one/status", "", 401, cookies...)
	otherBrowser := call("POST", "/api/account/sign-in", login, 200).Result().Cookies()
	call("GET", "/api/angel-one/status", "", 200, otherBrowser...)
	if holdings != 1 {
		t.Fatal("another browser should not resume the token")
	}
	cookies = call("POST", "/api/account/sign-in", login, 200, cookies...).Result().Cookies()
	resume := call("GET", "/api/angel-one/status", "", 200, cookies...)
	if !strings.Contains(resume.Body.String(), `"connected":true`) || logins != 1 || holdings != 2 {
		t.Fatal("returning browser should resume holdings without a second broker login")
	}
	reused := call("GET", "/api/angel-one/status", "", 200, cookies...)
	if reused.Body.String() != resume.Body.String() || holdings != 2 {
		t.Fatal("status should reuse the restored snapshot without contacting SmartAPI")
	}
	refreshed := call("POST", "/api/angel-one/refresh", "{}", 200, cookies...)
	if !strings.Contains(refreshed.Body.String(), `"HoldingsComplete":true`) || logins != 1 || holdings != 3 {
		t.Fatal("refresh should fetch a verified snapshot once using the active broker session")
	}
	rejectToken = true
	call("POST", "/api/angel-one/refresh", "{}", 401, cookies...)
	if fixture.setups[1].AccessToken != "" {
		t.Fatal("broker rejection must clear saved token")
	}
	rejectToken = false
	call("POST", "/api/angel-one/connect", verify, 200, cookies...)
	call("POST", "/api/angel-one/disconnect", "{}", 200, cookies...)
	if fixture.setups[1].AccessToken != "" || logouts != 1 {
		t.Fatal("disconnect should clear the token and request broker logout")
	}
	call("POST", "/api/angel-one/connect", verify, 200, cookies...)
	call("POST", "/api/account/sign-out", "{}", 200, cookies...)
	call("GET", "/api/angel-one/status", "", 401, cookies...)
	if fixture.setups[1].AccessToken != "" || logouts != 2 || fixture.setups[1].APIKey == "" {
		t.Fatal("sign-out should remove the token and preserve the setup")
	}
}
