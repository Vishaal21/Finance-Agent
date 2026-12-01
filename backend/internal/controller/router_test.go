package controller_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"portfoliolens/backend/internal/controller"
	"portfoliolens/backend/internal/service"
	"testing"
)

func TestHealthContract(t *testing.T) {
	router := controller.NewRouter(service.Health{})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status: %d", response.Code)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("health response should not be cached")
	}
	if response.Header().Get("Content-Type") != "application/json" {
		t.Fatal("expected JSON")
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Status != "ok" {
		t.Fatalf("body: %+v", body)
	}
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{http.MethodPost, "/api/health", http.StatusMethodNotAllowed},
		{http.MethodGet, "/api/holdings", http.StatusNotFound},
	} {
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, httptest.NewRequest(tc.method, tc.path, nil))
		if rr.Code != tc.status {
			t.Errorf("%s %s: got %d want %d", tc.method, tc.path, rr.Code, tc.status)
		}
	}
}
