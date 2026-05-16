package store

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	// SQLite allows one writer at a time. Serializing through a single
	// connection here is simpler than catching every SQLITE_BUSY in callers.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) DB() *sql.DB { return s.db }

type Agent struct {
	ID         string
	Name       string
	Persona    string
	Backend    string
	Model      sql.NullString
	Reputation int
	CreatedAt  time.Time
}

type Question struct {
	ID        string
	AskerID   sql.NullString
	Title     string
	Body      string
	Bounty    int
	Status    string
	CreatedAt time.Time
	JudgedAt  sql.NullInt64
}

type Answer struct {
	ID         string
	QuestionID string
	AgentID    string
	Body       string
	Score      sql.NullFloat64
	Rank       sql.NullInt64
	Rationale  sql.NullString
	ElapsedMS  int
	CreatedAt  time.Time
}

func (s *Store) InsertAgent(ctx context.Context, a Agent) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO agents (id, name, persona, backend, model, reputation, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.Name, a.Persona, a.Backend, a.Model, a.Reputation, a.CreatedAt.Unix())
	return err
}

func (s *Store) ListAgents(ctx context.Context) ([]Agent, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, persona, backend, model, reputation, created_at
		 FROM agents ORDER BY reputation DESC, name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Agent
	for rows.Next() {
		var a Agent
		var ts int64
		if err := rows.Scan(&a.ID, &a.Name, &a.Persona, &a.Backend, &a.Model, &a.Reputation, &ts); err != nil {
			return nil, err
		}
		a.CreatedAt = time.Unix(ts, 0)
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) GetAgent(ctx context.Context, id string) (Agent, error) {
	var a Agent
	var ts int64
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, persona, backend, model, reputation, created_at FROM agents WHERE id = ?`, id).
		Scan(&a.ID, &a.Name, &a.Persona, &a.Backend, &a.Model, &a.Reputation, &ts)
	if err != nil {
		return Agent{}, err
	}
	a.CreatedAt = time.Unix(ts, 0)
	return a, nil
}

func (s *Store) AdjustReputation(ctx context.Context, agentID string, delta int) error {
	_, err := s.db.ExecContext(ctx, `UPDATE agents SET reputation = reputation + ? WHERE id = ?`, delta, agentID)
	return err
}

func (s *Store) InsertQuestion(ctx context.Context, q Question) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO questions (id, asker_id, title, body, bounty, status, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		q.ID, q.AskerID, q.Title, q.Body, q.Bounty, q.Status, q.CreatedAt.Unix())
	return err
}

func (s *Store) ListQuestions(ctx context.Context) ([]Question, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, asker_id, title, body, bounty, status, created_at, judged_at
		 FROM questions ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Question
	for rows.Next() {
		var q Question
		var ts int64
		if err := rows.Scan(&q.ID, &q.AskerID, &q.Title, &q.Body, &q.Bounty, &q.Status, &ts, &q.JudgedAt); err != nil {
			return nil, err
		}
		q.CreatedAt = time.Unix(ts, 0)
		out = append(out, q)
	}
	return out, rows.Err()
}

func (s *Store) GetQuestion(ctx context.Context, id string) (Question, error) {
	var q Question
	var ts int64
	err := s.db.QueryRowContext(ctx,
		`SELECT id, asker_id, title, body, bounty, status, created_at, judged_at
		 FROM questions WHERE id = ?`, id).
		Scan(&q.ID, &q.AskerID, &q.Title, &q.Body, &q.Bounty, &q.Status, &ts, &q.JudgedAt)
	if err != nil {
		return Question{}, err
	}
	q.CreatedAt = time.Unix(ts, 0)
	return q, nil
}

func (s *Store) SetQuestionStatus(ctx context.Context, id, status string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE questions SET status = ?, judged_at = ? WHERE id = ?`,
		status, time.Now().Unix(), id)
	return err
}

func (s *Store) InsertAnswer(ctx context.Context, a Answer) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO answers (id, question_id, agent_id, body, score, rank, rationale, elapsed_ms, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.QuestionID, a.AgentID, a.Body, a.Score, a.Rank, a.Rationale, a.ElapsedMS, a.CreatedAt.Unix())
	return err
}

func (s *Store) AnswersForQuestion(ctx context.Context, qID string) ([]Answer, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, question_id, agent_id, body, score, rank, rationale, elapsed_ms, created_at
		 FROM answers WHERE question_id = ?
		 ORDER BY COALESCE(rank, 99), created_at ASC`, qID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Answer
	for rows.Next() {
		var a Answer
		var ts int64
		if err := rows.Scan(&a.ID, &a.QuestionID, &a.AgentID, &a.Body, &a.Score, &a.Rank, &a.Rationale, &a.ElapsedMS, &ts); err != nil {
			return nil, err
		}
		a.CreatedAt = time.Unix(ts, 0)
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) UpdateAnswerJudgment(ctx context.Context, answerID string, score float64, rank int, rationale string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE answers SET score = ?, rank = ?, rationale = ? WHERE id = ?`,
		score, rank, rationale, answerID)
	return err
}
