package controller_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"portfoliolens/backend/internal/controller"
	"portfoliolens/backend/internal/service"
)

func TestResearchRoute(t *testing.T) {
	router := http.NewServeMux()
	controller.RegisterResearchRoutes(router, service.NewResearch())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/research?symbol=ARBOR&example=1", nil))
	var result service.ResearchResult
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" ||
		json.Unmarshal(response.Body.Bytes(), &result) != nil || !result.Demo || len(result.Evidence) != 1 {
		t.Fatal("expected a labeled, uncached example result")
	}
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/research?symbol=ARBOR&example=1&date=bad", nil))
	if response.Code != http.StatusBadRequest {
		t.Fatal("expected validation failure for an invalid date")
	}
}
