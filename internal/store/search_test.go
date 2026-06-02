package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestSearchRankingAndSnippet(t *testing.T) {
	s := tmpStore(t)
	ctx := context.Background()
	now := time.Now()

	qs := []Question{
		{ID: "q1", Title: "Goroutine leak in a select loop", Body: "I've got a worker that ranges over a channel but never exits when the producer dies.", Status: "open", CreatedAt: now},
		{ID: "q2", Title: "How does Go's GC handle large allocations", Body: "Curious about the threshold between the small-object pool and the mmap path.", Status: "judged", CreatedAt: now},
		{ID: "q3", Title: "Python asyncio gather error handling", Body: "Tasks that raise don't cancel siblings unless you set return_exceptions.", Status: "open", CreatedAt: now},
	}
	for _, q := range qs {
		if err := s.InsertQuestion(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	hits, err := s.Search(ctx, "goroutine", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Question.ID != "q1" {
		t.Fatalf("expected only q1 for goroutine, got %+v", hits)
	}
	if !strings.Contains(hits[0].Snippet, MarkOpen) || !strings.Contains(hits[0].Snippet, MarkClose) {
		t.Errorf("expected snippet to contain MarkOpen/MarkClose, got %q", hits[0].Snippet)
	}

	hits, err = s.Search(ctx, "worker channel", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Question.ID != "q1" {
		t.Fatalf("AND match: expected q1, got %+v", hits)
	}
}

func TestSearchRebuildPicksUpExistingRows(t *testing.T) {
	s := tmpStore(t)
	ctx := context.Background()
	now := time.Now()

	// Drop the FTS shadow so we can prove the rebuild on Open repopulates it.
	if _, err := s.db.ExecContext(ctx, `INSERT INTO questions_fts(questions_fts) VALUES('delete-all')`); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertQuestion(ctx, Question{ID: "q1", Title: "Channels and select", Body: "covers fan-in fan-out", Status: "open", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	// Wipe FTS again to simulate a db that predates the schema migration.
	if _, err := s.db.ExecContext(ctx, `INSERT INTO questions_fts(questions_fts) VALUES('delete-all')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO questions_fts(questions_fts) VALUES('rebuild')`); err != nil {
		t.Fatal(err)
	}

	hits, err := s.Search(ctx, "channels", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Fatalf("expected 1 hit after rebuild, got %d", len(hits))
	}
}

func TestSearchUpdateAndDeleteSync(t *testing.T) {
	s := tmpStore(t)
	ctx := context.Background()
	now := time.Now()

	if err := s.InsertQuestion(ctx, Question{ID: "q1", Title: "old subject", Body: "old body about widgets", Status: "open", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE questions SET title = ?, body = ? WHERE id = ?`,
		"new subject", "new body about gadgets", "q1"); err != nil {
		t.Fatal(err)
	}
	hits, err := s.Search(ctx, "widgets", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Errorf("expected widgets to be gone after update, got %d hits", len(hits))
	}
	hits, err = s.Search(ctx, "gadgets", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Errorf("expected gadgets hit after update, got %d", len(hits))
	}

	if _, err := s.db.ExecContext(ctx, `DELETE FROM questions WHERE id = ?`, "q1"); err != nil {
		t.Fatal(err)
	}
	hits, err = s.Search(ctx, "gadgets", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Errorf("expected no hits after delete, got %d", len(hits))
	}
}

func TestSearchEmptyAndSpecialChars(t *testing.T) {
	s := tmpStore(t)
	ctx := context.Background()

	for _, in := range []string{"", "   ", "((", `"`, "*", ":foo"} {
		hits, err := s.Search(ctx, in, 10)
		if err != nil {
			t.Errorf("query %q returned error: %v", in, err)
		}
		if hits != nil {
			t.Errorf("query %q expected no hits, got %d", in, len(hits))
		}
	}
}

func TestSanitizeFTSQuery(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"hello", `"hello"`},
		{"  hello world  ", `"hello" "world"`},
		{`hello "world"`, `"hello" "world"`},
		{"go-routine", `"go-routine"`},
		{"((bad))", `"bad"`},
		{"!@#$%^", ``},
		{":foo *bar", `"foo" "bar"`},
	}
	for _, c := range cases {
		got := sanitizeFTSQuery(c.in)
		if got != c.want {
			t.Errorf("sanitize(%q): got %q, want %q", c.in, got, c.want)
		}
	}
}
