package judge

import (
	"context"
	"strings"
	"testing"
)

func TestHeuristicRanksLongerOnTopicHigher(t *testing.T) {
	cands := []Candidate{
		{AnswerID: "a", AgentID: "ag1", Body: "yes"},
		{AnswerID: "b", AgentID: "ag2", Body: strings.Repeat("channels with buffered backpressure ", 12)},
		{AnswerID: "c", AgentID: "ag3", Body: strings.Repeat("totally unrelated cooking recipe ", 10)},
	}
	v, err := Heuristic{}.Rank(context.Background(), "channels or mutexes", "buffered channel question", cands)
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 3 {
		t.Fatalf("expected 3 verdicts, got %d", len(v))
	}

	rankByID := map[string]int{}
	for _, vd := range v {
		rankByID[vd.AnswerID] = vd.Rank
	}
	if rankByID["b"] >= rankByID["a"] {
		t.Errorf("expected b (long, on-topic) to outrank a (thin), got %v", rankByID)
	}
	if rankByID["a"] == 0 {
		t.Errorf("ranks not assigned: %v", rankByID)
	}
}

func TestAssignRanksTiesShareRank(t *testing.T) {
	v := []Verdict{
		{AnswerID: "a", Score: 5},
		{AnswerID: "b", Score: 5},
		{AnswerID: "c", Score: 3},
	}
	v = AssignRanks(v)
	byID := map[string]int{}
	for _, x := range v {
		byID[x.AnswerID] = x.Rank
	}
	if byID["a"] != byID["b"] {
		t.Errorf("expected ties to share rank, got %v", byID)
	}
	if byID["c"] <= byID["a"] {
		t.Errorf("expected lower score to get higher rank number, got %v", byID)
	}
}

func TestParseVerdictsHandlesWrapper(t *testing.T) {
	raw := "```json\n[{\"answer_id\":\"ans1\",\"score\":7,\"rationale\":\"good\"}]\n```"
	cands := []Candidate{{AnswerID: "ans1"}}
	out, err := parseVerdicts(raw, cands)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Score != 7 {
		t.Errorf("unexpected: %+v", out)
	}
}
