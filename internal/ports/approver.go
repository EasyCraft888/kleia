package ports

import (
	"context"
	"encoding/json"
)

// Approver is the validation port, called before any action that
// needs confirmation. With no answer (error, cancelled context), the request is a refusal:
// never an automatic approval on timeout.
type Approver interface {
	Approve(ctx context.Context, req ApprovalRequest) (Decision, error)
}

// ApprovalID identifies a validation request.
type ApprovalID string

// ViewType names the view dedicated to a request (email draft,
// file deletion...). Empty: generic view.
type ViewType string

// ApprovalReason is the cause of a validation request.
type ApprovalReason string

// Possible causes of a validation request.
const (
	// ReasonPolicy: the user's configuration asks for a confirmation.
	ReasonPolicy ApprovalReason = "policy"
	// ReasonContaminated: the session contains untrusted content.
	ReasonContaminated ApprovalReason = "contaminated"
	// ReasonConstraint: the call is outside the constraints of the tool's
	// rule (ADR 0079).
	ReasonConstraint ApprovalReason = "constraint"
)

// ApprovalRequest is a validation request presented to the user.
type ApprovalRequest struct {
	ID     ApprovalID
	Tool   string
	Args   json.RawMessage
	View   ViewType
	Chain  []Caller
	Reason ApprovalReason
	Scopes []Scope // offered scopes; "once" only for a once-only tool, or if contaminated under the strict rule
	// Contaminated: the conversation holds untrusted content, whatever the
	// Reason; approving for the session then deserves a warning (ADR 0048).
	Contaminated bool
	Conversation ConversationID
	// CallID is the model's tool call the request belongs to: the call
	// itself, or the delegate call of the sub-agent that asks (E37-3), so
	// the interface attaches it to that call's block.
	CallID string
	// Schema is the tool's InputSchema: without a dedicated view, the user
	// edits the arguments in a form generated from it (ADR 0009).
	Schema json.RawMessage
	// Details are what the tool resolved for the user to see, beyond the
	// arguments (the sender address of an email). Shown, never journaled.
	Details map[string]string
}

// Verdict is the user's answer.
type Verdict string

// Possible verdicts.
const (
	VerdictApproved Verdict = "approved"
	VerdictRejected Verdict = "rejected"
)

// Scope is the scope of an approval. There is no "always" scope:
// a permanent change is made in the settings.
type Scope string

// Possible scopes of an approval.
const (
	ScopeOnce    Scope = "once"
	ScopeSession Scope = "session"
)

// Decision is the user's decision.
type Decision struct {
	Verdict    Verdict
	EditedArgs json.RawMessage // edited arguments, revalidated against the schema
	Note       string          // explanation returned to the model on refusal
	Scope      Scope
}

// CallerKind is the nature of a link in the call chain.
type CallerKind string

// Possible kinds of caller.
const (
	CallerAgent  CallerKind = "agent"
	CallerPlugin CallerKind = "plugin"
	CallerModule CallerKind = "module"
	// CallerUser: the user asked for the call directly (a skill invoked
	// from the composer, E18-8).
	CallerUser CallerKind = "user"
	// CallerSubagent: a sub-agent the agent delegated a task to (E37-1);
	// its ID is the sub-agent's name.
	CallerSubagent CallerKind = "subagent"
)

// Caller is a link in the call chain (agent -> docker plugin -> ...).
type Caller struct {
	Kind CallerKind
	ID   string
}
