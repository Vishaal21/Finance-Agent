package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

func voiceSession(synthesize func(context.Context, speechRequest) ([]byte, error)) http.HandlerFunc {
	sessions := make(chan struct{}, 8)
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case sessions <- struct{}{}:
			defer func() { <-sessions }()
		default:
			http.Error(w, "Voice is busy. Try again.", http.StatusTooManyRequests)
			return
		}
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer socket.CloseNow()
		socket.SetReadLimit(12 << 10)
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
		defer cancel()

		// Keep reading while Piper works so ending voice cancels the process.
		requests := make(chan speechRequest, 1)
		go func() {
			defer cancel()
			for {
				readCtx, stop := context.WithTimeout(ctx, 2*time.Minute)
				kind, data, err := socket.Read(readCtx)
				stop()
				if err != nil {
					return
				}
				var input speechRequest
				if kind != websocket.MessageText || json.Unmarshal(data, &input) != nil || !input.valid() {
					_ = socket.Close(websocket.StatusPolicyViolation, "Invalid voice request")
					return
				}
				select {
				case requests <- input:
				case <-ctx.Done():
					return
				default:
					return
				}
			}
		}()

		for {
			select {
			case <-ctx.Done():
				return
			case input := <-requests:
				wav, err := synthesize(ctx, input)
				kind := websocket.MessageBinary
				if err != nil {
					kind = websocket.MessageText
					wav = []byte(`{"error":"Could not play the answer with Piper."}`)
				}
				writeCtx, stop := context.WithTimeout(ctx, 5*time.Second)
				err = socket.Write(writeCtx, kind, wav)
				stop()
				if err != nil {
					return
				}
			}
		}
	}
}
