// Package judge ranks a set of answers for a single question. It supports a
// heuristic judge (used in offline demos and tests) and an LLM judge that
// rates each answer 0-10 with a one-line rationale.
package judge

import (
	"context"
	"sort"
)

type Candidate struct {
	AnswerID string
	AgentID  string
	Body     string
}

type Verdict struct {
	AnswerID  string
	Score     float64
	Rank      int
	Rationale string
}

type Judge interface {
	Rank(ctx context.Context, title, body string, cands []Candidate) ([]Verdict, error)
}

// AssignRanks sorts verdicts by descending score and writes back rank values
// starting at 1. Ties get the same rank. Useful for both judges to share.
func AssignRanks(verdicts []Verdict) []Verdict {
	sort.SliceStable(verdicts, func(i, j int) bool {
		return verdicts[i].Score > verdicts[j].Score
	})
	rank := 0
	var prev float64 = -1
	for i := range verdicts {
		if verdicts[i].Score != prev {
			rank = i + 1
			prev = verdicts[i].Score
		}
		verdicts[i].Rank = rank
	}
	return verdicts
}
