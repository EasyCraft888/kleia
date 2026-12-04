package command

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// ErrInvalidCommand is returned by a Command that was not built by Core.Wrap
// (zero value).
var ErrInvalidCommand = errors.New("command: command not built by the core")

// Command wraps a Handler. Its fields are unexported: it can only be obtained
// through Core.Wrap.
type Command struct {
	core    *Core
	handler Handler
	prepare Preparer // nil: the handler does not prepare its arguments
	// targets tells what a call touches (nil: the handler declares
	// nothing, no constraint applies to it).
	targets Targeter
	// escalate tells whether a call must be confirmed one by one (nil: the
	// handler never escalates, ADR 0088).
	escalate Escalator
	// describe gives the description now (nil: the one Wrap read).
	describe Describer
	spec     Spec
	effects  Effects
	schema   *jsonschema.Schema
}

// Valid reports whether the Command was built by the core.
func (c *Command) Valid() bool {
	return c != nil && c.core != nil && c.handler != nil && c.schema != nil
}

// Name returns the tool's name.
func (c *Command) Name() string {
	if !c.Valid() {
		return ""
	}
	return c.spec.Name
}

// TargetKinds are the kinds of constraints the tool's calls can be bounded
// by (Targeter.TargetKinds, ADR 0079); none for a tool that declares no
// targets.
func (c *Command) TargetKinds() []TargetKind {
	if !c.Valid() || c.targets == nil {
		return nil
	}
	return slices.Clone(c.targets.TargetKinds())
}

// Spec returns the tool's specification; the description of a Describer
// is read now.
func (c *Command) Spec() Spec {
	if !c.Valid() {
		return Spec{}
	}
	spec := c.spec
	if c.describe != nil {
		spec.Description = c.describe.Describe()
	}
	return spec
}

// Effects returns the tool's declared effects.
func (c *Command) Effects() Effects {
	if !c.Valid() {
		return Effects{}
	}
	return c.effects
}

// Forbidden reports whether the tool is forbidden in the conversation conv
// ("" for none): by the user's rules, or by the conversation's own
// (ADR 0069). Its rules unreadable, the user's apply: the call itself is
// still refused by Execute. An invalid Command is considered forbidden.
func (c *Command) Forbidden(ctx context.Context, conv ports.ConversationID) bool {
	if !c.Valid() {
		return true
	}
	return c.core.listing(ctx, conv).Forbidden(c.spec.Name)
}

// Allowed returns the commands of cmds not forbidden in the conversation
// conv, in order, the conversation's rules read once per core: what a
// registry offers the model. An invalid Command is left out.
func Allowed(ctx context.Context, conv ports.ConversationID, cmds []*Command) []*Command {
	policies := map[*Core]*policy.Policy{}
	out := make([]*Command, 0, len(cmds))
	for _, cmd := range cmds {
		if !cmd.Valid() {
			continue
		}
		p, ok := policies[cmd.core]
		if !ok {
			p = cmd.core.listing(ctx, conv)
			policies[cmd.core] = p
		}
		if !p.Forbidden(cmd.spec.Name) {
			out = append(out, cmd)
		}
	}
	return out
}

// validate checks arguments against the tool's schema. It also revalidates the
// arguments edited by the user.
func (c *Command) validate(args json.RawMessage) error {
	return validateArgs(c.schema, args)
}

// Invocation is the context of a tool call.
type Invocation struct {
	Conversation ports.ConversationID
	Chain        []ports.Caller // from the agent down to the direct caller
	Contaminated bool
	// CallID is the model's tool call at the root of the chain: the call
	// itself, or the delegate call of a sub-agent for each of its calls
	// (E37-3); empty for a call the model did not make.
	CallID string
	// UserApproved: the user approved this very call before it was made,
	// in a native dialog or a gesture of the same weight in Kleia's own
	// window, never the model. Only an adapter acting on the
	// user's gesture sets it: the viewer of a page, for a request the user
	// allowed (artifact.fetch, ADR 0088), and ChatService.Export, for the
	// path chosen in the native save dialog (ADR 0092); the session, the
	// agent, the sub-agents and the registry never do. A call the rules
	// would confirm, from whatever rule, inside or outside its constraints,
	// then runs without the Approver, journaled as approved, with no grant
	// used or saved (policy.Call.UserApproved); a forbidden call is still
	// refused, and an escalated or contaminated one still asks. Every other
	// step is unchanged.
	UserApproved bool
}

// Status is the outcome of a call, as presented to the model.
type Status string

// Possible outcomes.
const (
	StatusSuccess     Status = "success"
	StatusInvalidArgs Status = "invalid_args"
	StatusForbidden   Status = "forbidden"
	StatusRejected    Status = "rejected"
	StatusFailed      Status = "failed"
	StatusTimeout     Status = "timeout"
	StatusCancelled   Status = "cancelled"
	StatusUnknownTool Status = "unknown_tool"
)

// Result is the result of a call. Untrusted and Edited are set by the
// Command; the handler can only raise Untrusted through Output.External,
// never lower it (ADR 0012).
type Result struct {
	Status    Status
	Decision  ports.DecisionKind
	Output    Output
	Untrusted bool
	// Contaminates: the untrusted result marks the conversation as
	// contaminated. False for a source the user no longer counts, or a tool
	// in the exceptions (ADR 0048); the result stays Untrusted all the same,
	// and is still presented to the model as external content.
	Contaminates bool
	// Edited holds the arguments the tool ran with when the user edited them
	// before approving (ADR 0023), minus the fixed ones the model's call did
	// not hold (ADR 0026); nil otherwise.
	Edited json.RawMessage
	Note   string // reason for a refusal or a failure, returned to the model
	// Error is the coded error a failed handler returned (wrapped in its
	// error, errcode.As), for the interface: "files.not_found" with the
	// path. Nil for any other outcome; the model reads Note.
	Error *errcode.Error
}

// editedNotice opens the note telling the model the user edited the
// arguments of the call (ADR 0023).
const editedNotice = "\n\nNote: the user edited the arguments before approving; the tool ran with: "

// Text returns the content to pass to the model.
func (r Result) Text() string {
	text := r.Output.Text
	if r.Status != StatusSuccess {
		text = string(r.Status)
		if r.Note != "" {
			text += ": " + r.Note
		}
	}
	if len(r.Edited) > 0 {
		text += editedNotice + string(r.Edited)
	}
	return text
}
