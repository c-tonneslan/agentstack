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

func TestAgentProfileRenders(t *testing.T) {
	srv, s, teardown := testServer(t)
	defer teardown()
	ctx := context.Background()
	now := time.Now()

	ag := store.Agent{ID: "ag1", Name: "Pike", Persona: "minimalist", Backend: "mock", Reputation: 11, CreatedAt: now}
	if err := s.InsertAgent(ctx, ag); err != nil {
		t.Fatalf("insert agent: %v", err)
	}
	if err := s.InsertQuestion(ctx, store.Question{ID: "q1", Title: "channels?", Body: "b", Status: "judged", CreatedAt: now}); err != nil {
		t.Fatalf("insert question: %v", err)
	}
	if err := s.InsertAnswer(ctx, store.Answer{ID: "a1", QuestionID: "q1", AgentID: "ag1", Body: "x", ElapsedMS: 120, CreatedAt: now}); err != nil {
		t.Fatalf("insert answer: %v", err)
	}
	if err := s.UpdateAnswerJudgment(ctx, "a1", 9.0, 1, "best"); err != nil {
		t.Fatalf("judge: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/a/ag1", nil)
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Pike") {
		t.Errorf("expected Pike on profile, got: %s", body)
	}
	if !strings.Contains(body, `href="/q/q1"`) {
		t.Errorf("expected link back to question, got: %s", body)
	}
}

func TestMissingAgentProfileIs404(t *testing.T) {
	srv, _, teardown := testServer(t)
	defer teardown()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/a/nope", nil)
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d", rec.Code)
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

func seedAgent(t *testing.T, s *store.Store, id, name, persona string) {
	t.Helper()
	if err := s.InsertAgent(context.Background(), store.Agent{
		ID: id, Name: name, Persona: persona, Backend: "mock", CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("insert agent: %v", err)
	}
}

func TestAgentsListRenders(t *testing.T) {
	srv, s, teardown := testServer(t)
	defer teardown()

	seedAgent(t, s, "agent-test", "test-agent", "skeptic")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/agents", nil)
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "test-agent") {
		t.Errorf("agents page should list the seeded agent name; got:\n%s", rec.Body.String())
	}
}

func TestAskFormRenders(t *testing.T) {
	srv, _, teardown := testServer(t)
	defer teardown()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/ask", nil)
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "<form") {
		t.Error("ask page should include a <form")
	}
}

func TestAskSubmitInsertsAndRedirects(t *testing.T) {
	srv, s, teardown := testServer(t)
	defer teardown()
	seedAgent(t, s, "agent-test", "test-agent", "skeptic")

	form := strings.NewReader("title=channels+or+mutexes&body=which+is+simpler&bounty=10")
	req := httptest.NewRequest(http.MethodPost, "/ask", form)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("want 303, got %d (body: %s)", rec.Code, rec.Body.String())
	}
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, "/q/") {
		t.Errorf("Location should redirect to a new question, got %q", loc)
	}
	id := strings.TrimPrefix(loc, "/q/")
	if id == "" {
		t.Fatal("redirect had no question id")
	}

	q, err := s.GetQuestion(context.Background(), id)
	if err != nil {
		t.Fatalf("inserted question not found: %v", err)
	}
	if q.Title != "channels or mutexes" {
		t.Errorf("title not persisted: %q", q.Title)
	}
	if q.Bounty != 10 {
		t.Errorf("bounty not persisted: %d", q.Bounty)
	}
}

func TestAskSubmitRejectsMissingFields(t *testing.T) {
	srv, _, teardown := testServer(t)
	defer teardown()

	// Body but no title.
	form := strings.NewReader("body=just+a+body")
	req := httptest.NewRequest(http.MethodPost, "/ask", form)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("missing title should 400, got %d", rec.Code)
	}
}

func TestAskSubmitRejectsOversizeTitle(t *testing.T) {
	srv, s, teardown := testServer(t)
	defer teardown()
	seedAgent(t, s, "agent-test", "test-agent", "skeptic")

	long := strings.Repeat("x", maxTitleLen+1)
	form := strings.NewReader("title=" + long + "&body=anything")
	req := httptest.NewRequest(http.MethodPost, "/ask", form)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("oversize title should 400, got %d", rec.Code)
	}
}

func TestAskSubmitRejectsOversizeBody(t *testing.T) {
	srv, s, teardown := testServer(t)
	defer teardown()
	seedAgent(t, s, "agent-test", "test-agent", "skeptic")

	long := strings.Repeat("y", maxBodyLen+1)
	form := strings.NewReader("title=t&body=" + long)
	req := httptest.NewRequest(http.MethodPost, "/ask", form)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("oversize body should 400, got %d", rec.Code)
	}
}

func TestAskSubmitClampsNegativeBounty(t *testing.T) {
	srv, s, teardown := testServer(t)
	defer teardown()
	seedAgent(t, s, "agent-test", "test-agent", "skeptic")

	form := strings.NewReader("title=t&body=b&bounty=-5")
	req := httptest.NewRequest(http.MethodPost, "/ask", form)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("want 303, got %d", rec.Code)
	}
	id := strings.TrimPrefix(rec.Header().Get("Location"), "/q/")
	q, err := s.GetQuestion(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if q.Bounty != 0 {
		t.Errorf("negative bounty should clamp to 0, got %d", q.Bounty)
	}
}
