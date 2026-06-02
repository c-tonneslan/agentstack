package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/c-tonneslan/agentstack/internal/agent"
	"github.com/c-tonneslan/agentstack/internal/judge"
	"github.com/c-tonneslan/agentstack/internal/store"
	"github.com/c-tonneslan/agentstack/internal/worker"
)

// testServer spins up a Server backed by a temp SQLite DB and the real
// templates/static FS from cmd/agentstack so we can exercise the actual
// render path. Returns a teardown.
func testServer(t *testing.T) (*Server, *store.Store, func()) {
	t.Helper()
	tmp := t.TempDir()
	s, err := store.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatalf("store open: %v", err)
	}

	tmplFS := os.DirFS("../../cmd/agentstack/templates")
	staticFS := os.DirFS("../../cmd/agentstack/static")
	reg := agent.NewRegistry()
	reg.Register("mock", agent.Mock{Delay: 0})
	pool := worker.NewPool(s, reg, judge.Heuristic{}, slog.New(slog.NewTextHandler(io.Discard, nil)))

	srv, err := New(s, pool, slog.New(slog.NewTextHandler(io.Discard, nil)), tmplFS, staticFS)
	if err != nil {
		s.Close()
		t.Fatalf("server new: %v", err)
	}
	teardown := func() { s.Close() }
	return srv, s, teardown
}

func TestIndexRenders(t *testing.T) {
	srv, _, teardown := testServer(t)
	defer teardown()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "agentstack") {
		t.Errorf("expected page to mention agentstack, got %q", rec.Body.String())
	}
}

func TestOpenQuestionPageRequestsAutoRefresh(t *testing.T) {
	srv, s, teardown := testServer(t)
	defer teardown()

	// Insert a question with status=open. The template should emit a
	// meta refresh tag so the browser polls until the worker finishes.
	q := store.Question{
		ID:        "abc123",
		Title:     "test",
		Body:      "body",
		Status:    "open",
		CreatedAt: time.Now(),
	}
	if err := s.InsertQuestion(context.Background(), q); err != nil {
		t.Fatalf("insert: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/q/abc123", nil)
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `http-equiv="refresh"`) {
		t.Errorf("expected meta refresh on an open question, got: %s", rec.Body.String())
	}
}

func TestJudgedQuestionPageDoesNotAutoRefresh(t *testing.T) {
	srv, s, teardown := testServer(t)
	defer teardown()

	q := store.Question{
		ID:        "done123",
		Title:     "done",
		Body:      "body",
		Status:    "judged",
		CreatedAt: time.Now(),
	}
	if err := s.InsertQuestion(context.Background(), q); err != nil {
		t.Fatalf("insert: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/q/done123", nil)
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), `http-equiv="refresh"`) {
		t.Errorf("expected no meta refresh on a judged question, got: %s", rec.Body.String())
	}
}

func TestSearchEscapesUserContentButKeepsMark(t *testing.T) {
	srv, s, teardown := testServer(t)
	defer teardown()

	// Body has both a real match term and a `<script>` to make sure we don't
	// leak user-supplied HTML through the snippet path.
	q := store.Question{
		ID:        "q1",
		Title:     "How do channels behave",
		Body:      "<script>alert('xss')</script> a worker reads from a channel until closed",
		Status:    "judged",
		CreatedAt: time.Now(),
	}
	if err := s.InsertQuestion(context.Background(), q); err != nil {
		t.Fatalf("insert: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/search?q=channel", nil)
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if strings.Contains(body, "<script>alert") {
		t.Errorf("snippet leaked raw <script>; body: %s", body)
	}
	if !strings.Contains(body, "<mark>") {
		t.Errorf("expected <mark> in snippet; body: %s", body)
	}
}

func TestSearchEmptyQueryRenders(t *testing.T) {
	srv, _, teardown := testServer(t)
	defer teardown()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/search", nil)
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rec.Code)
	}
}

func TestMissingQuestionIs404(t *testing.T) {
	srv, _, teardown := testServer(t)
	defer teardown()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/q/does-not-exist", nil)
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d", rec.Code)
	}
}
