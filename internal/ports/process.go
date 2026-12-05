package ports

import (
	"context"
	"errors"
)

// ProcessRunner runs an external program. It never goes through a shell:
// the program receives Args as they are, so `;`, `|`, `$(…)`, backticks,
// redirections and newlines are plain characters of an argument. It runs
// the programs of the CLI tools (ADR 0099) and those Kleia itself needs
// (ffmpeg for the transcription); which program, which arguments and which
// folder are the caller's, before Run.
type ProcessRunner interface {
	// Run starts req.Path with req.Args, waits for it and returns what it
	// wrote. A program that exits with a non-zero status is a result, not
	// an error. Cancelling ctx kills the program and every process it
	// started, and returns ctx's error.
	Run(ctx context.Context, req ProcessRequest) (ProcessResult, error)
}

// ProcessRequest is one run of a program.
type ProcessRequest struct {
	// Path is the absolute path of the program, as BinaryLocator found it.
	Path string
	// Args are the arguments, without the program's name.
	Args []string
	// Dir is the working directory, already checked by the caller.
	Dir string
	// Env is the whole environment of the program: nothing of Kleia's own
	// environment is passed on that is not here. Empty: no variable at all.
	Env []string
	// Stdin is given to the program on its standard input; nil gives it an
	// empty one.
	Stdin []byte
	// MaxOutput caps what is kept of the standard output and of the
	// standard error, each; the rest is read and dropped, and the result
	// says it was cut. Zero: DefaultMaxOutput.
	MaxOutput int
}

// DefaultMaxOutput is the output kept of a run when the request sets none.
const DefaultMaxOutput = 64 << 10

// ProcessResult is what a program did.
type ProcessResult struct {
	ExitCode int
	Stdout   []byte
	Stderr   []byte
	// Truncated: the program wrote more than MaxOutput on one of its
	// outputs; the kept bytes are the first ones.
	Truncated bool
}

// BinaryLocator finds an installed program by its name ("gh", "ffmpeg").
type BinaryLocator interface {
	// Locate returns the absolute path of the program, or ErrBinaryMissing.
	// A program found is remembered: it is resolved once.
	Locate(name string) (string, error)
}

var (
	// ErrBinaryMissing means the program is not installed (or not where
	// Kleia looks for it).
	ErrBinaryMissing = errors.New("process: program not installed")
	// ErrProcessStart means the program is installed but could not start.
	ErrProcessStart = errors.New("process: program could not start")
)

// Sandbox confines a program (ADR 0054, restated by ADR 0099): it rewrites
// a request so the program runs under the system's sandbox, which denies
// by default.
type Sandbox interface {
	// Name is the sandbox's name ("sandbox-exec", "bubblewrap"); "" when
	// the system has none.
	Name() string
	// Available tells whether the sandbox can run here (its program is
	// installed).
	Available() bool
	// Wrap returns the request that runs request under the sandbox with
	// this policy, or ErrSandboxUnavailable.
	Wrap(request ProcessRequest, policy SandboxPolicy) (ProcessRequest, error)
}

// SandboxPolicy is what a confined program may do.
type SandboxPolicy struct {
	// Writable are the folders it may write in (the allowed folders).
	Writable []string
	// Hidden are the folders or files it may neither read nor write
	// (Kleia's protected zones).
	Hidden []string
	// Temp is its private temporary folder, writable; the only place a
	// unix socket may be reached when the network is off.
	Temp string
	// Network lets it reach the network, DNS included.
	Network bool
	// Home is the user's home folder, where the sandbox finds the
	// persistence files it keeps unwritable and the credential stores it
	// hides; empty: the home folder of the user running Kleia.
	Home string
}

var (
	// ErrSandboxUnavailable means the system has no sandbox Kleia can use.
	ErrSandboxUnavailable = errors.New("process: no sandbox available")
	// ErrSandboxNoNetwork means the policy allows the network but the
	// sandbox cannot give it (on Linux: neither pasta nor slirp4netns is
	// installed).
	ErrSandboxNoNetwork = errors.New("process: the sandbox cannot give the network")
)
