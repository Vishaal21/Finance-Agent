package controller

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"portfoliolens/backend/internal/repository"
	"portfoliolens/backend/internal/service"
)

func (a *accountRoutes) registerConversations(router *http.ServeMux, questions service.Questions) {
	const path = accountPrefix + "conversations"
	router.HandleFunc("GET "+path, a.requireSession(func(w http.ResponseWriter, r *http.Request, session *accountSession, _ string) {
		threads, err := a.accounts.ListConversations(r.Context(), session.user.ID)
		writeConversation(w, threads, err)
	}))
	router.HandleFunc("GET "+path+"/{id}", a.requireSession(func(w http.ResponseWriter, r *http.Request, session *accountSession, _ string) {
		turns, err := a.accounts.Conversation(r.Context(), session.user.ID, r.PathValue("id"))
		writeConversation(w, turns, err)
	}))
	router.HandleFunc("POST "+path+"/{id}/turns/{turn}", a.requireSession(func(w http.ResponseWriter, r *http.Request, session *accountSession, key string) {
		var input service.QuestionInput
		if !readJSON(w, r, &input) {
			writeConversation(w, nil, repository.ErrInvalid)
			return
		}
		turn, err := a.accounts.AnswerConversationTurn(r.Context(), session.user.ID, r.PathValue("id"), r.PathValue("turn"), input, func(ctx context.Context, input service.QuestionInput) (service.QuestionReply, error) {
			return questions.AnswerForConnection(ctx, input, &session.connection, key)
		})
		writeConversation(w, turn, err)
	}))
	router.HandleFunc("PUT "+path+"/{id}/turns/{turn}", a.requireSession(func(w http.ResponseWriter, r *http.Request, session *accountSession, _ string) {
		var input struct {
			Question string                  `json:"question"`
			Research *service.ResearchResult `json:"research"`
		}
		body := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
		if body.Decode(&input) != nil || body.Decode(new(any)) != io.EOF {
			writeConversation(w, nil, repository.ErrInvalid)
			return
		}
		err := a.accounts.AddConversationTurn(r.Context(), session.user.ID, r.PathValue("id"), r.PathValue("turn"), input.Question, input.Research)
		if err != nil {
			writeConversation(w, nil, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}

func writeConversation(w http.ResponseWriter, data any, err error) {
	if errors.Is(err, repository.ErrNotFound) {
		writeAccount(w, http.StatusNotFound, accountResponse{Enabled: true, Error: "conversation_not_found"})
		return
	}
	if err != nil {
		writeAccountError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(data)
}
