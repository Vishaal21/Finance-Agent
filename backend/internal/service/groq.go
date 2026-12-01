package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const groqChatURL = "https://api.groq.com/openai/v1/chat/completions"

type Groq struct {
	key    string
	url    string
	client *http.Client
}

func NewGroq(key string) *Groq {
	if strings.TrimSpace(key) == "" {
		return nil
	}
	return &Groq{key: strings.TrimSpace(key), url: groqChatURL, client: &http.Client{
		Timeout: 6 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

const portfolioToolModel = "openai/gpt-oss-120b"

type groqMessage struct {
	Role       string         `json:"role"`
	Content    string         `json:"content"`
	ToolCalls  []groqToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

type groqToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type groqTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

func (g *Groq) chat(ctx context.Context, messages []groqMessage, tools []groqTool, choice string) (groqMessage, error) {
	payload := struct {
		Model               string        `json:"model"`
		Messages            []groqMessage `json:"messages"`
		Tools               []groqTool    `json:"tools"`
		ToolChoice          string        `json:"tool_choice"`
		ReasoningEffort     string        `json:"reasoning_effort"`
		MaxCompletionTokens int           `json:"max_completion_tokens"`
		Temperature         int           `json:"temperature"`
	}{portfolioToolModel, messages, tools, choice, "low", 900, 0}
	body, err := json.Marshal(payload)
	if err != nil {
		return groqMessage{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.url, bytes.NewReader(body))
	if err != nil {
		return groqMessage{}, err
	}
	req.Header.Set("Authorization", "Bearer "+g.key)
	req.Header.Set("Content-Type", "application/json")
	res, err := g.client.Do(req)
	if err != nil {
		return groqMessage{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return groqMessage{}, fmt.Errorf("Groq returned HTTP %d", res.StatusCode)
	}
	var output struct {
		Choices []struct{ Message groqMessage }
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&output); err != nil {
		return groqMessage{}, err
	}
	if len(output.Choices) == 0 {
		return groqMessage{}, errors.New("Groq returned no choices")
	}
	return output.Choices[0].Message, nil
}
