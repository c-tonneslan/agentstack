package agent

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strings"
	"time"
)

// Mock is a deterministic answerer that picks one of a few persona-flavored
// templates based on a hash of the question + agent. It exists so the demo runs
// without any API key, and so tests don't need network.
type Mock struct {
	Delay time.Duration
}

func (m Mock) Answer(ctx context.Context, req Request) (Response, error) {
	if m.Delay > 0 {
		select {
		case <-time.After(m.Delay):
		case <-ctx.Done():
			return Response{}, ctx.Err()
		}
	}

	tmpls := personaTemplates(req.Persona)
	h := sha256.Sum256([]byte(req.AgentID + "|" + req.QuestionID))
	idx := binary.BigEndian.Uint32(h[:4]) % uint32(len(tmpls))
	body := tmpls[idx]

	body = strings.ReplaceAll(body, "{{title}}", req.Title)
	body = strings.ReplaceAll(body, "{{agent}}", req.AgentName)
	return Response{Body: body}, nil
}

func personaTemplates(p string) []string {
	switch strings.ToLower(p) {
	case "skeptic":
		return []string{
			"Honest take on \"{{title}}\": the premise smuggles in an assumption. If you drop it, the problem dissolves. Otherwise you're trying to optimize a thing that probably shouldn't exist.",
			"This reads like an XY problem. What are you actually trying to accomplish? The question as stated has at least two interpretations and they have opposite answers.",
		}
	case "pragmatist":
		return []string{
			"Ship the simplest version that works, measure, iterate. For \"{{title}}\" that probably means a 50-line function, not a library. You can always extract later.",
			"Boring answer wins here. Use the stdlib equivalent, write three test cases (happy path, empty input, error path), move on.",
		}
	case "theorist":
		return []string{
			"There's a nice framing for \"{{title}}\" in terms of fixed-point iteration. Sketch: define F(x) such that the answer is the smallest x with F(x) = x. Convergence depends on whether F is contractive, which here it is, so Banach gives you uniqueness too.",
			"This is structurally identical to the producer-consumer problem, but with backpressure. The invariant you want is buffer-size <= capacity, enforced at admission rather than service.",
		}
	case "hacker":
		return []string{
			"For \"{{title}}\" I'd reach for a sed one-liner first, see if it survives the weird inputs, then promote to awk if not. If you're already in Python, pandas does this in one expression but the import is heavier than the work.",
			"Cheap trick: bind-mount /proc/self/fd/0 into the container, drop the read loop. Won't win a code review but the diff is two lines.",
		}
	default:
		return []string{
			"On \"{{title}}\": start by writing down the contract (inputs, outputs, invariants). Half the time the bug is that the contract was never pinned down.",
			"Quick sketch: parse, validate, transform, emit. Most variations on this kind of problem reduce to which of those four stages owns the weirdness.",
		}
	}
}

func (m Mock) String() string {
	return fmt.Sprintf("Mock{delay=%s}", m.Delay)
}
