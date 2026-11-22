package ports

import "context"

// SandboxSpec is what a caller asks a Sandbox to run (ADR 0041). The
// process may touch the executable and the model file, both read-only, and
// the scratch directory, which Kleia owns; nothing else.
type SandboxSpec struct {
	// Executable is the absolute path of the program to run.
	Executable string
	// Args are extra arguments, appended after the ones the sandbox sets
	// itself (the listen endpoint).
	Args []string
	// ModelPath is the absolute path of the model file the program reads.
	ModelPath string
	// ScratchDir is the only directory the process may write to.
	ScratchDir string
}

// SandboxRun is a started sandboxed process.
type SandboxRun struct {
	// Endpoint is the address the process listens on, chosen by Kleia (a
	// unix socket path), never by the process.
	Endpoint string
	// Token is the credential the caller must present; empty when the
	// endpoint alone is the access control.
	Token string
	// Stop ends the process and releases what Start created.
	Stop func(ctx context.Context) error
}

// Sandbox starts a process that cannot open a connection of its own. A
// refusal is an error code: sandbox.unavailable (param os),
// sandbox.executable_missing, sandbox.model_missing or
// sandbox.model_protected. Tool calls are not run inside it (ADR 0005).
type Sandbox interface {
	// Start launches the process described by spec and returns once it can
	// be reached at the run's Endpoint.
	Start(ctx context.Context, spec SandboxSpec) (SandboxRun, error)
}
