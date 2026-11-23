package acceptance_test

import (
	"context"
	"fmt"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
)

// Paste steps (E17-6): the bytes the composer pastes, behind
// ChatService.AttachBytes, on the world of the send steps, and the
// threshold of pasted text the composer reads.

// paste pastes bytes named by the interface, with the named attachments
// already in the composer.
func (w *sendWorld) paste(ctx context.Context, name, desc string, accepted ...string) error {
	data, err := attachContent(desc)
	if err != nil {
		return err
	}
	if err := w.services(); err != nil {
		return err
	}
	ids, err := w.ids(accepted...)
	if err != nil {
		return err
	}
	result, err := w.chat.AttachBytes(ctx, name, "", data, ids)
	w.keep([]wails.AttachResult{result}, err)
	return err
}

func pasteSteps(sc *godog.ScenarioContext, world func() *sendWorld) {
	step(sc, `^the interface pastes "([^"]+)" holding ([^,]+)(?:, with "([^"]+)"(?: and "([^"]+)")? already attached)?$`, func(ctx context.Context, name, desc, a, b string) error {
		return world().paste(ctx, name, desc, a, b)
	})
	step(sc, `^the paste ends as "([^"]+)"$`, func(want string) error {
		w := world()
		if len(w.results) != 1 {
			return fmt.Errorf("results %+v", w.results)
		}
		r := w.results[0]
		switch {
		case want == "attached" && r.Attachment == nil:
			return fmt.Errorf("%s refused: %+v", r.Name, r.Error)
		case want != "attached" && (r.Error == nil || string(r.Error.Code) != want || r.Attachment != nil):
			return fmt.Errorf("%s: %+v, want %s", r.Name, r, want)
		}
		return nil
	})
	step(sc, `^Kleia stores (\d+) attachments?$`, func(ctx context.Context, want int) error {
		blobs, err := world().blobs.List(ctx)
		if err != nil || len(blobs) != want {
			return fmt.Errorf("stored %v (%w)", blobs, err)
		}
		return nil
	})
	step(sc, `^the attachment settings attach a pasted text longer than (\d+) characters$`, func(n int) {
		world().limits.PasteTextChars = n
	})
	step(sc, `^the composer attaches a pasted text longer than (\d+) characters$`, func(want int) error {
		w := world()
		if err := w.services(); err != nil {
			return err
		}
		if got := noErr(w.chat.AttachmentLimits()); got.PasteTextChars != want {
			return fmt.Errorf("told %+v", got)
		}
		return nil
	})
	step(sc, `^the composer reads no pasted file over (\d+) MB, nor over (\d+) MB for a message$`, func(file, message int) error {
		w := world()
		if err := w.services(); err != nil {
			return err
		}
		if got := noErr(w.chat.AttachmentLimits()); got.MaxFileBytes != int64(file)<<20 || got.MaxMessageBytes != int64(message)<<20 {
			return fmt.Errorf("told %+v", got)
		}
		return nil
	})
}

// megabytesOfText is "<n> MB of text": n MB of the letter a.
func megabytesOfText(desc string) ([]byte, bool) {
	var n int
	if _, err := fmt.Sscanf(desc, "%d MB of text", &n); err != nil || !strings.HasSuffix(desc, " MB of text") {
		return nil, false
	}
	return []byte(strings.Repeat("a", n<<20)), true
}
