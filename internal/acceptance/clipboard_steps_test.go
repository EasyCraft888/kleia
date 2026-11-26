package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// fakeClipboard is the clipboard of the computer, as ports.Clipboard sees
// it: it holds the last text written, or refuses every write as a system
// that denies the clipboard.
type fakeClipboard struct {
	mu     sync.Mutex
	text   string
	refuse bool
}

// errClipboardRefused is what the system answers when it denies the
// clipboard.
var errClipboardRefused = errors.New("fake: the system refuses the clipboard")

// WriteText implements ports.Clipboard.
func (c *fakeClipboard) WriteText(_ context.Context, text string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.refuse {
		return errClipboardRefused
	}
	c.text = text
	return nil
}

func (c *fakeClipboard) held() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.text
}

// clipboardWorld drives the clipboard module through the agent loop: a
// scripted model calls clipboard.write, the real Command and the fake
// clipboard answer.
type clipboardWorld struct {
	clipboard *fakeClipboard // nil: Kleia has no clipboard on this system
	refuse    bool           // the user refuses the copy
	sent      string         // the text the model asked to copy
	approver  *commandtest.Approver
	finished  []agent.ToolCallFinished
	conv      ports.Conversation
}

// copyText has the model call clipboard.write once with this text, then
// answer.
func (w *clipboardWorld) copyText(text string) error {
	w.sent = text
	raw, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return err
	}
	handlers, defaults, err := clipboardModule(w.clipboard)
	if err != nil {
		return err
	}
	rules, err := policy.WithDefaults(nil, defaults...)
	if err != nil {
		return err
	}
	w.approver = &commandtest.Approver{Log: &commandtest.Log{}}
	if w.refuse {
		w.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{Verdict: ports.VerdictRejected}, nil
		}
	}
	core, err := command.NewCore(command.Deps{
		Policy:   rules,
		Approver: w.approver,
		Journal:  &commandtest.Journal{Log: &commandtest.Log{}},
	})
	if err != nil {
		return err
	}
	tools := registry.New()
	for _, h := range handlers {
		cmd, err := core.Wrap(h)
		if err != nil {
			return err
		}
		if err := tools.Register(cmd); err != nil {
			return err
		}
	}
	hub := agent.NewHub(func(_ ports.ConversationID, e agent.Event) {
		if f, ok := e.(agent.ToolCallFinished); ok {
			w.finished = append(w.finished, f)
		}
	})
	model := llmtest.New(llmtest.Calls("", llmtest.Call("c1", clipboardWriteTool, string(raw))), llmtest.Text("Copied."))
	a, err := agent.New(model, tools, agent.Config{}, agent.WithHub(hub))
	if err != nil {
		return err
	}
	w.conv = ports.Conversation{ID: "clipboard"}
	return a.Send(context.Background(), &w.conv, "Copy this to my clipboard")
}

// copyCall is the end of the call to clipboard.write.
func (w *clipboardWorld) copyCall() (agent.ToolCallFinished, error) {
	for _, f := range w.finished {
		if f.Name == clipboardWriteTool {
			return f, nil
		}
	}
	return agent.ToolCallFinished{}, fmt.Errorf("%s was not called", clipboardWriteTool)
}

// copyStatus checks the status of the call to clipboard.write.
func (w *clipboardWorld) copyStatus(want command.Status) error {
	f, err := w.copyCall()
	if err != nil {
		return err
	}
	if f.Status != want {
		return fmt.Errorf("status %s (%q), want %s", f.Status, f.Result, want)
	}
	return nil
}

// clipboardApprovals are the approval requests of clipboard.write.
func (w *clipboardWorld) clipboardApprovals() []ports.ApprovalRequest {
	if w.approver == nil {
		return nil
	}
	var out []ports.ApprovalRequest
	for _, r := range w.approver.Requests() {
		if r.Tool == clipboardWriteTool {
			out = append(out, r)
		}
	}
	return out
}

