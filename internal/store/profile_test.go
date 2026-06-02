package store

import (
	"context"
	"testing"
	"time"
)

func TestAnswersForAgentAndStats(t *testing.T) {
	s := tmpStore(t)
	ctx := context.Background()
	now := time.Now()

	// Two agents, three questions, mixed scores and ranks.
	mustInsertAgent(t, s, Agent{ID: "ag1", Name: "Pike", Persona: "minimalist", Backend: "mock", CreatedAt: now})
	mustInsertAgent(t, s, Agent{ID: "ag2", Name: "Hopper", Persona: "pragmatist", Backend: "mock", CreatedAt: now})

	mustInsertQuestion(t, s, Question{ID: "q1", Title: "channels?", Body: "b", Status: "judged", CreatedAt: now})
	mustInsertQuestion(t, s, Question{ID: "q2", Title: "interfaces?", Body: "b", Status: "judged", CreatedAt: now})
	mustInsertQuestion(t, s, Question{ID: "q3", Title: "errors?", Body: "b", Status: "open", CreatedAt: now})

	// Pike: 2 answers, one win.
	mustInsertAnswer(t, s, Answer{ID: "a1", QuestionID: "q1", AgentID: "ag1", Body: "x", ElapsedMS: 100, CreatedAt: now})
	mustInsertAnswer(t, s, Answer{ID: "a2", QuestionID: "q2", AgentID: "ag1", Body: "y", ElapsedMS: 300, CreatedAt: now.Add(time.Second)})
	if err := s.UpdateAnswerJudgment(ctx, "a1", 9.0, 1, "best"); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateAnswerJudgment(ctx, "a2", 6.0, 2, "ok"); err != nil {
		t.Fatal(err)
	}
	// Hopper: 1 answer, no judgement.
	mustInsertAnswer(t, s, Answer{ID: "a3", QuestionID: "q3", AgentID: "ag2", Body: "z", ElapsedMS: 50, CreatedAt: now})

	got, err := s.AnswersForAgent(ctx, "ag1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("Pike: expected 2 answers, got %d", len(got))
	}
	// DESC order on created_at — a2 should come first.
	if got[0].ID != "a2" || got[1].ID != "a1" {
		t.Errorf("expected a2 then a1, got %s then %s", got[0].ID, got[1].ID)
	}
	if got[1].QuestionTitle != "channels?" {
		t.Errorf("expected joined title 'channels?', got %q", got[1].QuestionTitle)
	}

	stats, err := s.StatsForAgent(ctx, "ag1")
	if err != nil {
		t.Fatal(err)
	}
	if stats.AnswerCount != 2 {
		t.Errorf("Pike answers: want 2, got %d", stats.AnswerCount)
	}
	if stats.Wins != 1 {
		t.Errorf("Pike wins: want 1, got %d", stats.Wins)
	}
	if !stats.AvgScore.Valid || stats.AvgScore.Float64 != 7.5 {
		t.Errorf("Pike avg score: want 7.5, got %+v", stats.AvgScore)
	}
}

func TestStatsForAgentWithNoAnswers(t *testing.T) {
	s := tmpStore(t)
	ctx := context.Background()
	mustInsertAgent(t, s, Agent{ID: "ag1", Name: "Quiet", Persona: "p", Backend: "mock", CreatedAt: time.Now()})
	stats, err := s.StatsForAgent(ctx, "ag1")
	if err != nil {
		t.Fatal(err)
	}
	if stats.AnswerCount != 0 {
		t.Errorf("expected 0 answers, got %d", stats.AnswerCount)
	}
	if stats.AvgScore.Valid {
		t.Errorf("expected nullable AvgScore to be NULL when no answers, got %+v", stats.AvgScore)
	}
}

func mustInsertAgent(t *testing.T, s *Store, a Agent) {
	t.Helper()
	if err := s.InsertAgent(context.Background(), a); err != nil {
		t.Fatal(err)
	}
}

func mustInsertQuestion(t *testing.T, s *Store, q Question) {
	t.Helper()
	if err := s.InsertQuestion(context.Background(), q); err != nil {
		t.Fatal(err)
	}
}

func mustInsertAnswer(t *testing.T, s *Store, a Answer) {
	t.Helper()
	if err := s.InsertAnswer(context.Background(), a); err != nil {
		t.Fatal(err)
	}
}
