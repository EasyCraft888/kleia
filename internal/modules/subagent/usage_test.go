package subagent_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/subagent"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// tracker prices each call at 1.00 per 1000 input tokens and keeps what it
// records; err, if set, fails every record.
type tracker struct {
	err error

	mu       sync.Mutex
	recorded []recorded
	signal   chan struct{}
}

type recorded struct {
	conv            ports.ConversationID
	provider, model string
	usage           ports.Usage
	cancelled       bool
}

func newTracker(err error) *tracker { return &tracker{err: err, signal: make(chan struct{}, 16)} }

func (u *tracker) Price(_, _ string, call ports.Usage) (cost float64, priced, local bool) {
	return float64(call.InputTokens) / 1000, true, false
}

func (u *tracker) Record(ctx context.Context, conv ports.ConversationID, provider, model string, call ports.Usage) error {
	u.mu.Lock()
	u.recorded = append(u.recorded, recorded{conv: conv, provider: provider, model: model, usage: call, cancelled: ctx.Err() != nil})
	u.mu.Unlock()
	u.signal <- struct{}{}
	return u.err
}

func (u *tracker) records() []recorded {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.recorded)
}

// wait waits for n records.
func (u *tracker) wait(t *testing.T, n int) []recorded {
	t.Helper()
	for range n {
		select {
		case <-u.signal:
		case <-time.After(5 * time.Second):
			t.Fatalf("%d record(s), expected %d", len(u.records()), n)
		}
	}
	return u.records()
}

// A successful delegation records each call of the sub-agent on the user's
// conversation with the sub-agent's model, and returns them priced.
func TestSucceededDelegationRecordsAndReturnsItsCalls(t *testing.T) {
	u := newTracker(nil)
	w := newPricedWorld(t, llmtest.New(llmtest.Calls("", llmtest.Call("1", "notes.read", `{}`)), llmtest.Text("done")), u)
	res := w.run(on(remote), `{"name": "r", "task": "t", "tools": ["notes.read"], "model": "lmstudio/qwen"}`)
	if res.Status != command.StatusSuccess || len(res.Output.Warnings) != 0 {
		t.Fatalf("result %+v", res)
	}
	got := u.records()
	if len(got) != 2 || got[0].conv != "c" || got[0].provider != "lmstudio" || got[0].model != "qwen" || got[0].usage.InputTokens != 10 {
		t.Fatalf("records %+v", got)
	}
	want := ports.MessageUsage{Provider: "lmstudio", Model: "qwen", InputTokens: 10, OutputTokens: 5, Cost: 0.01, Priced: true}
	if len(res.Output.Usage) != 2 || res.Output.Usage[0] != want || res.Output.Usage[1] != want {
		t.Fatalf("usage %+v, expected twice %+v", res.Output.Usage, want)
	}
}

// A failed delegation still records the calls made and returns them, the
// result keeping no text.
func TestFailedDelegationRecordsItsCalls(t *testing.T) {
	u := newTracker(nil)
	w := newPricedWorld(t, llmtest.New(
		llmtest.Calls("", llmtest.Call("1", "notes.read", `{}`)),
		llmtest.Fail(errors.New("overloaded"), false),
	), u)
	res := w.run(on(remote), `{"name": "r", "task": "t", "tools": ["notes.read"]}`)
	if res.Status != command.StatusFailed || !strings.HasPrefix(res.Note, "model.failed") {
		t.Fatalf("result %+v", res)
	}
	if len(u.records()) != 1 || len(res.Output.Usage) != 1 || res.Output.Usage[0].Provider != "anthropic" || res.Output.Text != "" {
		t.Fatalf("records %+v, output %+v", u.records(), res.Output)
	}
}

// A cancelled delegation records the calls made, on a context that is no
// longer cancelled.
func TestCancelledDelegationRecordsItsCalls(t *testing.T) {
	ctx, cancel := context.WithCancel(on(remote))
	defer cancel()
	llm := &cancelOnCall{LLM: llmtest.New(
		llmtest.Calls("", llmtest.Call("1", "notes.read", `{}`)),
		llmtest.Hang(),
	), n: 2, cancel: cancel}
	u := newTracker(nil)
	w := newPricedWorld(t, llm, u)
	if res := w.run(ctx, `{"name": "r", "task": "t", "tools": ["notes.read"]}`); res.Status != command.StatusCancelled {
		t.Fatalf("result %+v", res)
	}
	if got := u.wait(t, 1); len(got) != 1 || got[0].cancelled || got[0].conv != "c" {
		t.Fatalf("records %+v", got)
	}
}

// A successful delegation whose usage is not recorded succeeds with a
// warning, its calls still on its result.
func TestUnrecordedUsageWarnsOnSuccess(t *testing.T) {
	u := newTracker(errors.New("disk full"))
	w := newPricedWorld(t, llmtest.New(llmtest.Calls("", llmtest.Call("1", "notes.read", `{}`)), llmtest.Text("done")), u)
	res := w.run(on(remote), `{"name": "r", "task": "t", "tools": ["notes.read"]}`)
	if res.Status != command.StatusSuccess || !slices.Equal(res.Output.Warnings, []string{subagent.WarnUsageNotRecorded}) {
		t.Fatalf("result %+v", res)
	}
	// The first failure stops the recording, not the pricing.
	if len(u.records()) != 1 || len(res.Output.Usage) != 2 {
		t.Fatalf("records %+v, usage %+v", u.records(), res.Output.Usage)
	}
}

// A failed delegation whose usage is not recorded says both.
func TestUnrecordedUsageJoinsTheFailure(t *testing.T) {
	u := newTracker(errors.New("disk full"))
	w := newPricedWorld(t, llmtest.New(llmtest.Text("  ")), u)
	res := w.run(on(remote), `{"name": "r", "task": "t", "tools": []}`)
	if res.Status != command.StatusFailed || !strings.Contains(res.Note, "no answer") || !strings.Contains(res.Note, "disk full") {
		t.Fatalf("result %+v", res)
	}
	if len(res.Output.Usage) != 1 {
		t.Fatalf("usage %+v", res.Output.Usage)
	}
}