// invalidClipboardText is the text of each kind of invalid argument.
func invalidClipboardText(kind string) string {
	switch kind {
	case "an empty text":
		return ""
	case "a text holding a NUL character":
		return "before\x00after"
	default: // a text longer than the clipboard limit
		return strings.Repeat("a", clipboardTextLimit+1)
	}
}

func initClipboard(sc *godog.ScenarioContext) {
	var w *clipboardWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &clipboardWorld{clipboard: &fakeClipboard{}}
		return ctx, nil
	})

	step(sc, `^the clipboard holds "([^"]*)"$`, func(text string) {
		w.clipboard.text = text
	})
	step(sc, `^the user refuses the copy to the clipboard$`, func() {
		w.refuse = true
	})
	step(sc, `^the system refuses to write the clipboard$`, func() {
		w.clipboard.refuse = true
	})
	step(sc, `^Kleia has no clipboard on this system$`, func() {
		w.clipboard = nil
	})

	step(sc, `^the model copies this text to the clipboard:$`, func(doc *godog.DocString) error {
		return w.copyText(doc.Content)
	})
	step(sc, `^the model copies "([^"]*)" to the clipboard$`, func(text string) error {
		return w.copyText(text)
	})
	step(sc, `^the model copies (an empty text|a text holding a NUL character|a text longer than the clipboard limit) to the clipboard$`,
		func(kind string) error {
			return w.copyText(invalidClipboardText(kind))
		})

	step(sc, `^the user is asked to approve copying that text to the clipboard$`, func() error {
		reqs := w.clipboardApprovals()
		if len(reqs) != 1 {
			return fmt.Errorf("%d approval requests for %s, want 1", len(reqs), clipboardWriteTool)
		}
		var args struct {
			Text *string `json:"text"`
		}
		if err := json.Unmarshal(reqs[0].Args, &args); err != nil {
			return fmt.Errorf("the approval window shows %s: %w", reqs[0].Args, err)
		}
		if args.Text == nil || *args.Text != w.sent {
			return fmt.Errorf("the approval window shows %s, want the text %q", reqs[0].Args, w.sent)
		}
		return nil
	})
	step(sc, `^the user is not asked to approve a copy to the clipboard$`, func() error {
		if reqs := w.clipboardApprovals(); len(reqs) != 0 {
			return fmt.Errorf("%d approval requests for %s, want none", len(reqs), clipboardWriteTool)
		}
		return nil
	})

	step(sc, `^the copy to the clipboard succeeds$`, func() error {
		return w.copyStatus(command.StatusSuccess)
	})
	step(sc, `^the copy to the clipboard is rejected$`, func() error {
		return w.copyStatus(command.StatusRejected)
	})
	step(sc, `^the copy to the clipboard ends with invalid arguments$`, func() error {
		return w.copyStatus(command.StatusInvalidArgs)
	})
	step(sc, `^the copy to the clipboard fails with the code "([^"]+)"$`, func(code string) error {
		if err := w.copyStatus(command.StatusFailed); err != nil {
			return err
		}
		f, _ := w.copyCall()
		if f.Error == nil {
			return fmt.Errorf("no coded error (%q), want the code %s", f.Result, code)
		}
		if string(f.Error.Code) != code {
			return fmt.Errorf("the code %s, want %s", f.Error.Code, code)
		}
		return nil
	})

	step(sc, `^the clipboard holds exactly that text$`, func() error {
		if got := w.clipboard.held(); got != w.sent {
			return fmt.Errorf("the clipboard holds %q, want %q", got, w.sent)
		}
		return nil
	})
	step(sc, `^the clipboard still holds "([^"]*)"$`, func(want string) error {
		if w.clipboard == nil {
			return errors.New("the scenario has no clipboard")
		}
		if got := w.clipboard.held(); got != want {
			return fmt.Errorf("the clipboard holds %q, want %q", got, want)
		}
		return nil
	})
	step(sc, `^the copy to the clipboard leaves the conversation untainted$`, func() error {
		if w.conv.Contaminated {
			return errors.New("the copy tainted the conversation")
		}
		return nil
	})
}
