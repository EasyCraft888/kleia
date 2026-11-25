package ports

import (
	"context"
	"encoding/json"
	"time"
)

// Journal is the port of the action journal.
type Journal interface {
	Record(ctx context.Context, e JournalEntry) error
}

// DecisionKind is the validation decision on a tool call.
type DecisionKind string

// Possible decisions.
const (
	DecisionAuto      DecisionKind = "auto"
	DecisionApproved  DecisionKind = "approved"
	DecisionRejected  DecisionKind = "rejected"
	DecisionForbidden DecisionKind = "forbidden"
	// DecisionNone: the call was stopped before the permission was resolved
	// (invalid arguments).
	DecisionNone DecisionKind = "none"
)

// Outcome is the result of a tool call, distinct from the decision: an
// approved call can fail.
type Outcome string

// Possible outcomes.
const (
	OutcomeSuccess   Outcome = "success"
	OutcomeError     Outcome = "error"
	OutcomeCancelled Outcome = "cancelled"
	OutcomeTimeout   Outcome = "timeout"
	OutcomeNotRun    Outcome = "not_run"
)

// JournalEntry is a journal entry: metadata only, except Facts, which a
// tool declares, and Detail, which is filled in debug mode.
type JournalEntry struct {
	At           time.Time
	Conversation ConversationID
	Chain        []Caller
	Tool         string
	// ArgsDigest is "sha256:" and the hex SHA-256 of the executed arguments,
	// in canonical JSON: never their content (ADR 0025).
	ArgsDigest string
	Decision   DecisionKind
	Outcome    Outcome
	Duration   time.Duration
	// Warnings are the codes a successful call reported, e.g.
	// "email.sent_copy_failed" (ADR 0025).
	Warnings []string
	// Facts are what a successful call's tool asks to keep of it
	// (command.Output.Journal): the bash tool's script, its exit code and
	// the size of its output (ADR 0054). Never its output.
	Facts  map[string]string
	Detail json.RawMessage
}
