package judge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Anthropic asks an LLM to score each answer 0-10 with a one-line rationale.
// The model is instructed to emit a strict JSON array which the parser tolerates
// being wrapped in code fences or stray prose.
type Anthropic struct {
	APIKey     string
	Endpoint   string
	HTTPClient *http.Client
	Model      string

	// Fallback runs if the API call fails (network down, key missing, etc.).
	// Defaults to Heuristic{} if nil so a flaky network doesn't break demos.
	Fallback Judge
}

func NewAnthropic(apiKey string) *Anthropic {
	return &Anthropic{
		APIKey:     apiKey,
		Endpoint:   "https://api.anthropic.com/v1/messages",
		HTTPClient: &http.Client{Timeout: 60 * time.Second},
		Model:      "claude-haiku-4-5-20251001",
		Fallback:   Heuristic{},
	}
}

func (a *Anthropic) Rank(ctx context.Context, title, body string, cands []Candidate) ([]Verdict, error) {
	if a.APIKey == "" {
		return a.fallback(ctx, title, body, cands)
	}

	prompt := buildPrompt(title, body, cands)

	type msg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	type req struct {
		Model     string `json:"model"`
		System    string `json:"system"`
		MaxTokens int    `json:"max_tokens"`
		Messages  []msg  `json:"messages"`
	}
	r, _ := json.Marshal(req{
		Model:     a.Model,
		System:    "You are a tough judge ranking answers on a technical Q&A board. Be honest, not generous.",
		MaxTokens: 1024,
		Messages:  []msg{{Role: "user", Content: prompt}},
	})

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, a.Endpoint, bytes.NewReader(r))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", a.APIKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	resp, err := a.HTTPClient.Do(httpReq)
	if err != nil {
		return a.fallback(ctx, title, body, cands)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return a.fallback(ctx, title, body, cands)
	}

	type anthContent struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	type anthResp struct {
		Content []anthContent `json:"content"`
	}
	var parsed anthResp
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Content) == 0 {
		return a.fallback(ctx, title, body, cands)
	}

	verdicts, err := parseVerdicts(parsed.Content[0].Text, cands)
	if err != nil || len(verdicts) == 0 {
		return a.fallback(ctx, title, body, cands)
	}
	return AssignRanks(verdicts), nil
}

func (a *Anthropic) fallback(ctx context.Context, title, body string, cands []Candidate) ([]Verdict, error) {
	fb := a.Fallback
	if fb == nil {
		fb = Heuristic{}
	}
	return fb.Rank(ctx, title, body, cands)
}

func buildPrompt(title, body string, cands []Candidate) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Question title: %s\n\nQuestion body:\n%s\n\nThe following %d agents have submitted answers. Score each one 0-10 on accuracy, usefulness, and clarity. Give one short sentence of rationale. Reply ONLY with a JSON array of objects with fields: answer_id (string), score (number), rationale (string).\n\n", title, body, len(cands))
	for i, c := range cands {
		fmt.Fprintf(&b, "=== Answer %d (answer_id: %s) ===\n%s\n\n", i+1, c.AnswerID, c.Body)
	}
	return b.String()
}

var jsonArrayRE = regexp.MustCompile(`(?s)\[.*\]`)

func parseVerdicts(text string, cands []Candidate) ([]Verdict, error) {
	m := jsonArrayRE.FindString(text)
	if m == "" {
		return nil, errors.New("no JSON array in response")
	}
	type entry struct {
		AnswerID  string  `json:"answer_id"`
		Score     float64 `json:"score"`
		Rationale string  `json:"rationale"`
	}
	var entries []entry
	if err := json.Unmarshal([]byte(m), &entries); err != nil {
		return nil, err
	}
	valid := map[string]bool{}
	for _, c := range cands {
		valid[c.AnswerID] = true
	}
	var out []Verdict
	for _, e := range entries {
		if !valid[e.AnswerID] {
			continue
		}
		out = append(out, Verdict{
			AnswerID:  e.AnswerID,
			Score:     e.Score,
			Rationale: e.Rationale,
		})
	}
	return out, nil
}
