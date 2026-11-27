package clipboard_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/clipboard"
	"github.com/easycraft/kleia/internal/ports"
)

type fakeClipboard struct {
	text string
	err  error
}

func (c *fakeClipboard) WriteText(_ context.Context, text string) error {
	if c.err != nil {
		return c.err
	}
	c.text = text
	return nil
}

func args(t *testing.T, text string) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func tool(c ports.Clipboard) *clipboard.Write {
	w, ok := clipboard.Handlers(clipboard.Deps{Clipboard: c})[0].(*clipboard.Write)
	if !ok {
		panic("clipboard.write is not the module's first tool")
	}
	return w
}

func TestSpecAndEffects(t *testing.T) {
	w := tool(nil)
	if got := w.Spec().Name; got != clipboard.WriteName {
		t.Fatalf("name %q", got)
	}
	if !json.Valid(w.Spec().InputSchema) {
		t.Fatal("invalid schema")
	}
	if e := w.Effects(); e.Impact != command.SideEffect || e.Output != command.Trusted {
		t.Fatalf("effects %+v", e)
	}
	d := clipboard.Defaults()
	if len(d) != 1 || d[0].Pattern != clipboard.WriteName || d[0].Level != ports.LevelConfirm {
		t.Fatalf("defaults %+v", d)
	}
}

func TestWriteCopiesTheExactText(t *testing.T) {
	c := &fakeClipboard{}
	text := "  line one\n\tline two é  "
	out, err := tool(c).Run(context.Background(), args(t, text))
	if err != nil {
		t.Fatal(err)
	}
	if c.text != text {
		t.Fatalf("clipboard %q, want %q", c.text, text)
	}
	if out.Text == "" {
		t.Fatal("no text for the model")
	}
}

func TestTheCapIsInBytes(t *testing.T) {
	c := &fakeClipboard{}
	w := tool(c)
	if _, err := w.Run(context.Background(), args(t, strings.Repeat("a", clipboard.MaxTextBytes))); err != nil {
		t.Fatalf("a text at the cap: %v", err)
	}
	if _, err := w.Prepare(context.Background(), args(t, strings.Repeat("a", clipboard.MaxTextBytes))); err != nil {
		t.Fatalf("prepare, a text at the cap: %v", err)
	}
	// Two bytes per character: half as many characters reach the cap.
	over := strings.Repeat("é", clipboard.MaxTextBytes/2) + "a"
	if _, err := w.Prepare(context.Background(), args(t, over)); !errors.Is(err, command.ErrInvalidArgs) {
		t.Fatalf("a text one byte over the cap: %v", err)
	}
}

func TestInvalidTextsAreRefusedBeforeAndAtTheRun(t *testing.T) {
	cases := map[string]json.RawMessage{
		"empty":   args(t, ""),
		"nul":     args(t, "a\x00b"),
		"too big": args(t, strings.Repeat("a", clipboard.MaxTextBytes+1)),
		"no json": json.RawMessage(`{`),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			c := &fakeClipboard{text: "before"}
			w := tool(c)
			if _, err := w.Prepare(context.Background(), raw); !errors.Is(err, command.ErrInvalidArgs) {
				t.Fatalf("prepare: %v", err)
			}
			if _, err := w.Run(context.Background(), raw); !errors.Is(err, command.ErrInvalidArgs) {
				t.Fatalf("run: %v", err)
			}
			if c.text != "before" {
				t.Fatalf("clipboard changed to %q", c.text)
			}
		})
	}
}

func TestPrepareKeepsAValidText(t *testing.T) {
	p, err := tool(nil).Prepare(context.Background(), args(t, "hello"))
	if err != nil || len(p.Args) != 0 {
		t.Fatalf("prepared %+v, %v", p, err)
	}
}

func unavailable(t *testing.T, err error) {
	t.Helper()
	c, ok := errcode.As(err)
	if !ok || c.Code != errcode.ClipboardUnavailable {
		t.Fatalf("error %v, want %s", err, errcode.ClipboardUnavailable)
	}
}

func TestNoClipboardIsUnavailable(t *testing.T) {
	_, err := tool(nil).Run(context.Background(), args(t, "hello"))
	unavailable(t, err)
}

func TestASystemRefusalIsUnavailable(t *testing.T) {
	cause := errors.New("pasteboard refused")
	_, err := tool(&fakeClipboard{err: cause}).Run(context.Background(), args(t, "hello"))
	unavailable(t, err)
	if !errors.Is(err, cause) {
		t.Fatal("the cause is lost for the journal")
	}
}

func TestACancelledCallWritesNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c := &fakeClipboard{text: "before"}
	if _, err := tool(c).Run(ctx, args(t, "hello")); !errors.Is(err, context.Canceled) {
		t.Fatalf("error %v", err)
	}
	if c.text != "before" {
		t.Fatalf("clipboard changed to %q", c.text)
	}
}

// cancelling cancels the call while the clipboard writes.
type cancelling struct{ cancel context.CancelFunc }

func (c cancelling) WriteText(context.Context, string) error {
	c.cancel()
	return errors.New("interrupted")
}

func TestACallCancelledDuringTheWriteKeepsTheContextError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	_, err := tool(cancelling{cancel}).Run(ctx, args(t, "hello"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error %v", err)
	}
	if _, ok := errcode.As(err); ok {
		t.Fatal("a cancellation is not clipboard.unavailable")
	}
}
