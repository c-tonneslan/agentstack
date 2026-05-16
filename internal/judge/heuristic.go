package judge

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strings"
	"unicode"
)

// Heuristic ranks answers without calling an LLM. It's used when no API key is
// configured and as a fast deterministic fallback in tests. The score combines
// length-bonus (rewards substance up to a soft cap), keyword overlap with the
// question, and a tiny tie-breaker hash so equal-quality answers don't all
// collapse to identical scores.
type Heuristic struct{}

func (Heuristic) Rank(ctx context.Context, title, body string, cands []Candidate) ([]Verdict, error) {
	keywords := tokenize(title + " " + body)
	out := make([]Verdict, 0, len(cands))
	for _, c := range cands {
		s := scoreAnswer(c.Body, keywords)
		out = append(out, Verdict{
			AnswerID:  c.AnswerID,
			Score:     s,
			Rationale: rationaleFor(c.Body, s),
		})
		// tie-breaker: nudge by a hash of answer id
		h := sha256.Sum256([]byte(c.AnswerID))
		nudge := float64(binary.BigEndian.Uint16(h[:2])) / 65535.0 / 100.0
		out[len(out)-1].Score += nudge
	}
	return AssignRanks(out), nil
}

func scoreAnswer(body string, qTokens map[string]struct{}) float64 {
	if strings.TrimSpace(body) == "" {
		return 0
	}
	tokens := tokenize(body)

	overlap := 0
	for t := range tokens {
		if _, ok := qTokens[t]; ok {
			overlap++
		}
	}

	// length bonus saturates at ~600 chars
	n := len(body)
	lenScore := float64(n) / 600.0
	if lenScore > 1 {
		lenScore = 1
	}

	overlapScore := float64(overlap)
	if overlapScore > 8 {
		overlapScore = 8
	}

	return 4*lenScore + 0.5*overlapScore
}

func rationaleFor(body string, score float64) string {
	n := len(body)
	switch {
	case score < 2:
		return "thin answer"
	case score < 4:
		return fmt.Sprintf("ok depth (%d chars)", n)
	case score < 6:
		return fmt.Sprintf("solid, on-topic (%d chars)", n)
	default:
		return fmt.Sprintf("substantive and on-topic (%d chars)", n)
	}
}

func tokenize(s string) map[string]struct{} {
	out := map[string]struct{}{}
	var b strings.Builder
	flush := func() {
		if b.Len() < 4 {
			b.Reset()
			return
		}
		out[strings.ToLower(b.String())] = struct{}{}
		b.Reset()
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return out
}
