// Package commandtest provides doubles to test Commands: a spy handler, a
// scripted Approver and an in-memory journal.
package commandtest

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// Handler is a spy handler. Fn, if set, replaces the default execution (which
// returns Text).
type Handler struct {
	Name   string
	Schema string
	Impact command.Impact
	Trust  command.Trust
	Source ports.TaintSource // family of an untrusted output (ADR 0048)
	// OnceOnly restricts the tool's approvals to "once" (command.Spec).
	OnceOnly bool
	// StopGrace is the tool's wait for its handler after a stop (command.Spec).
	StopGrace time.Duration
	// Activity is how a call reads in the thread (command.Spec); nil: a
	// tool Kleia does not know.
	Activity *command.Activity
	Text     string
	Fn       func(ctx context.Context, args json.RawMessage) (command.Output, error)
	OnRun    func() // called at the start of Run, to check the order of the steps
	mu       sync.Mutex
	calls    []json.RawMessage
}

// NewHandler creates a read-only handler with a trusted output and no
// constraining schema.
func NewHandler(name string) *Handler {
	return &Handler{Name: name, Impact: command.ReadOnly, Trust: command.Trusted, Text: "ok"}
}

// Spec implements command.Handler.
func (h *Handler) Spec() command.Spec {
	schema := h.Schema
	if schema == "" {
		schema = `{"type":"object"}`
	}
	return command.Spec{Name: h.Name, Description: "test tool " + h.Name, InputSchema: json.RawMessage(schema), OnceOnly: h.OnceOnly, StopGrace: h.StopGrace, Activity: h.Activity}
}

// Effects implements command.Handler.
func (h *Handler) Effects() command.Effects {
	return command.Effects{Impact: h.Impact, Output: h.Trust, Source: h.Source}
}

// Run implements command.Handler.
func (h *Handler) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	h.mu.Lock()
	h.calls = append(h.calls, args)
	h.mu.Unlock()
	if h.OnRun != nil {
		h.OnRun()
	}
	if h.Fn != nil {
		return h.Fn(ctx, args)
	}
	return command.Output{Text: h.Text}, nil
}

// Calls returns the arguments received by each call to Run.
func (h *Handler) Calls() []json.RawMessage {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]json.RawMessage(nil), h.calls...)
}
