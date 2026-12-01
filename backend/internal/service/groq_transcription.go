package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
)

const (
	groqTranscriptionURL   = "https://api.groq.com/openai/v1/audio/transcriptions"
	groqTranscriptionModel = "whisper-large-v3-turbo"
)

var (
	ErrInvalidRecording         = errors.New("invalid recording")
	ErrTranscriptionKeyMissing  = errors.New("Groq transcription key is missing")
	ErrTranscriptionRateLimited = errors.New("Groq transcription rate limit reached")
)

type Transcript struct {
	Text string `json:"text"`
}

type GroqTranscription struct {
	key    string
	url    string
	client *http.Client
}

func NewGroqTranscription(key string) GroqTranscription {
	return GroqTranscription{
		key: strings.TrimSpace(key),
		url: groqTranscriptionURL,
		client: &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (g GroqTranscription) Transcribe(ctx context.Context, wav []byte) (Transcript, error) {
	pcm, err := recordingPCM(wav)
	if err != nil {
		return Transcript{}, err
	}
	if quietRecording(pcm) {
		return Transcript{}, nil
	}
	if g.key == "" {
		return Transcript{}, ErrTranscriptionKeyMissing
	}

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	fields := [][2]string{
		{"model", groqTranscriptionModel},
		{"language", "en"},
		{"response_format", "verbose_json"},
		{"temperature", "0"},
		{"prompt", "Indian stock market terms include Nifty, Sensex, Reliance, and rupees."},
	}
	for _, field := range fields {
		if err := form.WriteField(field[0], field[1]); err != nil {
			return Transcript{}, err
		}
	}
	part, err := form.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="file"; filename="recording.wav"`},
		"Content-Type":        {"audio/wav"},
	})
	if err != nil {
		return Transcript{}, err
	}
	if _, err := part.Write(wav); err != nil {
		return Transcript{}, err
	}
	if err := form.Close(); err != nil {
		return Transcript{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, g.url, &body)
	if err != nil {
		return Transcript{}, err
	}
	request.Header.Set("Authorization", "Bearer "+g.key)
	request.Header.Set("Content-Type", form.FormDataContentType())

	response, err := g.client.Do(request)
	if err != nil {
		return Transcript{}, err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusTooManyRequests:
		return Transcript{}, ErrTranscriptionRateLimited
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
		return Transcript{}, ErrInvalidRecording
	case http.StatusOK:
	default:
		return Transcript{}, errors.New("Groq could not transcribe the recording")
	}

	var result struct {
		Text     string `json:"text"`
		Segments []struct {
			Text                  string  `json:"text"`
			NoSpeech              float64 `json:"no_speech_prob"`
			AverageLogProbability float64 `json:"avg_logprob"`
		} `json:"segments"`
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 256<<10))
	if err := decoder.Decode(&result); err != nil {
		return Transcript{}, err
	}
	if result.Segments == nil {
		return Transcript{Text: strings.TrimSpace(result.Text)}, nil
	}
	parts := make([]string, 0, len(result.Segments))
	for _, segment := range result.Segments {
		text := strings.TrimSpace(segment.Text)
		if text != "" && !(segment.NoSpeech >= .6 && segment.AverageLogProbability < -1) {
			parts = append(parts, text)
		}
	}
	return Transcript{Text: strings.Join(parts, " ")}, nil
}

// recordingPCM accepts the browser's mono, signed 16-bit PCM WAV and bounds its duration.
func recordingPCM(wav []byte) ([]byte, error) {
	if len(wav) < 44 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" ||
		uint64(binary.LittleEndian.Uint32(wav[4:8]))+8 != uint64(len(wav)) {
		return nil, ErrInvalidRecording
	}
	var rate int64
	var pcm []byte
	for remaining := wav[12:]; len(remaining) > 0; {
		if len(remaining) < 8 {
			return nil, ErrInvalidRecording
		}
		size := uint64(binary.LittleEndian.Uint32(remaining[4:8]))
		paddedSize := size + size%2
		if paddedSize > uint64(len(remaining)-8) {
			return nil, ErrInvalidRecording
		}
		chunk := remaining[8 : 8+size]
		switch string(remaining[:4]) {
		case "fmt ":
			if rate != 0 || len(chunk) < 16 || binary.LittleEndian.Uint16(chunk[:2]) != 1 ||
				binary.LittleEndian.Uint16(chunk[2:4]) != 1 || binary.LittleEndian.Uint16(chunk[12:14]) != 2 ||
				binary.LittleEndian.Uint16(chunk[14:16]) != 16 {
				return nil, ErrInvalidRecording
			}
			rate = int64(binary.LittleEndian.Uint32(chunk[4:8]))
			if rate < 8000 || rate > 192000 || int64(binary.LittleEndian.Uint32(chunk[8:12])) != rate*2 {
				return nil, ErrInvalidRecording
			}
		case "data":
			if pcm != nil || size == 0 || size%2 != 0 {
				return nil, ErrInvalidRecording
			}
			pcm = chunk
		}
		remaining = remaining[8+paddedSize:]
	}
	if rate == 0 || len(pcm) == 0 || int64(len(pcm)) > rate*81 {
		return nil, ErrInvalidRecording
	}
	return pcm, nil
}

func quietRecording(pcm []byte) bool {
	var sum, energy float64
	for i := 0; i < len(pcm); i += 2 {
		sample := float64(int16(binary.LittleEndian.Uint16(pcm[i : i+2])))
		sum += sample
		energy += sample * sample
	}
	count := float64(len(pcm) / 2)
	mean := sum / count
	// Ignore a constant sample offset. The floor matches the browser's PCM level scale.
	return energy/count-mean*mean < 16*16
}
