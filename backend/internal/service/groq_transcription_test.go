package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func speechTestWAV(sampleCount int, alternating bool) []byte {
	wav := make([]byte, 44+sampleCount*2)
	copy(wav, "RIFF")
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	copy(wav[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(wav[16:], 16)
	binary.LittleEndian.PutUint16(wav[20:], 1)
	binary.LittleEndian.PutUint16(wav[22:], 1)
	binary.LittleEndian.PutUint32(wav[24:], 16000)
	binary.LittleEndian.PutUint32(wav[28:], 32000)
	binary.LittleEndian.PutUint16(wav[32:], 2)
	binary.LittleEndian.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:], uint32(sampleCount*2))
	for i := 0; alternating && i < sampleCount; i += 2 {
		binary.LittleEndian.PutUint16(wav[44+i*2:], 1200)
	}
	return wav
}

func TestGroqTranscriptionUploadsOnlyAudioAndPublicPrompt(t *testing.T) {
	wav := speechTestWAV(16000, true)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("missing Groq POST authorization")
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.FormValue("model") != "whisper-large-v3-turbo" || r.FormValue("language") != "en" ||
			r.FormValue("response_format") != "verbose_json" || r.FormValue("temperature") != "0" ||
			r.FormValue("prompt") != "Indian stock market terms include Nifty, Sensex, Reliance, and rupees." ||
			len(r.MultipartForm.Value) != 5 {
			t.Error("unexpected Groq form fields")
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer file.Close()
		audio, err := io.ReadAll(file)
		if err != nil || !bytes.Equal(audio, wav) {
			t.Error("the WAV did not reach Groq unchanged")
		}
		_, _ = io.WriteString(w, `{"text":"How much did ARBOR move today? Invented words.","segments":[
			{"text":" How much did ARBOR","no_speech_prob":0.05,"avg_logprob":-0.2},
			{"text":" move today?","no_speech_prob":0.16,"avg_logprob":-1.2},
			{"text":" Invented words.","no_speech_prob":0.9,"avg_logprob":-1.9}]}`)
	}))
	defer provider.Close()

	transcriber := NewGroqTranscription(" test-key ")
	transcriber.url = provider.URL
	got, err := transcriber.Transcribe(context.Background(), wav)
	if err != nil || got.Text != "How much did ARBOR move today?" {
		t.Fatalf("unexpected transcription %#v, %v", got, err)
	}
}

func TestGroqTranscriptionRejectsBadAudioBeforeSending(t *testing.T) {
	transcriber := NewGroqTranscription("")
	ctx := context.Background()
	wav := speechTestWAV(16000, true)
	transcriber.url = "http://127.0.0.1:1"
	if _, err := transcriber.Transcribe(ctx, wav); !errors.Is(err, ErrTranscriptionKeyMissing) {
		t.Fatalf("expected a missing key error, got %v", err)
	}

	transcriber.key = "test-key"
	for _, invalid := range [][]byte{wav[:43], wav[:len(wav)-1], speechTestWAV(41*16000, true)} {
		if _, err := transcriber.Transcribe(ctx, invalid); !errors.Is(err, ErrInvalidRecording) {
			t.Fatalf("expected an invalid recording error, got %v", err)
		}
	}
	if got, err := transcriber.Transcribe(ctx, speechTestWAV(16000, false)); err != nil || got.Text != "" {
		t.Fatalf("expected silence to produce an empty result before upload, got %#v, %v", got, err)
	}
}
