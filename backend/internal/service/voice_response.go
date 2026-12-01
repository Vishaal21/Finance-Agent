package service

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const voiceResponseLimit = 280

var voiceSentenceEnd = regexp.MustCompile(`[.!?](?:\s+|$)`)

func shortVoiceResponse(answer string) string {
	text := strings.Join(strings.Fields(answer), " ")
	if text == "" {
		return ""
	}
	if utf8.RuneCountInString(text) <= voiceResponseLimit {
		return text
	}

	end := 0
	for _, sentence := range voiceSentenceEnd.FindAllStringIndex(text, 2) {
		if utf8.RuneCountInString(text[:sentence[1]]) > voiceResponseLimit {
			break
		}
		end = sentence[1]
	}
	if end == 0 {
		return "I’ve put the details in chat."
	}
	return strings.TrimSpace(text[:end])
}
