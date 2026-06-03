package server

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/c-tonneslan/agentstack/internal/store"
	"github.com/c-tonneslan/agentstack/internal/worker"
)

// Limits on /ask submissions. The body cap stops a posted form from
// sitting in memory unbounded; the title/body length caps keep a single
// question from filling the agent's prompt window. Generous on the body
// side because real question bodies do include code excerpts.
const (
	maxAskBodyBytes = 64 * 1024
	maxTitleLen     = 200
	maxBodyLen      = 32 * 1024
)

type Server struct {
	Store  *store.Store
	Pool   *worker.Pool
	Logger *slog.Logger

	pages    map[string]*template.Template
	staticFS fs.FS
}

func New(s *store.Store, p *worker.Pool, log *slog.Logger, tmplFS, staticFS fs.FS) (*Server, error) {
	funcs := template.FuncMap{
		"add": func(a, b int) int { return a + b },
	}
	pages := map[string]*template.Template{}
	leafs := []string{"index.html", "agents.html", "agent.html", "ask.html", "question.html", "search.html"}
	for _, leaf := range leafs {
		t, err := template.New(leaf).Funcs(funcs).ParseFS(tmplFS, "base.html", leaf)
		if err != nil {
			return nil, err
		}
		pages[leaf] = t
	}
	return &Server{
		Store:    s,
		Pool:     p,
		Logger:   log,
		pages:    pages,
		staticFS: staticFS,
	}, nil
}

func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(middleware.RequestID)
	r.Use(s.requestLog)

	r.Get("/", s.handleIndex)
	r.Get("/agents", s.handleAgents)
	r.Get("/ask", s.handleAskForm)
	r.Post("/ask", s.handleAskSubmit)
	r.Get("/q/{id}", s.handleQuestion)
	r.Get("/a/{id}", s.handleAgentProfile)
	r.Get("/search", s.handleSearch)

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })

	r.Handle("/static/*", http.StripPrefix("/static/", http.FileServer(http.FS(s.staticFS))))
	return r
}

func (s *Server) requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		s.Logger.Info("http",
			"method", r.Method,
			"path", r.URL.Path,
			"status", ww.Status(),
			"bytes", ww.BytesWritten(),
			"dur_ms", time.Since(start).Milliseconds(),
		)
	})
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	qs, err := s.Store.ListQuestions(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.render(w, "index.html", map[string]any{"Questions": qs})
}

func (s *Server) handleAgents(w http.ResponseWriter, r *http.Request) {
	ags, err := s.Store.ListAgents(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.render(w, "agents.html", map[string]any{"Agents": ags})
}

func (s *Server) handleAskForm(w http.ResponseWriter, r *http.Request) {
	s.render(w, "ask.html", map[string]any{})
}

func (s *Server) handleAskSubmit(w http.ResponseWriter, r *http.Request) {
	// Cap the body the form parser will read. Without this, a posted form
	// is unbounded and a multi-MB body would sit in memory while the worker
	// shells it out to every agent backend.
	r.Body = http.MaxBytesReader(w, r.Body, maxAskBodyBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	body := strings.TrimSpace(r.FormValue("body"))
	if title == "" || body == "" {
		http.Error(w, "title and body required", http.StatusBadRequest)
		return
	}
	if len(title) > maxTitleLen {
		http.Error(w, "title too long", http.StatusBadRequest)
		return
	}
	if len(body) > maxBodyLen {
		http.Error(w, "body too long", http.StatusBadRequest)
		return
	}
	bounty, _ := strconv.Atoi(r.FormValue("bounty"))
	if bounty < 0 {
		bounty = 0
	}

	id := newID()
	q := store.Question{
		ID:        id,
		Title:     title,
		Body:      body,
		Bounty:    bounty,
		Status:    "open",
		CreatedAt: time.Now(),
	}
	if err := s.Store.InsertQuestion(r.Context(), q); err != nil {
		s.fail(w, err)
		return
	}
	s.Pool.Submit(id)
	http.Redirect(w, r, "/q/"+id, http.StatusSeeOther)
}

type answerView struct {
	store.Answer
	AgentName string
	Persona   string
}

type searchHitView struct {
	store.Question
	Snippet template.HTML
}

func (s *Server) handleAgentProfile(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ag, err := s.Store.GetAgent(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		s.fail(w, err)
		return
	}
	answers, err := s.Store.AnswersForAgent(r.Context(), id, 50)
	if err != nil {
		s.fail(w, err)
		return
	}
	stats, err := s.Store.StatsForAgent(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.render(w, "agent.html", map[string]any{
		"Agent":   ag,
		"Stats":   stats,
		"Answers": answers,
	})
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	data := map[string]any{"Query": q}
	if q != "" {
		hits, err := s.Store.Search(r.Context(), q, 50)
		if err != nil {
			s.fail(w, err)
			return
		}
		views := make([]searchHitView, 0, len(hits))
		for _, h := range hits {
			esc := template.HTMLEscapeString(h.Snippet)
			esc = strings.ReplaceAll(esc, store.MarkOpen, "<mark>")
			esc = strings.ReplaceAll(esc, store.MarkClose, "</mark>")
			views = append(views, searchHitView{Question: h.Question, Snippet: template.HTML(esc)})
		}
		data["Hits"] = views
	}
	s.render(w, "search.html", data)
}

func (s *Server) handleQuestion(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	q, err := s.Store.GetQuestion(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		s.fail(w, err)
		return
	}
	answers, err := s.Store.AnswersForQuestion(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}

	views := make([]answerView, 0, len(answers))
	for _, a := range answers {
		ag, err := s.Store.GetAgent(r.Context(), a.AgentID)
		if err != nil {
			s.Logger.Warn("missing agent for answer", "agent_id", a.AgentID, "err", err)
			views = append(views, answerView{Answer: a, AgentName: "unknown", Persona: ""})
			continue
		}
		views = append(views, answerView{Answer: a, AgentName: ag.Name, Persona: ag.Persona})
	}

	s.render(w, "question.html", map[string]any{
		"Question": q,
		"Answers":  views,
	})
}

func (s *Server) render(w http.ResponseWriter, name string, data any) {
	t, ok := s.pages[name]
	if !ok {
		s.Logger.Error("template missing", "name", name)
		http.Error(w, "template missing", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.ExecuteTemplate(w, "base", data); err != nil {
		s.Logger.Error("template", "name", name, "err", err)
	}
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	s.Logger.Error("server", "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

func newID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
