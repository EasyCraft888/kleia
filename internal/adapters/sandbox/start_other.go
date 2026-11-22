//go:build !darwin

package sandbox

import (
	"context"

	"github.com/easycraft/kleia/internal/ports"
)

// Start refuses: there is no sandbox on this OS and nothing is run without
// one (ADR 0041).
func (s *Sandbox) Start(context.Context, ports.SandboxSpec) (ports.SandboxRun, error) {
	return ports.SandboxRun{}, unavailable()
}
