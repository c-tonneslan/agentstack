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

func TestParseVerdictsDropsUnknownAnswerIDs(t *testing.T) {
	// Models sometimes hallucinate answer_ids that weren't in the prompt;
	// those should be silently dropped, not promoted to verdicts.
	raw := `[
		{"answer_id":"real","score":7,"rationale":"ok"},
		{"answer_id":"made-up","score":9,"rationale":"didn't exist"}
	]`
	cands := []Candidate{{AnswerID: "real"}}
	out, err := parseVerdicts(raw, cands)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].AnswerID != "real" {
		t.Errorf("unexpected: %+v", out)
	}
}

func TestParseVerdictsErrorsOnNoJSON(t *testing.T) {
	_, err := parseVerdicts("the model wandered off and wrote prose", []Candidate{{AnswerID: "a"}})
	if err == nil {
		t.Fatal("expected error when response has no JSON array")
	}
}

func TestParseVerdictsErrorsOnMalformedJSON(t *testing.T) {
	_, err := parseVerdicts(`[{"answer_id": "a", "score":`, []Candidate{{AnswerID: "a"}})
	if err == nil {
		t.Fatal("expected error on truncated JSON")
	}
}

func TestBuildPromptIncludesEveryAnswer(t *testing.T) {
	cands := []Candidate{
		{AnswerID: "ans-1", Body: "first answer"},
		{AnswerID: "ans-2", Body: "second answer"},
	}
	p := buildPrompt("How do channels work?", "buffered, single producer", cands)

	for _, want := range []string{
		"Question title: How do channels work?",
		"buffered, single producer",
		"2 agents",
		"answer_id: ans-1",
		"answer_id: ans-2",
		"first answer",
		"second answer",
		"JSON array",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt missing %q\n---\n%s", want, p)
		}
	}
}

type stubFallback struct {
	called    bool
	returnErr error
}

func (s *stubFallback) Rank(_ context.Context, _, _ string, cands []Candidate) ([]Verdict, error) {
	s.called = true
	if s.returnErr != nil {
		return nil, s.returnErr
	}
	out := make([]Verdict, len(cands))
	for i, c := range cands {
		out[i] = Verdict{AnswerID: c.AnswerID, Score: float64(len(cands) - i), Rank: i + 1}
	}
	return out, nil
}

func TestAnthropicFallbackPrefersConfiguredJudge(t *testing.T) {
	stub := &stubFallback{}
	a := &Anthropic{Fallback: stub}
	cands := []Candidate{{AnswerID: "a"}, {AnswerID: "b"}}

	out, err := a.fallback(context.Background(), "t", "b", cands)
	if err != nil {
		t.Fatal(err)
	}
	if !stub.called {
		t.Error("configured Fallback wasn't called")
	}
	if len(out) != 2 {
		t.Errorf("unexpected verdict count: %d", len(out))
	}
}

func TestAnthropicFallbackDefaultsToHeuristic(t *testing.T) {
	// No Fallback set; should fall back to Heuristic{} rather than nil-deref.
	a := &Anthropic{}
	cands := []Candidate{
		{AnswerID: "a", Body: "yes"},
		{AnswerID: "b", Body: strings.Repeat("channels ", 20)},
	}
	out, err := a.fallback(context.Background(), "channels", "x", cands)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 {
		t.Errorf("expected 2 verdicts, got %d", len(out))
	}
}

func TestNewAnthropic(t *testing.T) {
	a := NewAnthropic("test-key")
	if a == nil {
		t.Fatal("NewAnthropic returned nil")
	}
	if a.APIKey != "test-key" {
		t.Errorf("APIKey = %q", a.APIKey)
	}
	if a.Model == "" {
		t.Error("default Model is empty")
	}
	if a.Fallback == nil {
		t.Error("default Fallback should be Heuristic{}")
	}
}

func TestAnthropicRankWithoutAPIKey(t *testing.T) {
	// No API key means Rank should immediately fall back rather than try
	// the network. Catches a regression where the empty-key guard was
	// missed and the call hit the real endpoint.
	a := &Anthropic{} // no APIKey, no Fallback -> defaults to Heuristic
	cands := []Candidate{
		{AnswerID: "a", Body: "yes"},
		{AnswerID: "b", Body: strings.Repeat("channels ", 20)},
	}
	out, err := a.Rank(context.Background(), "channels", "x", cands)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 {
		t.Errorf("expected 2 verdicts, got %d", len(out))
	}
}
