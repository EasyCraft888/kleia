package acceptance_test

import (
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/clipboard"
	"github.com/easycraft/kleia/internal/ports"
)

// E13-18 seam: the only place the steps reach the clipboard module of
// internal/modules/clipboard over the port ports.Clipboard (WriteText(ctx,
// text) error), wired as cmd/assistant wires it. The module turns any error
// of the port into the coded error clipboard.unavailable, and so does a nil
// clipboard; Defaults gives clipboard.write the level Confirm. Nothing else
// in the steps names the package.

// clipboardWriteTool is the name of the tool: the scenarios name it
// literally.
const clipboardWriteTool = "clipboard.write"

// clipboardTextLimit is the longest text clipboard.write takes, the
// module's own cap, in bytes; one byte more is refused as an invalid
// argument.
const clipboardTextLimit = clipboard.MaxTextBytes

// clipboardModule returns the tools of the clipboard module over this
// clipboard (nil: Kleia has no clipboard on this system), with the module's
// default rules.
func clipboardModule(cb *fakeClipboard) ([]command.Handler, []ports.PermissionRule, error) {
	var c ports.Clipboard // nil: no clipboard on this system
	if cb != nil {
		c = cb
	}
	return clipboard.Handlers(clipboard.Deps{Clipboard: c}), clipboard.Defaults(), nil
}
