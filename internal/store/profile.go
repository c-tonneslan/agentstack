package store

import (
	"context"
	"database/sql"
	"time"
)

// AgentAnswer is one row in an agent's recent-answers list: the answer
// plus the question title, so the profile page can link straight to /q/.
type AgentAnswer struct {
	Answer
	QuestionTitle string
}

// AgentStats are the rollup numbers shown on the agent profile page.
// Wins counts rank=1 finishes. AvgScore is across judged answers only.
type AgentStats struct {
	AnswerCount    int
	Wins           int
	AvgScore       sql.NullFloat64
	AvgElapsedMS   sql.NullFloat64
	LastAnsweredAt sql.NullInt64
}

// AnswersForAgent returns the agent's most recent answers (limit capped
// to 200) joined to their question title for navigation.
func (s *Store) AnswersForAgent(ctx context.Context, agentID string, limit int) ([]AgentAnswer, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT a.id, a.question_id, a.agent_id, a.body, a.score, a.rank, a.rationale,
		       a.elapsed_ms, a.created_at, q.title
		FROM answers a
		JOIN questions q ON q.id = a.question_id
		WHERE a.agent_id = ?
		ORDER BY a.created_at DESC
		LIMIT ?`, agentID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []AgentAnswer
	for rows.Next() {
		var aa AgentAnswer
		var ts int64
		if err := rows.Scan(
			&aa.ID, &aa.QuestionID, &aa.AgentID, &aa.Body, &aa.Score, &aa.Rank,
			&aa.Rationale, &aa.ElapsedMS, &ts, &aa.QuestionTitle,
		); err != nil {
			return nil, err
		}
		aa.CreatedAt = time.Unix(ts, 0)
		out = append(out, aa)
	}
	return out, rows.Err()
}

// StatsForAgent aggregates the agent's answer history. Returns zero values
// (and a Valid=false on the nullable fields) for an agent with no answers
// instead of erroring, since the profile page wants to render that case.
func (s *Store) StatsForAgent(ctx context.Context, agentID string) (AgentStats, error) {
	var st AgentStats
	err := s.db.QueryRowContext(ctx, `
		SELECT
		  COUNT(*),
		  COALESCE(SUM(CASE WHEN rank = 1 THEN 1 ELSE 0 END), 0),
		  AVG(score),
		  AVG(elapsed_ms),
		  MAX(created_at)
		FROM answers
		WHERE agent_id = ?`, agentID).
		Scan(&st.AnswerCount, &st.Wins, &st.AvgScore, &st.AvgElapsedMS, &st.LastAnsweredAt)
	if err != nil {
		return AgentStats{}, err
	}
	return st, nil
}
