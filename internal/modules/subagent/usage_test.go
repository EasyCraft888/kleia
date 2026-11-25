package subagent_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/session"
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

// late is what the sub-agent of the first delegate call left on it.
func late(t *testing.T, w *world, args string, model session.Model) (command.Result, ports.LateResult) {
	t.Helper()
	sc := newScope()
	ctx := in(sc, model)
	if d := w.run(ctx, args); d.Status != command.StatusSuccess {
		t.Fatalf("delegate %+v", d)
	}
	res := w.waitFor(ctx, `{}`)
	return res, sc.close()["d1"]
}

// A successful sub-agent records each of its calls on the user's
// conversation with its model, and leaves them priced on its delegate call
// and in its end.
func TestSucceededSubAgentRecordsAndLeavesItsCalls(t *testing.T) {
	u := newTracker(nil)
	w := newPricedWorld(t, llmtest.New(llmtest.Calls("", llmtest.Call("1", "notes.read", `{}`)), llmtest.Text("done")), u)
	res, l := late(t, w, `{"name": "r", "task": "t", "tools": ["notes.read"], "model": "lmstudio/qwen"}`, remote)
	if res.Status != command.StatusSuccess || len(res.Output.Warnings) != 0 || len(res.Output.Usage) != 0 {
		t.Fatalf("wait %+v", res)
	}
	got := u.records()
	if len(got) != 2 || got[0].conv != "c" || got[0].provider != "lmstudio" || got[0].model != "qwen" || got[0].usage.InputTokens != 10 {
		t.Fatalf("records %+v", got)
	}
	want := ports.MessageUsage{Provider: "lmstudio", Model: "qwen", InputTokens: 10, OutputTokens: 5, Cost: 0.01, Priced: true}
	if len(l.Usage) != 2 || l.Usage[0] != want || l.Usage[1] != want {
		t.Fatalf("usage %+v, expected twice %+v", l.Usage, want)
	}
	if ends := w.sink.all(); len(ends) != 1 || len(ends[0].Usage) != 2 || ends[0].Usage[0] != want {
		t.Fatalf("ends %+v", ends)
	}
}

// A failed sub-agent still records the calls made and leaves them.
func TestFailedSubAgentRecordsItsCalls(t *testing.T) {
	u := newTracker(nil)
	w := newPricedWorld(t, llmtest.New(
		llmtest.Calls("", llmtest.Call("1", "notes.read", `{}`)),
		llmtest.Fail(errors.New("overloaded"), false),
	), u)
	res, l := late(t, w, `{"name": "r", "task": "t", "tools": ["notes.read"]}`, remote)
	if res.Output.Text != "r (failed: model.failed)" {
		t.Fatalf("wait %+v", res)
	}
	if len(u.records()) != 1 || len(l.Usage) != 1 || l.Usage[0].Provider != "anthropic" {
		t.Fatalf("records %+v, late %+v", u.records(), l)
	}
}

// A sub-agent stopped by the end of the message records the calls made, on
// a context that is no longer cancelled.
func TestStoppedSubAgentRecordsItsCalls(t *testing.T) {
	llm := llmtest.New(llmtest.Calls("", llmtest.Call("1", "notes.read", `{}`)), llmtest.Hang())
	u := newTracker(nil)
	w := newPricedWorld(t, llm, u)
	sc := newScope()
	if d := w.run(in(sc, remote), `{"name": "r", "task": "t", "tools": ["notes.read"]}`); d.Status != command.StatusSuccess {
		t.Fatalf("delegate %+v", d)
	}
	waitHanging(t, llm, 2)
	l := sc.close()["d1"]
	if got := u.wait(t, 1); len(got) != 1 || got[0].cancelled || got[0].conv != "c" {
		t.Fatalf("records %+v", got)
	}
	if len(l.Usage) != 1 {
		t.Fatalf("late %+v", l)
	}
}

// A sub-agent whose usage is not recorded still answers, the wait warning
// of it, its calls still left on its delegate call.
func TestUnrecordedUsageWarnsOnTheWait(t *testing.T) {
	u := newTracker(errors.New("disk full"))
	w := newPricedWorld(t, llmtest.New(llmtest.Calls("", llmtest.Call("1", "notes.read", `{}`)), llmtest.Text("done")), u)
	res, l := late(t, w, `{"name": "r", "task": "t", "tools": ["notes.read"]}`, remote)
	if res.Status != command.StatusSuccess || !slices.Equal(res.Output.Warnings, []string{subagent.WarnUsageNotRecorded}) {
		t.Fatalf("wait %+v", res)
	}
	// The first failure stops the recording, not the pricing.
	if len(u.records()) != 1 || len(l.Usage) != 2 {
		t.Fatalf("records %+v, usage %+v", u.records(), l.Usage)
	}
}

// A failed sub-agent whose usage is not recorded says both.
func TestUnrecordedUsageOfAFailure(t *testing.T) {
	u := newTracker(errors.New("disk full"))
	w := newPricedWorld(t, llmtest.New(llmtest.Text("  ")), u)
	res, l := late(t, w, `{"name": "r", "task": "t", "tools": []}`, remote)
	if res.Output.Text != "r (failed: tool.failed)" || !slices.Equal(res.Output.Warnings, []string{subagent.WarnUsageNotRecorded}) {
		t.Fatalf("wait %+v", res)
	}
	if len(l.Usage) != 1 {
		t.Fatalf("usage %+v", l.Usage)
	}
}
