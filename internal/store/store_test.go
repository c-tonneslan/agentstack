package store

import (
	"context"
	"database/sql"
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

func TestListQuestionsNewestFirst(t *testing.T) {
	s := tmpStore(t)
	ctx := context.Background()
	t0 := time.Now()

	// Three questions, inserted in calendar order. ListQuestions sorts by
	// created_at DESC so the third one should land first.
	for i, q := range []Question{
		{ID: "q1", Title: "first", Body: "b", Status: "open", CreatedAt: t0},
		{ID: "q2", Title: "second", Body: "b", Status: "open", CreatedAt: t0.Add(1 * time.Minute)},
		{ID: "q3", Title: "third", Body: "b", Status: "open", CreatedAt: t0.Add(2 * time.Minute)},
	} {
		if err := s.InsertQuestion(ctx, q); err != nil {
			t.Fatalf("insert %d: %v", i, err)
		}
	}

	out, err := s.ListQuestions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 3 {
		t.Fatalf("got %d questions, want 3", len(out))
	}
	if out[0].ID != "q3" || out[1].ID != "q2" || out[2].ID != "q1" {
		t.Errorf("unexpected order: %s, %s, %s", out[0].ID, out[1].ID, out[2].ID)
	}
}

func TestGetQuestion(t *testing.T) {
	s := tmpStore(t)
	ctx := context.Background()
	now := time.Now()

	// asker_id has a FK to agents; seed the asker first.
	if err := s.InsertAgent(ctx, Agent{ID: "asker", Name: "Asker", Persona: "p", Backend: "mock", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertQuestion(ctx, Question{
		ID: "q1", AskerID: sql.NullString{String: "asker", Valid: true},
		Title: "channels?", Body: "buffered", Bounty: 5,
		Status: "open", CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	q, err := s.GetQuestion(ctx, "q1")
	if err != nil {
		t.Fatalf("GetQuestion: %v", err)
	}
	if q.Title != "channels?" || q.Bounty != 5 || q.AskerID.String != "asker" {
		t.Errorf("round-trip mismatch: %+v", q)
	}
	// created_at is stored as unix seconds, so reconstructed time is at
	// second precision. Trust the second-level comparison here.
	if q.CreatedAt.Unix() != now.Unix() {
		t.Errorf("CreatedAt mismatch: %v vs %v", q.CreatedAt, now)
	}
}

func TestGetQuestionMissingReturnsError(t *testing.T) {
	s := tmpStore(t)
	if _, err := s.GetQuestion(context.Background(), "nope"); err == nil {
		t.Fatal("expected error for missing question")
	}
}

func TestSetQuestionStatusUpdatesJudgedAt(t *testing.T) {
	s := tmpStore(t)
	ctx := context.Background()
	now := time.Now()

	if err := s.InsertQuestion(ctx, Question{
		ID: "q1", Title: "t", Body: "b", Status: "open", CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	q, _ := s.GetQuestion(ctx, "q1")
	if q.JudgedAt.Valid {
		t.Fatal("freshly inserted question should not have a judged_at")
	}

	if err := s.SetQuestionStatus(ctx, "q1", "judged"); err != nil {
		t.Fatal(err)
	}

	q, _ = s.GetQuestion(ctx, "q1")
	if q.Status != "judged" {
		t.Errorf("Status = %q, want judged", q.Status)
	}
	if !q.JudgedAt.Valid {
		t.Error("SetQuestionStatus should populate judged_at")
	}
}

func TestDBExposesUnderlyingHandle(t *testing.T) {
	// DB() is the escape hatch for code that wants direct sqlx access (the
	// FTS rebuild path uses it). Just confirm it's non-nil and pingable.
	s := tmpStore(t)
	if s.DB() == nil {
		t.Fatal("DB() returned nil")
	}
	if err := s.DB().PingContext(context.Background()); err != nil {
		t.Errorf("DB().Ping: %v", err)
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
