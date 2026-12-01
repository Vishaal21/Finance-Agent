package controller

import (
	"encoding/json"
	"net/http"

	"portfoliolens/backend/internal/service"
)

func RegisterResearchRoutes(router *http.ServeMux, research service.Research) {
	router.HandleFunc("GET /api/research", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		query := r.URL.Query()
		result, err := research.FindDatedEvidence(r.Context(), query.Get("symbol"), query.Get("date"), query.Get("example") == "1")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(result)
	})
}
