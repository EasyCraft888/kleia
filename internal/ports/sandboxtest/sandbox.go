// Package sandboxtest provides a scripted fake ports.Sandbox for tests. It
// records each Start and spawns nothing.
package sandboxtest

import (
	"context"
	"slices"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.Sandbox = (*Sandbox)(nil)

// Sandbox is a fake ports.Sandbox, safe for concurrent use.
type Sandbox struct {
	mu     sync.Mutex
	err    error
	starts []ports.SandboxSpec
	stops  int
}

// New returns a fake whose Start succeeds.
func New() *Sandbox { return &Sandbox{} }

// Fail makes every following Start return err (nil restores success). The
// start is still recorded.
func (f *Sandbox) Fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

// Starts returns the specs of every Start, in order.
func (f *Sandbox) Starts() []ports.SandboxSpec {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Clone(f.starts)
	for i := range out {
		out[i].Args = slices.Clone(out[i].Args)
	}
	return out
}

// Stops returns how many times a returned run was stopped.
func (f *Sandbox) Stops() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stops
}

// Start records spec and returns a run with a fake endpoint and no token.
func (f *Sandbox) Start(_ context.Context, spec ports.SandboxSpec) (ports.SandboxRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	spec.Args = slices.Clone(spec.Args)
	f.starts = append(f.starts, spec)
	if f.err != nil {
		return ports.SandboxRun{}, f.err
	}
	return ports.SandboxRun{
		Endpoint: "/sandboxtest/kleia.sock",
		Stop: func(context.Context) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.stops++
			return nil
		},
	}, nil
}
