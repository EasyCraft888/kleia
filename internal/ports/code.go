package ports

import (
	"context"
	"errors"
	"time"
)

// CodeEngine runs model-written Python with no disk, no network, no command
// and no access to Kleia (ADR 0087). Run returns once the run ended, or once
// its interpreter was destroyed: a run stopped by ctx never goes on behind
// the caller's back.
type CodeEngine interface {
	Run(ctx context.Context, run CodeRun) (CodeResult, error)
}

// ErrCodeEngineUnavailable means no engine took the run (no window, or the
// engine failed to start on this platform).
var ErrCodeEngineUnavailable = errors.New("the code engine is unavailable")

// CodeRun is one run of Python code, in a fresh interpreter.
type CodeRun struct {
	ID           string
	Conversation ConversationID
	Code         string
	Limits       CodeLimits
	// Inputs are the files the code reads, copied under /in/<Name>.
	Inputs []CodeFile
	// Outputs are the names of the files under /out the engine reads back
	// once the run ends.
	Outputs []string
}

// CodeFile is a file given to a run or produced by one: Name is a file
// name, never a path.
type CodeFile struct {
	Name string
	Data []byte
}

// CodeLimits are the caps of a run (ADR 0087). The engine stops the run at
// the first one reached.
type CodeLimits struct {
	// Time is the run time, interpreter start excluded.
	Time time.Duration
	// HeapBytes caps the interpreter's memory.
	HeapBytes int64
	// TextBytes caps what the run prints, its result and its error together.
	TextBytes int
	// OutputBytes caps the files read back from /out, all together: past
	// it, the engine reads none and ends with CodeOutputTooLarge.
	OutputBytes int64
}

// CodeOutcome is how a run ended.
type CodeOutcome string

// The outcomes of a run.
const (
	// CodeOK: the code ran to its end.
	CodeOK CodeOutcome = "ok"
	// CodeError: the code raised an exception (Error holds its traceback).
	CodeError CodeOutcome = "error"
	// CodeTimeout: the run reached its time cap and was stopped.
	CodeTimeout CodeOutcome = "timeout"
	// CodeMemory: the code ended on a MemoryError at the memory cap.
	CodeMemory CodeOutcome = "memory"
	// CodeOutputLimit: the run printed more than its text cap and was stopped.
	CodeOutputLimit CodeOutcome = "output_limit"
	// CodeOutputTooLarge: the files named as outputs weigh more than the
	// OutputBytes cap; none is returned.
	CodeOutputTooLarge CodeOutcome = "output_too_large"
)

// CodeResult is what a run produced. Output is what it printed, Value the
// representation of its last expression (empty when None), Error the end of
// the traceback.
type CodeResult struct {
	Outcome CodeOutcome
	Output  string
	Value   string
	Error   string
	// Files are the outputs the code wrote under /out, among those the run
	// names; a named output the code did not write is missing from it.
	Files []CodeFile
	// Unnamed are the files the code left in /out without the run naming
	// them: dropped, never returned.
	Unnamed []string
}
