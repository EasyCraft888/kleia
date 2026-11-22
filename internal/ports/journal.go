package ports

import (
	"context"
	"encoding/json"
	"time"
)

// Journal est le port du journal des actions.
type Journal interface {
	Record(ctx context.Context, e JournalEntry) error
}

// DecisionKind est la décision de validation d'un appel d'outil.
type DecisionKind string

// Décisions possibles.
const (
	DecisionAuto      DecisionKind = "auto"
	DecisionApproved  DecisionKind = "approved"
	DecisionRejected  DecisionKind = "rejected"
	DecisionForbidden DecisionKind = "forbidden"
	// DecisionNone : l'appel a été arrêté avant la résolution de la permission
	// (arguments invalides).
	DecisionNone DecisionKind = "none"
)

// Outcome est l'issue d'un appel d'outil, distincte de la décision : un appel
// approuvé peut échouer.
type Outcome string

// Issues possibles.
const (
	OutcomeSuccess   Outcome = "success"
	OutcomeError     Outcome = "error"
	OutcomeCancelled Outcome = "cancelled"
	OutcomeTimeout   Outcome = "timeout"
	OutcomeNotRun    Outcome = "not_run"
)

// JournalEntry est une entrée du journal : métadonnées seulement, sauf Detail
// renseigné en mode débogage.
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
	Detail   json.RawMessage
}
