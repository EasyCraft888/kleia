package command

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// Handler is the business logic of a tool, written by a module or relayed to
// an MCP server. It declares no approval level: only the user sets it.
type Handler interface {
	Spec() Spec
	Effects() Effects
	Run(ctx context.Context, args json.RawMessage) (Output, error)
}

// Describer is a handler whose description follows the settings while it
// is registered (core.delegate lists the agents that can start, E39-2):
// Command.Spec reads it at each call, hence at each tool listing. The name,
// the schema and the effects stay those Wrap read.
type Describer interface {
	Describe() string
}

// Spec describes a tool.
type Spec struct {
	Name        string          // prefixed by the module or the MCP server: files.delete
	Description string          // description presented to the model
	InputSchema json.RawMessage // JSON schema of the arguments
	View        ports.ViewType  // dedicated view in the approval window
	// Timeout overrides the core's maximum duration of a call (zero: the
	// core's). A tool that waits for the user (ask_user) needs more.
	Timeout time.Duration
	// OnceOnly restricts the approvals of the tool to "once": the approval
	// request never offers "for this session", and no session grant ever
	// covers the tool. For actions that must be seen one by one (email.send).
	OnceOnly bool
	// StopGrace is how long a cancelled or timed-out call waits for its
	// handler to return before answering (audit K-24). Zero: it answers at
	// once and the handler may still run. A tool whose work must be over
	// when the call ends (code.run destroys its interpreter, ADR 0087) sets
	// it.
	StopGrace time.Duration
	// Fixed lists top-level arguments the user may not edit in the approval
	// window: approved arguments that change one of them, compared with the
	// prepared ones (absent = absent), are refused with StatusInvalidArgs and
	// nothing runs (ADR 0023). email.send fixes its account.
	Fixed []string
	// Activity tells how a call to the tool reads in the thread (F1-8): nil
	// for a tool Kleia does not know (an MCP server, a plugin), which reads
	// by its name. Never presented to the model.
	Activity *Activity
}

// Activity is how a call to a built-in tool reads in the thread: a verb (the
// interface's, from the tool's name) and, if any, its object.
type Activity struct {
	// Object names the top-level argument whose value is the object of the
	// call (the subject of an email), "" for none. It must be a string or
	// an array of strings in the schema: Wrap refuses anything else.
	Object string
}

// ToolSpec returns the tool's description as presented to the model.
func (s Spec) ToolSpec() ports.ToolSpec {
	return ports.ToolSpec{Name: s.Name, Description: s.Description, InputSchema: s.InputSchema}
}

// Impact tells whether a tool changes something outside the conversation.
// The zero value is invalid: a tool must explicitly declare its impact.
// A request that leaves the machine (a web search) is a SideEffect.
type Impact int

// Impacts possibles.
const (
	_ Impact = iota
	ReadOnly
	SideEffect
)

// Trust tells whether a tool's output is trustworthy. The zero value is
// invalid: a tool must explicitly declare the trustworthiness of its output.
type Trust int

// Possible trust levels.
const (
	_ Trust = iota
	Trusted
	Untrusted
)

// Effects is the declaration of a tool's effects, frozen when the Command is
// built.
type Effects struct {
	Impact Impact
	Output Trust
	// Source is the family of the untrusted content the tool can bring
	// (ADR 0048), set with an Untrusted output or by a Trusted tool that
	// raises Output.External. The user can choose that a source no longer
	// contaminates the conversation; without a source, an untrusted result
	// always does.
	Source ports.TaintSource
}

// foreign tells a tool that is not one of Kleia's own: an MCP server's,
// whose output is of the source "mcp". The built-in default rules never
// apply to it (ADR 0099).
func (e Effects) foreign() bool { return e.Source == ports.SourceMCP }

func (e Effects) valid() bool {
	return (e.Impact == ReadOnly || e.Impact == SideEffect) && (e.Output == Trusted || e.Output == Untrusted)
}

// Output is a handler's output. The Command marks the result as untrusted,
// based on the declared effects.
type Output struct {
	Text string          // content returned to the model
	Data json.RawMessage // structured data for the view, optional
	// Warnings are codes ("<module>.<code>", e.g. "email.sent_copy_failed")
	// journaled with a successful call; never shown to the model, which the
	// handler's own Text tells (ADR 0025).
	Warnings []string
	// Journal are facts the journal keeps of a successful call, besides its
	// metadata: email.send keeps the files it attached, by name and size.
	// Never sent to the model.
	Journal map[string]string

	// External lets a handler raise the untrusted mark for this one result,
	// when only the content tells (a downloaded file read by a tool
	// declared Trusted). It can only raise the mark, never lower it: an
	// Untrusted declaration always marks the result (ADR 0012).
	External bool
	// Sources are further families of untrusted content this one result
	// brings, besides the declared Source (a knowledge search that returns
	// contacts, ADR 0081): non-empty, they mark the result untrusted even
	// from a Trusted tool, and it contaminates unless every one of them is
	// spared (ignored, or the tool trusted by an exception). They can only
	// raise the mark, never lower it.
	Sources []ports.TaintSource

	// Usage are the model calls the handler made, priced (ADR 0060). Unlike
	// the rest of the output, they are kept when the handler fails: the
	// calls were made, and paid, whatever the outcome. A sub-agent's come
	// later, in its ports.LateResult (ADR 0061).
	Usage []ports.MessageUsage
}

