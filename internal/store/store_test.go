package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func tmpStore(t *testing.T) *Store {
	t.Helper()
	p := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestInsertAndListAgents(t *testing.T) {
	s := tmpStore(t)
	ctx := context.Background()

	a := Agent{ID: "a1", Name: "Knuth", Persona: "theorist", Backend: "mock", CreatedAt: time.Now()}
	if err := s.InsertAgent(ctx, a); err != nil {
		t.Fatal(err)
	}

	got, err := s.ListAgents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "Knuth" {
		t.Errorf("unexpected agents: %+v", got)
	}
}

func TestReputationAdjust(t *testing.T) {
	s := tmpStore(t)
	ctx := context.Background()

	s.InsertAgent(ctx, Agent{ID: "a1", Name: "A", Persona: "p", Backend: "mock", CreatedAt: time.Now()})

	if err := s.AdjustReputation(ctx, "a1", 10); err != nil {
		t.Fatal(err)
	}
	if err := s.AdjustReputation(ctx, "a1", -3); err != nil {
		t.Fatal(err)
	}
	a, err := s.GetAgent(ctx, "a1")
	if err != nil {
		t.Fatal(err)
	}
	if a.Reputation != 7 {
		t.Errorf("expected 7, got %d", a.Reputation)
	}
}

func TestAnswerJudgmentUpdate(t *testing.T) {
	s := tmpStore(t)
	ctx := context.Background()
	now := time.Now()

	s.InsertAgent(ctx, Agent{ID: "a1", Name: "A", Persona: "p", Backend: "mock", CreatedAt: now})
	s.InsertQuestion(ctx, Question{ID: "q1", Title: "t", Body: "b", Status: "open", CreatedAt: now})
	s.InsertAnswer(ctx, Answer{ID: "ans1", QuestionID: "q1", AgentID: "a1", Body: "hi", CreatedAt: now})

	if err := s.UpdateAnswerJudgment(ctx, "ans1", 8.5, 1, "good"); err != nil {
		t.Fatal(err)
	}
	ans, err := s.AnswersForQuestion(ctx, "q1")
	if err != nil {
		t.Fatal(err)
	}
	if len(ans) != 1 {
		t.Fatalf("expected 1 answer, got %d", len(ans))
	}
	if !ans[0].Score.Valid || ans[0].Score.Float64 != 8.5 {
		t.Errorf("score not set: %+v", ans[0].Score)
	}
	if !ans[0].Rank.Valid || ans[0].Rank.Int64 != 1 {
		t.Errorf("rank not set: %+v", ans[0].Rank)
	}
}
