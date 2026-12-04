// Package scratchpad is the scratchpad module (ADR 0052): the tools
// scratchpad.read and scratchpad.write, on one Markdown document per
// conversation where the model keeps its working state (a plan, a progress
// count, decisions taken) without writing it in the thread.
//
// The document lives with the conversation: it is neither a note nor a
// file, no search reads it, and it goes when the conversation goes. Both
// tools only touch the running conversation, so they run on their own,
// even in a tainted conversation.
package scratchpad

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// Tool names.
const (
	ReadName  = "scratchpad.read"
	WriteName = "scratchpad.write"
)

// MaxBytes is the largest scratchpad: a write that would exceed it is
// refused, the scratchpad is unchanged.
const MaxBytes = 16 * 1024

// Defaults are the module's permission levels: both tools run on their own.
func Defaults() []ports.PermissionRule {
	return []ports.PermissionRule{
		{Pattern: ReadName, Level: ports.LevelAuto},
		{Pattern: WriteName, Level: ports.LevelAuto},
	}
}

// Deps are the module's dependencies.
type Deps struct {
	Store ports.ScratchpadStore
	Now   func() time.Time // optional
}

// Handlers returns the module's tools.
func Handlers(d Deps) []command.Handler {
	if d.Now == nil {
		d.Now = time.Now
	}
	return []command.Handler{&Read{d}, &Write{d}}
}

// Result is Output.Data of both tools: the scratchpad after the call.
type Result struct {
	Content string    `json:"content"`
	Updated time.Time `json:"updated"`
	Size    int       `json:"size"` // bytes
}

const readSchema = `{"type": "object", "properties": {}, "additionalProperties": false}`

const writeSchema = `{
  "type": "object",
  "required": ["content"],
  "properties": {
    "content": {"type": "string", "description": "Markdown text."},
    "mode": {"type": "string", "enum": ["replace", "append"], "default": "replace", "description": "replace (default) replaces the whole scratchpad; append adds the text on a new line at the end."}
  },
  "additionalProperties": false
}`

// The scratchpad only touches the running conversation: nothing outside it
// changes (ADR 0005), and what it returns was written by the model.
var effects = command.Effects{Impact: command.ReadOnly, Output: command.Trusted}

// Read is the scratchpad.read tool.
type Read struct{ d Deps }

// Spec implements command.Handler.
func (r *Read) Spec() command.Spec {
	return command.Spec{
		Name: ReadName,
		Description: "Read this conversation's scratchpad: your private working document (plan, progress, " +
			"decisions). Read it before resuming a long task.",
		InputSchema: json.RawMessage(readSchema),
		Activity:    &command.Activity{},
	}
}

// Effects implements command.Handler.
func (r *Read) Effects() command.Effects { return effects }

// Run implements command.Handler.
func (r *Read) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct{}
	inv, err := decode(ctx, ReadName, args, &in)
	if err != nil {
		return command.Output{}, err
	}
	p, err := store(ctx, r.d).Scratchpad(ctx, inv.Conversation)
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", ReadName, err)
	}
	text := "The scratchpad is empty."
	if p.Content != "" {
		text = fmt.Sprintf("Scratchpad (updated %s):\n\n%s", p.UpdatedAt.Format(time.RFC3339), p.Content)
	}
	out, err := output(p, text)
	// Written in a tainted conversation, the scratchpad may carry injected
	// text: it does not come back trusted (as a summary does).
	out.External = inv.Contaminated
	return out, err
}

// Write is the scratchpad.write tool.
type Write struct{ d Deps }

// Spec implements command.Handler.
func (w *Write) Spec() command.Spec {
	return command.Spec{
		Name: WriteName,
		Description: "Write this conversation's scratchpad, a private Markdown working document kept apart " +
			"from the thread: a plan for a long task, its progress (\"3/10 emails done\"), decisions taken. " +
			fmt.Sprintf("At most %d bytes. The user sees it folded, not as an answer.", MaxBytes),
		InputSchema: json.RawMessage(writeSchema),
		Activity:    &command.Activity{},
	}
}

// Effects implements command.Handler.
func (w *Write) Effects() command.Effects { return effects }

// Run implements command.Handler.
func (w *Write) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		Content string `json:"content"`
		Mode    string `json:"mode"`
	}
	inv, err := decode(ctx, WriteName, args, &in)
	if err != nil {
		return command.Output{}, err
	}
	content := in.Content
	if in.Mode == "append" {
		p, err := store(ctx, w.d).Scratchpad(ctx, inv.Conversation)
		if err != nil {
			return command.Output{}, fmt.Errorf("%s: %w", WriteName, err)
		}
		if p.Content != "" {
			content = p.Content + "\n" + in.Content
		}
	}
	if len(content) > MaxBytes {
		return command.Output{}, fmt.Errorf("%s: %d bytes, more than %d: shorten it or replace it: %w",
			WriteName, len(content), MaxBytes, command.ErrInvalidArgs)
	}
	if !utf8.ValidString(content) {
		return command.Output{}, fmt.Errorf("%s: not UTF-8 text: %w", WriteName, command.ErrInvalidArgs)
	}
	p, err := store(ctx, w.d).SetScratchpad(ctx, inv.Conversation, content, w.d.Now())
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", WriteName, err)
	}
	return output(p, fmt.Sprintf("Scratchpad saved (%d bytes).", len(p.Content)))
}

// store is the scratchpad of the call: a sub-agent's own one when the
// context carries it (E37-1), the conversation's otherwise.
func store(ctx context.Context, d Deps) ports.ScratchpadStore {
	if s, ok := ports.ScratchpadStoreFrom(ctx); ok {
		return s
	}
	return d.Store
}

// errNoConversation: a call outside a conversation has no scratchpad.
var errNoConversation = errors.New("no conversation")

// decode reads the arguments and the running conversation of a call.
func decode(ctx context.Context, name string, args json.RawMessage, in any) (command.Invocation, error) {
	if err := json.Unmarshal(args, in); err != nil {
		return command.Invocation{}, fmt.Errorf("%s: %w", name, command.ErrInvalidArgs)
	}
	if err := ctx.Err(); err != nil {
		return command.Invocation{}, fmt.Errorf("%s: %w", name, err)
	}
	inv, ok := command.InvocationFrom(ctx)
	if !ok || inv.Conversation == "" {
		return command.Invocation{}, fmt.Errorf("%s: %w", name, errNoConversation)
	}
	return inv, nil
}

func output(p ports.Scratchpad, text string) (command.Output, error) {
	raw, err := json.Marshal(Result{Content: p.Content, Updated: p.UpdatedAt, Size: len(p.Content)})
	if err != nil {
		return command.Output{}, fmt.Errorf("scratchpad: %w", err)
	}
	return command.Output{Text: text, Data: raw}, nil
}