// ErrInvalidArgs lets a handler refuse arguments the schema cannot describe
// (wrap it): the call ends with StatusInvalidArgs.
var ErrInvalidArgs = errors.New("arguments invalides")

// Preparer is implemented by a handler that completes its arguments before
// they are shown for approval (ADR 0021): Prepare is called after the policy,
// never for a forbidden tool, on both the confirm and the auto path. It is
// read-only and fast: settings and secrets, plus at most one bounded lookup
// through a module's read port (ADR 0026: a reply's original); no side
// effect. An error wrapping ErrInvalidArgs ends the call with
// StatusInvalidArgs, any other with StatusFailed, before any approval.
type Preparer interface {
	Prepare(ctx context.Context, args json.RawMessage) (Prepared, error)
}

// Prepared is what Prepare returns. Non-empty Args replace the model's
// arguments: they are revalidated against the schema, then approved, run and
// journaled. Empty Args keep the model's arguments. Details are shown in the
// approval window next to the arguments (the resolved sender of an email):
// they are neither run nor journaled.
type Prepared struct {
	Args    json.RawMessage
	Details map[string]string
}

// Targeter is implemented by a handler whose calls the constraints of a
// permission rule can bound (ADR 0079): Targets tells the folders, the
// accounts and the recipients the call touches, from the prepared
// arguments, resolved the way Run resolves them (absolute paths, the
// default account). The core calls it after the preparation (ADR 0021),
// before the level is final, and again on arguments the user edited; the
// handler never decides the level. It is read-only and fast, like Prepare.
// An error refuses the call as invalid arguments. A kind left nil is one the
// tool does not declare: no constraint of that kind applies to it.
type Targeter interface {
	Targets(ctx context.Context, args json.RawMessage) (ports.Targets, error)
	// TargetKinds are the kinds Targets may declare: a constraint of
	// another kind can never bound the tool (permissions.request refuses
	// it).
	TargetKinds() []TargetKind
}

// Escalator is implemented by a handler whose call, depending on its
// arguments and the conversation, must be confirmed one by one (ADR 0088):
// a scripted page from a contaminated conversation. The core calls it after
// the preparation and the targets, with the invocation in its context, and
// again on arguments the user edited. It is read-only and fast, like
// Prepare. An escalated call is confirmed whatever the rules, short of
// forbidden: no grant answers it, "once" is the only scope offered, and the
// answer is never saved as a grant. An error refuses the call as invalid
// arguments.
//
// The core asks it once more just before Run, on the arguments that will
// run: an answer whose reasons (as a set) or State differ from the decided
// one means what the decision rested on changed while it waited, and the
// call fails with errcode.CommandChangedWhileWaiting without running
// (ADR 0005, ADR 0088). A change in the few milliseconds between that check
// and Run's write is accepted: no lock is taken.
type Escalator interface {
	Escalate(ctx context.Context, args json.RawMessage) (Escalation, error)
}

// Escalation is what Escalate returns. Empty Reasons: the call follows the
// ordinary policy; State is compared all the same.
type Escalation struct {
	// Reasons are codes ("<module>.<code>") the interface translates into
	// Kleia's own statements; the journal keeps them. A reason that is not
	// a code is replaced by InvalidEscalation.
	Reasons []string
	// Details are shown in the approval window with the reasons (the
	// script found), merged into the prepared ones: never journaled.
	Details map[string]string
	// State is what the decision rests on, filled by the handler even
	// without Reasons (artifact.update: the fingerprint of the file as
	// read). Compared by the re-check before Run and journaled, never shown
	// in the approval request.
	State string
}

// TargetKind is a kind of constraint a tool's calls can be bounded by
// (ADR 0079), named as in the constraints of permissions.request.
type TargetKind string

// The kinds of constraints.
const (
	TargetFolders    TargetKind = "folders"
	TargetAccounts   TargetKind = "accounts"
	TargetRecipients TargetKind = "recipients"
	TargetDomains    TargetKind = "domains"
)

type invocationKey struct{}

// InvocationFrom returns the invocation of the running call: conversation,
// call chain, taint. A handler reads it from its context.
func InvocationFrom(ctx context.Context) (Invocation, bool) {
	inv, ok := ctx.Value(invocationKey{}).(Invocation)
	return inv, ok
}
