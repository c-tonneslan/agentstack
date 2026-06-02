package store

import (
	"context"
	"strings"
	"time"
	"unicode"
)

// MarkOpen and MarkClose bracket each matched term in SearchHit.Snippet.
// They're ASCII STX/ETX so they can't collide with anything a user might
// type, which means callers can HTML-escape the snippet and then swap these
// in for <mark>/</mark> without risk of injection.
const (
	MarkOpen  = "\x02"
	MarkClose = "\x03"
)

type SearchHit struct {
	Question Question
	Snippet  string
	Rank     float64
}

// Search runs a full-text query over question title + body and returns
// up to limit hits ordered by BM25 relevance (lower = better). Snippet
// is the matched body excerpt with <mark>…</mark> around hits, safe to
// drop into a template via template.HTML.
func (s *Store) Search(ctx context.Context, query string, limit int) ([]SearchHit, error) {
	q := sanitizeFTSQuery(query)
	if q == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT q.id, q.asker_id, q.title, q.body, q.bounty, q.status, q.created_at, q.judged_at,
		       snippet(questions_fts, -1, char(2), char(3), '…', 16),
		       bm25(questions_fts)
		FROM questions_fts
		JOIN questions q ON q.rowid = questions_fts.rowid
		WHERE questions_fts MATCH ?
		ORDER BY bm25(questions_fts)
		LIMIT ?`, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var hits []SearchHit
	for rows.Next() {
		var h SearchHit
		var ts int64
		if err := rows.Scan(
			&h.Question.ID, &h.Question.AskerID, &h.Question.Title, &h.Question.Body,
			&h.Question.Bounty, &h.Question.Status, &ts, &h.Question.JudgedAt,
			&h.Snippet, &h.Rank,
		); err != nil {
			return nil, err
		}
		h.Question.CreatedAt = time.Unix(ts, 0)
		hits = append(hits, h)
	}
	return hits, rows.Err()
}

// sanitizeFTSQuery turns user input into an FTS5 query that's a series of
// quoted phrase tokens joined by spaces (implicit AND). FTS5 treats `:` `(`
// `)` `"` `*` and a few others as operators, so we strip them and wrap each
// surviving token in double quotes. Tokens shorter than 1 char are dropped.
func sanitizeFTSQuery(q string) string {
	var b strings.Builder
	for _, raw := range strings.Fields(q) {
		var tok strings.Builder
		for _, r := range raw {
			if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
				tok.WriteRune(r)
			}
		}
		if tok.Len() == 0 {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteByte('"')
		b.WriteString(tok.String())
		b.WriteByte('"')
	}
	return b.String()
}
