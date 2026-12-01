package controller

import (
	"encoding/json"
	"net/http"
)

type HealthService interface{ Status() string }

func NewRouter(health HealthService) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(struct {
			Status string `json:"status"`
		}{Status: health.Status()})
	})
	return mux
}
