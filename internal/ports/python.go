package ports

import (
	"context"
	"errors"
)

// ErrPythonMemoryLimit is returned when a script needs more memory than the
// runtime's ceiling (PythonMemoryLimitMiB) and fails for it.
var ErrPythonMemoryLimit = errors.New("python memory limit exceeded")

// PythonMemoryLimitMiB is the memory a script gets (ADR 0077).
const PythonMemoryLimitMiB = 256

// PythonRuntime runs a Python script in CPython compiled to WASI, inside
// Kleia (E13-14, ADR 0077). The script has the standard library only, no
// socket, no folder of the computer and, when asked, a private /tmp
// discarded at the end of the run.
type PythonRuntime interface {
	// Run runs run.Script and returns what it wrote. A script that exits
	// with a non-zero status is a result, not an error. It returns
	// ErrPythonMemoryLimit when the script failed at the memory ceiling, and
	// ctx's error when ctx ends first: the script is stopped.
	Run(ctx context.Context, run PythonRun) (PythonResult, error)
}

// PythonRun is one run of a script.
type PythonRun struct {
	// Script is the Python source, run as python -I -c Script.
	Script string
	// Folder is the folder of the computer the script works in. It is not
	// supported yet (E13-14b): the runtime refuses a run that names one.
	Folder string
	// Scratch gives the script a private /tmp, discarded at the end.
	Scratch bool
	// MaxOutput caps what is kept of the standard output and of the
	// standard error, each. Zero: DefaultMaxOutput.
	MaxOutput int
}

// PythonResult is what a script did.
type PythonResult struct {
	ExitCode int
	Stdout   []byte
	Stderr   []byte
	// Truncated: the script wrote more than MaxOutput on one of its
	// outputs; the kept bytes are the first ones.
	Truncated bool
	// ScratchWritten: the script left files in its /tmp, which were
	// discarded.
	ScratchWritten bool
}
