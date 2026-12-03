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
	// DecisionGranted: the call ran without asking because of a grant the
	// user gave earlier: an approval "for this session", a permission
	// request answered "once", or a dedicated grant of contaminated
	// conversations (ADR 0079). The entry's Grant tells which.
	DecisionGranted DecisionKind = "granted"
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
	// (command.Output.Journal): the files an email carried, by name and
	// size. Never the content the tool read or wrote.
	Facts map[string]string
	// Grant is the grant the call ran on (Decision granted), or the one the
	// user saved from its dialog: an approval for the session, a dedicated
	// grant of contaminated conversations, a permission request granted
	// (ADR 0079). Nil: none.
	Grant *GrantRecord
	// Escalations are the codes of the reasons the call was confirmed one
	// by one (command.Escalator, ADR 0088); never the details shown with
	// them. Empty: not escalated.
	Escalations []string
	// EscalationState is the State of the escalation the call was decided
	// on (command.Escalation): what the decision rested on, e.g. the
	// fingerprint of a file. Never shown. Empty: none.
	EscalationState string
	// Error is the code of a failed call's coded error, e.g.
	// "command.changed_while_waiting". Empty: no coded error.
	Error  string
	Detail json.RawMessage
}

// GrantRecord is what the journal keeps of a grant: metadata only, never the
// reason the model gave (ADR 0025, ADR 0079).
type GrantRecord struct {
	Tool string
	// Level is the level the grant gives the tool's calls.
	Level PermissionLevel
	// Scope is where the grant holds: once, session, conversation or
	// defaults.
	Scope Scope
	// EvenContaminated: a dedicated grant, which holds in contaminated
	// conversations too.
	EvenContaminated bool
	// Constraints bound the calls the grant covers; nil: every call.
	Constraints *Constraints
}
