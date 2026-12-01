package controller_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"portfoliolens/backend/internal/broker"
	"portfoliolens/backend/internal/broker/angelone"
	"portfoliolens/backend/internal/controller"
	"portfoliolens/backend/internal/portfolio"
)

type testLogin struct {
	configured bool
	logins     int
	sessions   map[string]*testSession
}

func (l *testLogin) Configured() bool { return l.configured }

func (l *testLogin) Connect(_ context.Context, login angelone.Login) (broker.Session, error) {
	l.logins++
	if session := l.sessions[login.ClientCode]; session != nil {
		return session, nil
	}
	return nil, broker.ErrLogin
}

type testSession struct {
	snapshot  portfolio.Snapshot
	fetchErr  error
	fetches   int
	logoutErr error
	logouts   int
}

func (s *testSession) FetchSnapshot(context.Context) (portfolio.Snapshot, error) {
	s.fetches++
	return s.snapshot, s.fetchErr
}

func (s *testSession) Logout(context.Context) error {
	s.logouts++
	return s.logoutErr
}

type connectionResponse struct {
	Configured bool
	Connected  bool
	Stale      bool
	Snapshot   *portfolio.Snapshot
	Error      string
}

func requestConnection(t *testing.T, handler http.Handler, action, payload string, cookie *http.Cookie, status int) (connectionResponse, *http.Cookie) {
	t.Helper()
	method := http.MethodPost
	if action == "status" {
		method = http.MethodGet
	}
	r := httptest.NewRequest(method, "http://127.0.0.1:5173/api/angel-one/"+action, strings.NewReader(payload))
	r.Header.Set("Origin", "http://127.0.0.1:5173")
	r.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%s: want %d and no-store, got %d and %s", action, status, w.Code, w.Header().Get("Cache-Control"))
	}
	var view connectionResponse
	if json.Unmarshal(w.Body.Bytes(), &view) != nil {
		t.Fatalf("%s: expected connection response", action)
	}
	cookies := w.Result().Cookies()
	if len(cookies) > 0 {
		return view, cookies[0]
	}
	return view, nil
}

