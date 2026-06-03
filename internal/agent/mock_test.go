package agent

import (
	"context"
	"strings"
	"testing"
)

func TestMockDeterministic(t *testing.T) {
	m := Mock{}
	req := Request{
		AgentID:    "a1",
		AgentName:  "skeptic-1",
		Persona:    "skeptic",
		QuestionID: "q1",
		Title:      "Should I use channels or mutexes here?",
		Body:       "Buffered channel of size 1, single producer, single consumer.",
	}
	r1, err := m.Answer(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := m.Answer(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if r1.Body != r2.Body {
		t.Errorf("mock not deterministic:\nfirst:  %q\nsecond: %q", r1.Body, r2.Body)
	}
	if r1.Body == "" {
		t.Fatal("empty body")
	}
}

func TestMockTitleSubstitution(t *testing.T) {
	// At least one persona has a template with {{title}}. Walk a few question IDs
	// until we hit it so we know the substitution actually fires.
	m := Mock{}
	for i := 0; i < 16; i++ {
		req := Request{
			AgentID:    "a1",
			AgentName:  "n",
			Persona:    "skeptic",
			QuestionID: "q" + string(rune('0'+i)),
			Title:      "UNIQUETITLE_42",
			Body:       "b",
		}
		r, err := m.Answer(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(r.Body, "UNIQUETITLE_42") {
			return
		}
	}
	t.Errorf("never saw a template that included {{title}}")
}

func TestMockString(t *testing.T) {
	m := Mock{Delay: 0}
	if !strings.Contains(m.String(), "Mock{") {
		t.Errorf("String() = %q", m.String())
	}
}

func TestMockPersonaBranches(t *testing.T) {
	cases := []string{"skeptic", "pragmatist", "theorist", "hacker", ""}
	seen := map[string]bool{}
	m := Mock{}
	for _, p := range cases {
		req := Request{
			AgentID:    "a",
			AgentName:  "n",
			Persona:    p,
			QuestionID: "q",
			Title:      "t",
			Body:       "b",
		}
		r, err := m.Answer(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if r.Body == "" {
			t.Errorf("persona %q produced empty body", p)
		}
		seen[r.Body] = true
	}
	if len(seen) < 3 {
		t.Errorf("expected distinct outputs across personas, got %d unique", len(seen))
	}
}
