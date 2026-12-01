package controller

import (
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"time"

	"portfoliolens/backend/internal/service"
)

func registerQuestionRoute(router *http.ServeMux, address string, questions service.Questions, connection *service.Connection) {
	router.HandleFunc("POST /api/questions", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		var input service.QuestionInput
		if mediaType != "application/json" || !readJSON(w, r, &input) {
			http.Error(w, "Invalid question.", http.StatusBadRequest)
			return
		}
		answer := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), 24*time.Second)
			defer cancel()
			var reply service.QuestionReply
			var err error
			if input.Example {
				reply, err = questions.Answer(ctx, input, nil)
			} else {
				reply, err = questions.AnswerForConnection(ctx, input, connection, browserOwner(r))
			}
			if err != nil {
				if ctx.Err() != nil {
					http.Error(w, "Could not answer in time.", http.StatusGatewayTimeout)
				} else {
					http.Error(w, "Invalid question.", http.StatusBadRequest)
				}
				return
			}
			_ = json.NewEncoder(w).Encode(reply)
		})
		if input.Example {
			answer.ServeHTTP(w, r)
			return
		}
		if connection == nil || !IsLoopbackAddress(address) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		localBrowser(answer, address, true).ServeHTTP(w, r)
	})
}
