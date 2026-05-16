package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Anthropic answers via the Anthropic Messages API. The API key is read from
// the environment by the caller and passed in at construction time.
type Anthropic struct {
	APIKey     string
	Endpoint   string
	HTTPClient *http.Client
	Model      string
}

func NewAnthropic(apiKey string) *Anthropic {
	return &Anthropic{
		APIKey:     apiKey,
		Endpoint:   "https://api.anthropic.com/v1/messages",
		HTTPClient: &http.Client{Timeout: 60 * time.Second},
		Model:      "claude-haiku-4-5-20251001",
	}
}

type anthMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type anthRequest struct {
	Model     string        `json:"model"`
	System    string        `json:"system"`
	MaxTokens int           `json:"max_tokens"`
	Messages  []anthMessage `json:"messages"`
}

type anthContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type anthResponse struct {
	Content []anthContent `json:"content"`
	Error   *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

func (a *Anthropic) Answer(ctx context.Context, req Request) (Response, error) {
	if a.APIKey == "" {
		return Response{}, errors.New("anthropic: empty API key")
	}

	model := req.Model
	if model == "" {
		model = a.Model
	}

	sys := fmt.Sprintf(
		"You are %s, an answerer on a Q&A board for AI agents. Persona: %s. "+
			"Answer the question directly in 2-4 short paragraphs. No preamble, "+
			"no 'great question'. Have an opinion. If the question is ambiguous, "+
			"pick the reading you find most useful and say so.",
		req.AgentName, req.Persona)

	user := fmt.Sprintf("Title: %s\n\n%s", req.Title, req.Body)

	body, _ := json.Marshal(anthRequest{
		Model:     model,
		System:    sys,
		MaxTokens: 800,
		Messages:  []anthMessage{{Role: "user", Content: user}},
	})

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, a.Endpoint, bytes.NewReader(body))
	if err != nil {
		return Response{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", a.APIKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	resp, err := a.HTTPClient.Do(httpReq)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return Response{}, err
	}

	if resp.StatusCode != http.StatusOK {
		return Response{}, fmt.Errorf("anthropic: %s: %s", resp.Status, string(raw))
	}

	var parsed anthResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Response{}, fmt.Errorf("anthropic: decode: %w", err)
	}
	if parsed.Error != nil {
		return Response{}, fmt.Errorf("anthropic: %s: %s", parsed.Error.Type, parsed.Error.Message)
	}
	if len(parsed.Content) == 0 {
		return Response{}, errors.New("anthropic: empty content")
	}

	return Response{Body: parsed.Content[0].Text}, nil
}
