package command

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// Handler is the business logic of a tool, written by a module or relayed to
// a plugin. It declares no approval level: only the user sets it.
type Handler interface {
	Spec() Spec
	Effects() Effects
	Run(ctx context.Context, args json.RawMessage) (Output, error)
}

// Spec describes a tool.
type Spec struct {
	Name        string          // prefixed by the module or the plugin: files.delete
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
	// Fixed lists top-level arguments the user may not edit in the approval
	// window: approved arguments that change one of them, compared with the
	// prepared ones (absent = absent), are refused with StatusInvalidArgs and
	// nothing runs (ADR 0023). email.send fixes its account.
	Fixed []string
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
	// metadata (ADR 0054): the bash tool keeps the script it ran, its exit
	// code and its output size. Never sent to the model.
	Journal map[string]string

	// External lets a handler raise the untrusted mark for this one result,
	// when only the content tells (a downloaded file read by a tool
	// declared Trusted). It can only raise the mark, never lower it: an
	// Untrusted declaration always marks the result (ADR 0012).
	External bool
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

type invocationKey struct{}

// InvocationFrom returns the invocation of the running call: conversation,
// call chain, taint. A handler reads it from its context.
func InvocationFrom(ctx context.Context) (Invocation, bool) {
	inv, ok := ctx.Value(invocationKey{}).(Invocation)
	return inv, ok
}

type progressKey struct{}

// WithProgress gives the calls run with ctx a reporter of their progress
// (E13-6): the agent shows it in the tool's block. It is not part of the
// security sequence: a handler that reports nothing changes nothing.
func WithProgress(ctx context.Context, report func(percent int)) context.Context {
	return context.WithValue(ctx, progressKey{}, report)
}

// ReportProgress tells how far the running call is, from 0 to 100; it does
// nothing when no one listens.
func ReportProgress(ctx context.Context, percent int) {
	if report, ok := ctx.Value(progressKey{}).(func(int)); ok && report != nil {
		report(min(max(percent, 0), 100))
	}
}
