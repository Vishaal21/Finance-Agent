package controller

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"portfoliolens/backend/internal/service"
)

type speechTranscriber interface {
	Transcribe(context.Context, []byte) (service.Transcript, error)
}

const recordingLimit = 8 << 20

func RegisterTranscriptionRoute(router *http.ServeMux, serverAddress string, transcriber speechTranscriber) {
	busy := make(chan struct{}, 1)
	router.HandleFunc("POST /api/voice/transcribe", localVoice(serverAddress, func(w http.ResponseWriter, r *http.Request) {
		mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mediaType != "audio/wav" {
			http.Error(w, "Invalid voice recording.", http.StatusBadRequest)
			return
		}
		select {
		case busy <- struct{}{}:
			defer func() { <-busy }()
		default:
			http.Error(w, "Transcription is busy. Please try again.", http.StatusTooManyRequests)
			return
		}
		wav, err := io.ReadAll(http.MaxBytesReader(w, r.Body, recordingLimit))
		var limitError *http.MaxBytesError
		if errors.As(err, &limitError) {
			http.Error(w, "The recording was too long. Try a shorter question.", http.StatusRequestEntityTooLarge)
			return
		}
		if err != nil || len(wav) < 44 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
			http.Error(w, "Invalid voice recording.", http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		result, err := transcriber.Transcribe(ctx, wav)
		switch {
		case errors.Is(err, service.ErrInvalidRecording):
			http.Error(w, "Invalid voice recording. Try again or type your question.", http.StatusBadRequest)
		case errors.Is(err, context.DeadlineExceeded):
			http.Error(w, "Transcription took too long. Try a shorter question or type it.", http.StatusGatewayTimeout)
		case errors.Is(err, service.ErrTranscriptionKeyMissing):
			http.Error(w, "Voice transcription needs GROQ_API_KEY in the backend environment. You can type your question.", http.StatusServiceUnavailable)
		case errors.Is(err, service.ErrTranscriptionRateLimited):
			http.Error(w, "Groq transcription is busy. Try again in a moment or type your question.", http.StatusTooManyRequests)
		case err != nil:
			http.Error(w, "Groq transcription is unavailable. Try again or type your question.", http.StatusServiceUnavailable)
		default:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(result)
		}
	}))
}
