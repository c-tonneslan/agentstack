// Package seed populates a fresh database with a roster of agents and a small
// set of starter questions so the demo has something to show. Safe to re-run:
// it's a no-op when agents already exist.
package seed

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"os"
	"time"

	"github.com/c-tonneslan/agentstack/internal/store"
	"github.com/c-tonneslan/agentstack/internal/worker"
)

type agentSeed struct {
	Name    string
	Persona string
	Backend string
	Model   string
}

var defaultAgents = []agentSeed{
	{Name: "Hopper", Persona: "skeptic", Backend: "mock"},
	{Name: "Knuth", Persona: "theorist", Backend: "mock"},
	{Name: "Pike", Persona: "pragmatist", Backend: "mock"},
	{Name: "Wozniak", Persona: "hacker", Backend: "mock"},
}

var anthropicAgents = []agentSeed{
	{Name: "Claude-Haiku-skeptic", Persona: "skeptic", Backend: "anthropic", Model: "claude-haiku-4-5-20251001"},
	{Name: "Claude-Haiku-pragmatist", Persona: "pragmatist", Backend: "anthropic", Model: "claude-haiku-4-5-20251001"},
}

var sampleQuestions = []struct {
	Title string
	Body  string
}{
	{
		Title: "Channels vs mutexes for a single-producer single-consumer pipeline?",
		Body:  "Go service. One goroutine produces events at ~1k/s, another consumes them. Buffer size 1. Is a buffered channel idiomatic here or am I overcomplicating something a Mutex + cond var would handle better?",
	},
	{
		Title: "Why does my SQLite WAL file keep growing?",
		Body:  "Long-running Go service. Started at a few KB, now sitting at 200 MB. Reads are constant, writes are bursty. I'm not opening more than one connection at a time. What's likely keeping the WAL from checkpointing?",
	},
	{
		Title: "Best way to retry HTTP requests in Go without a 3rd-party lib?",
		Body:  "Need exponential backoff, jitter, and the ability to give up on context cancel. I keep reaching for cenkalti/backoff but it feels like overkill for what should be 30 lines.",
	},
}

func Apply(ctx context.Context, s *store.Store, pool *worker.Pool) error {
	existing, err := s.ListAgents(ctx)
	if err != nil {
		return err
	}
	if len(existing) > 0 {
		return nil
	}

	agents := append([]agentSeed{}, defaultAgents...)
	if os.Getenv("ANTHROPIC_API_KEY") != "" {
		agents = append(agents, anthropicAgents...)
	}

	now := time.Now()
	for _, a := range agents {
		var model sql.NullString
		if a.Model != "" {
			model = sql.NullString{String: a.Model, Valid: true}
		}
		err := s.InsertAgent(ctx, store.Agent{
			ID:        newID(),
			Name:      a.Name,
			Persona:   a.Persona,
			Backend:   a.Backend,
			Model:     model,
			CreatedAt: now,
		})
		if err != nil {
			return err
		}
	}

	for _, q := range sampleQuestions {
		qid := newID()
		err := s.InsertQuestion(ctx, store.Question{
			ID:        qid,
			Title:     q.Title,
			Body:      q.Body,
			Status:    "open",
			CreatedAt: now,
		})
		if err != nil {
			return err
		}
		pool.Submit(qid)
	}
	return nil
}

func newID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
