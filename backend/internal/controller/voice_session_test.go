package controller

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type speechFixture func(context.Context, string) ([]byte, error)

func (f speechFixture) Synthesize(ctx context.Context, text string) ([]byte, error) {
	return f(ctx, text)
}

func setupSpeechServer(t *testing.T, piper speechSynthesizer) *httptest.Server {
	t.Helper()
	router := http.NewServeMux()
	RegisterSpeechRoutes(router, "127.0.0.1:8080", piper)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server
}

func dialSpeech(ctx context.Context, server *httptest.Server, origin string) (*websocket.Conn, *http.Response, error) {
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/voice/session"
	return websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {origin}}})
}

func TestVoiceSessionReturnsPiperAudioForMultipleTurns(t *testing.T) {
	server := setupSpeechServer(t, speechFixture(func(_ context.Context, text string) ([]byte, error) {
		return []byte("WAV for " + text), nil
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := dialSpeech(ctx, server, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()

	for _, question := range []string{"first answer", "second answer"} {
		if err := conn.Write(ctx, websocket.MessageText, []byte(`{"text":"`+question+`"}`)); err != nil {
			t.Fatal(err)
		}
		kind, data, err := conn.Read(ctx)
		if err != nil || kind != websocket.MessageBinary || !bytes.Equal(data, []byte("WAV for "+question)) {
			t.Fatalf("playback bore %q, %v", data, err)
		}
	}
}

func TestVoiceSessionCancelsPiperOnDisconnect(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan struct{})
	server := setupSpeechServer(t, speechFixture(func(ctx context.Context, _ string) ([]byte, error) {
		close(started)
		<-ctx.Done()
		close(canceled)
		return nil, ctx.Err()
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := dialSpeech(ctx, server, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"text":"answer"}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("Piper did not start")
	}
	_ = conn.CloseNow()
	select {
	case <-canceled:
	case <-ctx.Done():
		t.Fatal("disconnect did not cancel Piper")
	}
}

func TestSpeechRejectsForeignOriginsAndAcceptsLocalReplay(t *testing.T) {
	server := setupSpeechServer(t, speechFixture(func(_ context.Context, text string) ([]byte, error) {
		return []byte(text), nil
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, response, err := dialSpeech(ctx, server, "http://example.com")
	if err == nil || response == nil || response.StatusCode != http.StatusForbidden {
		t.Fatalf("expected forbidden, got %v, %v", response, err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/api/voice/local-speech", strings.NewReader(`{"text":"replay"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", server.URL)
	response, err = server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "audio/wav" {
		t.Fatalf("replay response = %s", response.Status)
	}
}
