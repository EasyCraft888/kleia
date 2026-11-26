package wails

import (
	"context"
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/ports"
)

// TextSetter is the part of application.ClipboardManager the clipboard
// writes through: SetText reports whether the system took the text.
type TextSetter interface {
	SetText(text string) bool
}

// errClipboardRefused: the system did not take the text.
var errClipboardRefused = errors.New("the system refused the text")

// Clipboard is ports.Clipboard over the clipboard of Wails (ADR 0071): it
// only writes text; nothing in Kleia reads the clipboard back.
type Clipboard struct{ setter TextSetter }

// NewClipboard is the clipboard writing through setter.
func NewClipboard(setter TextSetter) *Clipboard { return &Clipboard{setter: setter} }

// WriteText implements ports.Clipboard. A cancelled call writes nothing.
func (c *Clipboard) WriteText(ctx context.Context, text string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("clipboard: %w", err)
	}
	if !c.setter.SetText(text) {
		return fmt.Errorf("clipboard: %w", errClipboardRefused)
	}
	return nil
}

// Clipboard is the clipboard of the computer, write only.
func (d *Desktop) Clipboard() ports.Clipboard { return NewClipboard(d.app.Clipboard) }