func TestAngelOneConnectionLifecycle(t *testing.T) {
	initial := time.Date(2026, 1, 12, 10, 0, 0, 0, time.UTC)
	a := &testSession{snapshot: portfolio.Snapshot{CapturedAt: initial}, fetchErr: broker.ErrBroker}
	b := &testSession{snapshot: portfolio.Snapshot{CapturedAt: initial.Add(time.Hour), HoldingsComplete: true}}
	login := &testLogin{configured: true, sessions: map[string]*testSession{"FICTION-A": a, "FICTION-B": b}}
	handler := controller.NewAngelOne(login, "127.0.0.1:8080")
	const loginA = `{"clientcode":"FICTION-A","password":"0000","totp":"012345"}`
	const loginB = `{"clientcode":"FICTION-B","password":"0000","totp":"012345"}`

	view, cookieA := requestConnection(t, handler, "connect", loginA, nil, 502)
	if !view.Configured || !view.Connected || view.Snapshot != nil || view.Stale || view.Error != "broker_error" ||
		cookieA == nil || !cookieA.HttpOnly || cookieA.SameSite != http.SameSiteStrictMode {
		t.Fatal("initial fetch failure must not produce an empty or stale snapshot")
	}
	a.fetchErr = nil
	price := portfolio.Decimal("25.05")
	a.snapshot.HoldingsComplete = true
	a.snapshot.Holdings = []portfolio.Holding{{
		Instrument: portfolio.Instrument{ID: "fiction-a"}, Quantity: "2", HoldingsLTP: &price,
	}}
	view, _ = requestConnection(t, handler, "refresh", "{}", cookieA, 200)
	if view.Snapshot == nil || !view.Snapshot.CapturedAt.Equal(initial) {
		t.Fatal("retry should fetch the same account")
	}
	if value := view.Snapshot.Valuation; value == nil || value.CurrentValue.Amount == nil ||
		*value.CurrentValue.Amount != "50.10" || value.InvestedCost.Amount != nil {
		t.Fatal("refresh should include a current value and preserve the missing invested cost")
	}
	a.snapshot.CapturedAt = initial.Add(time.Minute)
	view, _ = requestConnection(t, handler, "status", "", cookieA, 200)
	if view.Snapshot == nil || !view.Snapshot.CapturedAt.Equal(initial) || a.fetches != 2 {
		t.Fatal("reading the current snapshot should reuse the previous capture without a broker request")
	}
	view, _ = requestConnection(t, handler, "refresh", "{}", cookieA, 200)
	if view.Snapshot == nil || !view.Snapshot.CapturedAt.Equal(a.snapshot.CapturedAt) || a.fetches != 3 {
		t.Fatal("refresh should fetch once and replace the snapshot time")
	}
	a.fetchErr = broker.ErrInvalidHoldings
	view, _ = requestConnection(t, handler, "refresh", "{}", cookieA, 502)
	if !view.Stale || !view.Connected || view.Error != "invalid_holdings" ||
		view.Snapshot == nil || !view.Snapshot.CapturedAt.Equal(a.snapshot.CapturedAt) {
		t.Fatal("failed refresh should retain the last successful capture time")
	}
	a.fetchErr = broker.ErrExpired
	view, _ = requestConnection(t, handler, "refresh", "{}", cookieA, 401)
	if view.Connected || !view.Stale || view.Snapshot == nil || view.Error != "session_expired" {
		t.Fatal("expiry should request reconnect and keep the stale snapshot")
	}
	a.fetchErr = nil
	view, reconnected := requestConnection(t, handler, "connect", loginA, cookieA, 200)
	if !view.Connected || view.Stale || view.Snapshot == nil || login.logins != 2 {
		t.Fatal("reconnect should create a new session")
	}
	view, _ = requestConnection(t, handler, "status", "", nil, 200)
	if view.Connected || view.Snapshot != nil {
		t.Fatal("another browser should not see the snapshot")
	}
	fetches := a.fetches
	view, _ = requestConnection(t, handler, "refresh", "{}", nil, 401)
	if view.Connected || view.Snapshot != nil || a.fetches != fetches {
		t.Fatal("another browser should not refresh the session")
	}

	view, cookieB := requestConnection(t, handler, "connect", loginB, reconnected, 200)
	if view.Snapshot == nil || !view.Snapshot.CapturedAt.Equal(b.snapshot.CapturedAt) || a.logouts != 1 {
		t.Fatal("switching accounts should replace the old session and data")
	}
	if !view.Snapshot.HoldingsComplete || len(view.Snapshot.Holdings) != 0 || b.fetches != 1 {
		t.Fatal("a successful broker capture can verify an empty portfolio")
	}
	view, _ = requestConnection(t, handler, "status", "", reconnected, 200)
	if view.Connected || view.Snapshot != nil {
		t.Fatal("old browser key should lose access")
	}

	view, _ = requestConnection(t, handler, "connect", `{"clientcode":"INVALID"}`, cookieB, 401)
	if view.Connected || view.Snapshot != nil || view.Error != "login_failed" || b.logouts != 1 {
		t.Fatal("failed account switch should clear the old snapshot")
	}
	_, cookieB = requestConnection(t, handler, "connect", loginB, nil, 200)
	b.logoutErr = broker.ErrBroker
	view, cleared := requestConnection(t, handler, "disconnect", "{}", cookieB, 502)
	if view.Connected || view.Snapshot != nil || view.Error != "broker_error" ||
		cleared == nil || cleared.MaxAge != -1 || b.logouts != 2 {
		t.Fatal("disconnect should clear local state even if broker logout fails")
	}
	view, _ = requestConnection(t, handler, "status", "", cookieB, 200)
	if view.Connected || view.Snapshot != nil {
		t.Fatal("disconnected browser still has a snapshot")
	}
}

func TestAngelOneRequiresLocalSetupAndOrigin(t *testing.T) {
	login := &testLogin{configured: true}
	handler := controller.NewAngelOne(login, "0.0.0.0:8080")
	view, _ := requestConnection(t, handler, "status", "", nil, 200)
	if view.Configured {
		t.Fatal("live connection should require a loopback listener")
	}
	view, _ = requestConnection(t, handler, "connect", "{}", nil, 503)
	if view.Error != "setup_required" {
		t.Fatal("expected absent setup error")
	}

	handler = controller.NewAngelOne(login, "127.0.0.1:8080")
	for _, tc := range []struct{ host, origin, contentType string }{
		{"127.0.0.1:5173", "https://external.test", "application/json"},
		{"127.0.0.1:5173", "", "application/json"},
		{"127.0.0.1:5173", "http://127.0.0.1:5173", "text/plain"},
		{"external.test", "http://external.test", "application/json"},
	} {
		req := httptest.NewRequest("POST", "http://"+tc.host+"/api/angel-one/connect", strings.NewReader("{}"))
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Content-Type", tc.contentType)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != 403 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("unsafe request reached a connection action")
		}
	}
	if login.logins != 0 {
		t.Fatal("blocked requests reached login")
	}
}
