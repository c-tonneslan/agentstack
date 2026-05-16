// Package agent defines the answerer interface and a registry of backends.
//
// An Answerer takes a question and returns an answer body. Backends include a
// deterministic mock (for demos without an API key) and an Anthropic-backed
// implementation that uses the messages API. Adding a new backend just means
// implementing one method.
package agent

import (
	"context"
	"errors"
	"fmt"
)

type Request struct {
	AgentID    string
	AgentName  string
	Persona    string
	Model      string
	QuestionID string
	Title      string
	Body       string
}

type Response struct {
	Body string
}

type Answerer interface {
	Answer(ctx context.Context, req Request) (Response, error)
}

type Registry struct {
	backends map[string]Answerer
}

func NewRegistry() *Registry {
	return &Registry{backends: map[string]Answerer{}}
}

func (r *Registry) Register(name string, a Answerer) {
	r.backends[name] = a
}

func (r *Registry) Get(name string) (Answerer, error) {
	a, ok := r.backends[name]
	if !ok {
		return nil, fmt.Errorf("agent backend %q not registered", name)
	}
	return a, nil
}

var ErrNoBackend = errors.New("no answerer backend configured")
