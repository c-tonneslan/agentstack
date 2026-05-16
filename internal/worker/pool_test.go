package worker

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/c-tonneslan/agentstack/internal/agent"
	"github.com/c-tonneslan/agentstack/internal/judge"
	"github.com/c-tonneslan/agentstack/internal/store"
)

func TestPoolEndToEnd(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.db")
	s, err := store.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ctx := context.Background()
	now := time.Now()

	for _, ag := range []store.Agent{
		{ID: "a1", Name: "A", Persona: "skeptic", Backend: "mock", CreatedAt: now},
		{ID: "a2", Name: "B", Persona: "pragmatist", Backend: "mock", CreatedAt: now},
		{ID: "a3", Name: "C", Persona: "theorist", Backend: "mock", CreatedAt: now},
	} {
		if err := s.InsertAgent(ctx, ag); err != nil {
			t.Fatal(err)
		}
	}

	if err := s.InsertQuestion(ctx, store.Question{
		ID: "q1", Title: "test", Body: "body", Status: "open", CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	reg := agent.NewRegistry()
	reg.Register("mock", agent.Mock{})

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	pool := NewPool(s, reg, judge.Heuristic{}, log)
	pool.AnswerTimeout = 5 * time.Second
	pool.Start(ctx, 2)

	pool.Submit("q1")

	// Wait for the question to be judged.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		q, err := s.GetQuestion(ctx, "q1")
		if err != nil {
			t.Fatal(err)
		}
		if q.Status == "judged" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	pool.Stop()
	<-pool.Done()

	q, _ := s.GetQuestion(ctx, "q1")
	if q.Status != "judged" {
		t.Fatalf("question not judged in time, status=%s", q.Status)
	}

	answers, err := s.AnswersForQuestion(ctx, "q1")
	if err != nil {
		t.Fatal(err)
	}
	if len(answers) != 3 {
		t.Fatalf("expected 3 answers, got %d", len(answers))
	}
	for _, a := range answers {
		if !a.Rank.Valid {
			t.Errorf("answer %s missing rank", a.ID)
		}
	}

	winnerCount := 0
	for _, a := range answers {
		if a.Rank.Int64 == 1 {
			winnerCount++
		}
	}
	if winnerCount < 1 {
		t.Errorf("no winning answer; ranks: %+v", answers)
	}

	// Reputation: at least one agent should have > 0.
	agents, _ := s.ListAgents(ctx)
	totalRep := 0
	for _, a := range agents {
		totalRep += a.Reputation
	}
	if totalRep == 0 {
		t.Errorf("expected reputation to be distributed, total=0")
	}
}
