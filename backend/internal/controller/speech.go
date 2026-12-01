package controller

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

type speechSynthesizer interface {
	Synthesize(context.Context, string) ([]byte, error)
}

type speechRequest struct {
	Text string `json:"text"`
}

func (input speechRequest) valid() bool {
	return strings.TrimSpace(input.Text) != "" && utf8.RuneCountInString(input.Text) <= 1500
}

// Voice is available to same-origin local browsers.
func RegisterSpeechRoutes(router *http.ServeMux, serverAddress string, piper speechSynthesizer) {
	calls := make(chan struct{}, 2)
	synthesize := func(ctx context.Context, input speechRequest) ([]byte, error) {
		select {
		case calls <- struct{}{}:
			defer func() { <-calls }()
		default:
			return nil, errSpeechBusy
		}
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		return piper.Synthesize(ctx, input.Text)
	}
	router.HandleFunc("GET /api/voice/session", localVoice(serverAddress, voiceSession(synthesize)))
	router.HandleFunc("POST /api/voice/local-speech", localVoice(serverAddress, func(w http.ResponseWriter, r *http.Request) {
		mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		var input speechRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 12<<10))
		if mediaType != "application/json" || decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || !input.valid() {
			http.Error(w, "This reply is unavailable for playback.", http.StatusBadRequest)
			return
		}
		wav, err := synthesize(r.Context(), input)
		if err != nil {
			status := http.StatusServiceUnavailable
			if errors.Is(err, errSpeechBusy) {
				status = http.StatusTooManyRequests
			}
			http.Error(w, "Could not play the answer with Piper.", status)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(wav)
	}))
}

func localVoice(serverAddress string, handle http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		origin, err := url.Parse(r.Header.Get("Origin"))
		if !IsLoopbackAddress(serverAddress) || (host != "localhost" && !net.ParseIP(strings.Trim(host, "[]")).IsLoopback()) ||
			err != nil || origin.Host != r.Host || (origin.Scheme != "http" && origin.Scheme != "https") {
			http.Error(w, "Voice requests require a local browser.", http.StatusForbidden)
			return
		}
		handle(w, r)
	}
}

var errSpeechBusy = errors.New("voice is busy")
