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
	// Scopes are the offered scopes: "once" only for a once-only tool, or if
	// contaminated under the strict rule. In a contaminated conversation,
	// conversation and defaults are where "yes, always, even in contaminated
	// conversations" may save its grant (ADR 0079).
	Scopes []Scope
	// Contaminated: the conversation holds untrusted content, whatever the
	// Reason: the dialog shows the warning banner and offers "yes, this
	// time" and "yes, always, even in contaminated conversations" (ADR 0079).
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
	// Permission is the permission the model asks for, with the view
	// ViewPermission (permissions.request, ADR 0079); nil otherwise.
	Permission *PermissionAsk
}

// ViewPermission is the view of a permission request (ADR 0079).
const ViewPermission ViewType = "permission"

// PermissionAsk is a permission the model asks the user for
// (permissions.request, ADR 0079).
type PermissionAsk struct {
	Tool        string
	Level       PermissionLevel
	Constraints *Constraints // nil: none
	// Reason is the model's words: shown as such, never as Kleia's.
	Reason string
	// AboveCeiling: the level is looser than the user's rules (and, in a
	// project conversation, its project's) give the tool, so the request
	// cannot be granted for the conversation (the scope conversation is
	// not offered): once, or "this project" when within the user's rules
	// (ADR 0082).
	AboveCeiling bool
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
	// ScopeConversation saves the grant in the conversation's settings
	// (ADR 0079).
	ScopeConversation Scope = "conversation"
	// ScopeProject saves it in the conversation's project (ADR 0082):
	// offered in a conversation of a project only.
	ScopeProject Scope = "project"
	// ScopeDefaults saves it in the user's settings: a dedicated grant of
	// contaminated conversations only (ADR 0079).
	ScopeDefaults Scope = "defaults"
)

// Decision is the user's decision.
type Decision struct {
	Verdict    Verdict
	EditedArgs json.RawMessage // edited arguments, revalidated against the schema
	Note       string          // explanation returned to the model on refusal
	Scope      Scope
	// EvenContaminated: the user answered "yes, always, even in
	// contaminated conversations" (ADR 0079); Scope is then where the
	// dedicated grant is saved, conversation or defaults.
	EvenContaminated bool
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
