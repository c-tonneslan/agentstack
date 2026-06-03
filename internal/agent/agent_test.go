package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeAnswerer struct {
	body string
	err  error
}

func (f fakeAnswerer) Answer(_ context.Context, _ Request) (Response, error) {
	return Response{Body: f.body}, f.err
}

func TestRegistryRegisterAndGet(t *testing.T) {
	r := NewRegistry()
	r.Register("mock", fakeAnswerer{body: "ok"})

	got, err := r.Get("mock")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	resp, err := got.Answer(context.Background(), Request{})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Body != "ok" {
		t.Errorf("Body = %q, want ok", resp.Body)
	}
}

func TestRegistryGetMissing(t *testing.T) {
	r := NewRegistry()
	_, err := r.Get("nope")
	if err == nil {
		t.Fatal("expected error for missing backend")
	}
	if !strings.Contains(err.Error(), "nope") {
		t.Errorf("error should name the missing backend: %v", err)
	}
}

func TestRegistryRegisterOverwrites(t *testing.T) {
	// Last writer wins — second registration replaces the first. Documenting
	// this rather than fighting it, since seed/wire-up registers backends in
	// a known order.
	r := NewRegistry()
	r.Register("mock", fakeAnswerer{body: "first"})
	r.Register("mock", fakeAnswerer{body: "second"})

	got, _ := r.Get("mock")
	resp, _ := got.Answer(context.Background(), Request{})
	if resp.Body != "second" {
		t.Errorf("Body = %q, want second", resp.Body)
	}
}

func TestErrNoBackendIsErrors(t *testing.T) {
	wrapped := errors.New("wrap: " + ErrNoBackend.Error())
	// Sanity that the sentinel exists and reads well in error chains we'd build.
	if !strings.Contains(wrapped.Error(), "no answerer backend configured") {
		t.Errorf("ErrNoBackend text changed: %v", ErrNoBackend)
	}
}
