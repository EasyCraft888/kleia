// Package codetest is a double of ports.CodeEngine: it records the runs and
// answers each one with the result its Answer function gives.
package codetest

import (
	"context"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
)

// Engine is a ports.CodeEngine double.
type Engine struct {
	mu   sync.Mutex
	runs []ports.CodeRun
	// Answer gives the result of a run; nil: every run ends "ok" without
	// output.
	Answer func(run ports.CodeRun) (ports.CodeResult, error)
}

var _ ports.CodeEngine = (*Engine)(nil)

// Run implements ports.CodeEngine.
func (engine *Engine) Run(_ context.Context, run ports.CodeRun) (ports.CodeResult, error) {
	engine.mu.Lock()
	engine.runs = append(engine.runs, run)
	answer := engine.Answer
	engine.mu.Unlock()
	if answer == nil {
		return ports.CodeResult{Outcome: ports.CodeOK}, nil
	}
	return answer(run)
}

// Runs returns the runs received, in order.
func (engine *Engine) Runs() []ports.CodeRun {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	return append([]ports.CodeRun(nil), engine.runs...)
}
