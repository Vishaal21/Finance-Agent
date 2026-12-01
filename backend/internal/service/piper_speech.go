package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type PiperSpeech struct {
	binary string
	voice  string
}

func NewPiperSpeech(binary, voice string) *PiperSpeech {
	return &PiperSpeech{
		binary: piperPath(binary, "piper-tts/piper/piper"),
		voice:  piperPath(voice, "piper-tts/voices/en_US-lessac-medium.onnx"),
	}
}

func piperPath(path, defaultPath string) string {
	home, _ := os.UserHomeDir()
	path = strings.TrimSpace(path)
	if path == "" {
		return filepath.Join(home, defaultPath)
	}
	if strings.HasPrefix(path, "~/") {
		return filepath.Join(home, path[2:])
	}
	return path
}

func (p *PiperSpeech) Synthesize(ctx context.Context, text string) ([]byte, error) {
	// Piper writes one WAV per input line. Send the whole checked reply as one line.
	text = piperSpokenText(text)
	cmd := exec.CommandContext(ctx, p.binary, "--model", p.voice, "--output_file", "-")
	cmd.Stdin = strings.NewReader(text + "\n")
	wav, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	if len(wav) < 44 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		return nil, errors.New("Piper produced invalid audio")
	}
	return wav, nil
}
