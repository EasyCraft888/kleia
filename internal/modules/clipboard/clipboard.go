// Package clipboard is the clipboard module (E13-18, ADR 0071): the tool
// clipboard.write puts a text on the clipboard of the computer, through the
// ports.Clipboard port. It only writes: Kleia never reads the clipboard, so
// the module brings no outside content into the conversation.
//
// Copying replaces what the user had on the clipboard: the tool has a side
// effect and asks for the user's approval by default, the approval window
// showing the text. The text is checked before that window (not empty, no
// NUL character, at most MaxTextBytes), and again before it is written, for
// a text the user edited there.
package clipboard

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// WriteName is the name of the tool.
const WriteName = "clipboard.write"

// MaxTextBytes is the longest text clipboard.write takes, in bytes (64 KiB).
const MaxTextBytes = 64 * 1024

const writeSchema = `{
  "type": "object",
  "required": ["text"],
  "properties": {
    "text": {"type": "string", "minLength": 1, "description": "The exact text to put on the clipboard, as the user will paste it."}
  },
  "additionalProperties": false
}`

// Defaults are the module's permission levels: copying asks the user.
func Defaults() []ports.PermissionRule {
	return []ports.PermissionRule{{Pattern: WriteName, Level: ports.LevelConfirm}}
}

// Deps are the module's dependencies.
type Deps struct {
	// Clipboard is the computer's clipboard; nil when Kleia has none on this
	// system: the tool stays registered and fails with clipboard.unavailable.
	Clipboard ports.Clipboard
}

// Handlers returns the module's tools.
func Handlers(d Deps) []command.Handler {
	return []command.Handler{&Write{d}}
}

// Write is the clipboard.write tool.
type Write struct{ d Deps }

// Spec implements command.Handler.
func (w *Write) Spec() command.Spec {
	return command.Spec{
		Name: WriteName,
		Description: "Copy a text to the user's clipboard, replacing what it holds, so the user can paste it " +
			fmt.Sprintf("elsewhere. The user approves the copy first. Plain text only, at most %d bytes. ", MaxTextBytes) +
			"Kleia never reads the clipboard.",
		InputSchema: json.RawMessage(writeSchema),
	}
}

// Effects implements command.Handler: the clipboard is outside the
// conversation, and the result only says the copy happened.
func (w *Write) Effects() command.Effects {
	return command.Effects{Impact: command.SideEffect, Output: command.Trusted}
}

// Prepare implements command.Preparer: an invalid text is refused before
// the approval window.
func (w *Write) Prepare(_ context.Context, args json.RawMessage) (command.Prepared, error) {
	if _, err := text(args); err != nil {
		return command.Prepared{}, err
	}
	return command.Prepared{}, nil
}

// Run implements command.Handler.
func (w *Write) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	t, err := text(args)
	if err != nil {
		return command.Output{}, err
	}
	if err := ctx.Err(); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", WriteName, err)
	}
	if w.d.Clipboard == nil {
		return command.Output{}, fmt.Errorf("%s: no clipboard on this system: %w", WriteName,
			errcode.New(errcode.ClipboardUnavailable))
	}
	if err := w.d.Clipboard.WriteText(ctx, t); err != nil {
		if ctx.Err() != nil {
			return command.Output{}, fmt.Errorf("%s: %w", WriteName, ctx.Err())
		}
		return command.Output{}, fmt.Errorf("%s: the system refused the clipboard: %w", WriteName,
			errcode.Wrap(errcode.ClipboardUnavailable, err))
	}
	return command.Output{Text: fmt.Sprintf("Copied to the clipboard (%d bytes).", len(t))}, nil
}

// text reads the text of the arguments and checks the clipboard takes it.
func text(args json.RawMessage) (string, error) {
	var in struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("%s: %w", WriteName, command.ErrInvalidArgs)
	}
	switch {
	case in.Text == "":
		return "", fmt.Errorf("%s: empty text: %w", WriteName, command.ErrInvalidArgs)
	case strings.ContainsRune(in.Text, 0):
		return "", fmt.Errorf("%s: the text holds a NUL character: %w", WriteName, command.ErrInvalidArgs)
	case len(in.Text) > MaxTextBytes:
		return "", fmt.Errorf("%s: %d bytes, more than %d: %w", WriteName, len(in.Text), MaxTextBytes,
			command.ErrInvalidArgs)
	}
	return in.Text, nil
}
