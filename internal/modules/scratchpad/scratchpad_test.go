package scratchpad_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/modules/scratchpad"
	"github.com/easycraft/kleia/internal/ports"
)

var day = time.Date(2026, 11, 24, 9, 30, 0, 0, time.UTC)

// fakeStore keeps the scratchpads of the known conversations; err, if set,
// fails every call.
type fakeStore struct {
	pads map[ports.ConversationID]ports.Scratchpad
	err  error
}

func newFake(ids ...ports.ConversationID) *fakeStore {
	f := &fakeStore{pads: map[ports.ConversationID]ports.Scratchpad{}}
	for _, id := range ids {
		f.pads[id] = ports.Scratchpad{}
	}
	return f
}

func (f *fakeStore) Scratchpad(_ context.Context, id ports.ConversationID) (ports.Scratchpad, error) {
	return f.pads[id], f.err
}

func (f *fakeStore) SetScratchpad(_ context.Context, id ports.ConversationID, content string, at time.Time) (ports.Scratchpad, error) {
	if f.err != nil {
		return ports.Scratchpad{}, f.err
	}
	if _, ok := f.pads[id]; !ok {
		return ports.Scratchpad{}, ports.ErrConversationNotFound
	}
	f.pads[id] = ports.Scratchpad{Content: content, UpdatedAt: at}
	return f.pads[id], nil
}

type world struct {
	env   *commandtest.Env
	read  *command.Command
	write *command.Command
	store *fakeStore
}

func newWorld(t *testing.T, store *fakeStore) *world {
	t.Helper()
	var rules []string
	for _, r := range scratchpad.Defaults() {
		rules = append(rules, r.Pattern, string(r.Level))
	}
	env := commandtest.NewEnv(t, command.Deps{}, rules...)
	hs := scratchpad.Handlers(scratchpad.Deps{Store: store, Now: func() time.Time { return day }})
	return &world{env: env, read: env.Wrap(t, hs[0]), write: env.Wrap(t, hs[1]), store: store}
}

func run(t *testing.T, c *command.Command, inv command.Invocation, args string) command.Result {
	t.Helper()
	res, err := c.Execute(context.Background(), inv, json.RawMessage(args))
	if err != nil && res.Status == command.StatusSuccess {
		t.Fatalf("success with an error: %v", err)
	}
	return res
}

func data(t *testing.T, res command.Result) scratchpad.Result {
	t.Helper()
	var r scratchpad.Result
	if err := json.Unmarshal(res.Output.Data, &r); err != nil {
		t.Fatalf("data %s: %v", res.Output.Data, err)
	}
	return r
}

var conv = command.Invocation{Conversation: "c1"}

func TestWriteThenReadWithoutApproval(t *testing.T) {
	w := newWorld(t, newFake("c1"))
	res := run(t, w.write, conv, `{"content": "# Plan\n- [ ] sort mail"}`)
	if res.Status != command.StatusSuccess || res.Decision != ports.DecisionAuto {
		t.Fatalf("write: %+v", res)
	}
	if got := data(t, res); got.Content != "# Plan\n- [ ] sort mail" || got.Size != 22 || !got.Updated.Equal(day) {
		t.Fatalf("write data: %+v", got)
	}
	res = run(t, w.read, conv, `{}`)
	if res.Status != command.StatusSuccess || !strings.Contains(res.Output.Text, "sort mail") || res.Untrusted {
		t.Fatalf("read: %+v", res)
	}
	if len(w.env.Approver.Requests()) != 0 {
		t.Fatal("an approval was asked")
	}
}

func TestReadEmpty(t *testing.T) {
	w := newWorld(t, newFake("c1"))
	res := run(t, w.read, conv, `{}`)
	if res.Output.Text != "The scratchpad is empty." || data(t, res).Content != "" {
		t.Fatalf("read: %+v", res)
	}
}

func TestAppend(t *testing.T) {
	w := newWorld(t, newFake("c1"))
	run(t, w.write, conv, `{"content": "first", "mode": "append"}`)
	run(t, w.write, conv, `{"content": "second", "mode": "append"}`)
	if got := w.store.pads["c1"].Content; got != "first\nsecond" {
		t.Fatalf("content = %q", got)
	}
	run(t, w.write, conv, `{"content": "fresh"}`)
	if got := w.store.pads["c1"].Content; got != "fresh" {
		t.Fatalf("content after replace = %q", got)
	}
}

func TestTooLarge(t *testing.T) {
	w := newWorld(t, newFake("c1"))
	run(t, w.write, conv, `{"content": "kept"}`)
	big, _ := json.Marshal(map[string]string{"content": strings.Repeat("x", scratchpad.MaxBytes), "mode": "append"})
	res := run(t, w.write, conv, string(big))
	if res.Status != command.StatusInvalidArgs {
		t.Fatalf("status = %s", res.Status)
	}
	if got := w.store.pads["c1"].Content; got != "kept" {
		t.Fatalf("content = %q", got)
	}
	exact, _ := json.Marshal(map[string]string{"content": strings.Repeat("x", scratchpad.MaxBytes)})
	if res := run(t, w.write, conv, string(exact)); res.Status != command.StatusSuccess {
		t.Fatalf("exactly the maximum: %s", res.Status)
	}
}

func TestContaminatedConversation(t *testing.T) {
	w := newWorld(t, newFake("c1"))
	tainted := command.Invocation{Conversation: "c1", Contaminated: true}
	if res := run(t, w.write, tainted, `{"content": "from a web page"}`); res.Decision != ports.DecisionAuto {
		t.Fatalf("write in a tainted conversation: %+v", res)
	}
	if res := run(t, w.read, tainted, `{}`); !res.Untrusted {
		t.Fatalf("read in a tainted conversation is trusted: %+v", res)
	}
}

func TestIsolatedConversations(t *testing.T) {
	w := newWorld(t, newFake("c1", "c2"))
	run(t, w.write, conv, `{"content": "c1 only"}`)
	res := run(t, w.read, command.Invocation{Conversation: "c2"}, `{}`)
	if data(t, res).Content != "" {
		t.Fatalf("c2 sees %q", data(t, res).Content)
	}
}

func TestFailures(t *testing.T) {
	w := newWorld(t, newFake("c1"))
	if res := run(t, w.write, command.Invocation{}, `{"content": "x"}`); res.Status != command.StatusFailed {
		t.Fatalf("no conversation: %s", res.Status)
	}
	if res := run(t, w.read, command.Invocation{}, `{}`); res.Status != command.StatusFailed {
		t.Fatalf("read without conversation: %s", res.Status)
	}
	if res := run(t, w.write, command.Invocation{Conversation: "gone"}, `{"content": "x"}`); res.Status != command.StatusFailed {
		t.Fatalf("unknown conversation: %s", res.Status)
	}
	w.store.err = errors.New("disk")
	if res := run(t, w.read, conv, `{}`); res.Status != command.StatusFailed {
		t.Fatalf("read failure: %s", res.Status)
	}
	if res := run(t, w.write, conv, `{"content": "x", "mode": "append"}`); res.Status != command.StatusFailed {
		t.Fatalf("append failure: %s", res.Status)
	}
	if res := run(t, w.write, conv, `{"content": 3}`); res.Status != command.StatusInvalidArgs {
		t.Fatalf("invalid args: %s", res.Status)
	}
}

// A store in the context (a sub-agent's own scratchpad, E37-1) replaces the
// conversation's, for reading and writing alike.
func TestContextStoreWins(t *testing.T) {
	w := newWorld(t, newFake("c1"))
	run(t, w.write, conv, `{"content": "Parent plan"}`)
	own := newFake("c1")
	ctx := ports.WithScratchpadStore(context.Background(), own)
	for _, args := range []string{`{"content": "Sub notes"}`, `{"content": "more", "mode": "append"}`} {
		if res, err := w.write.Execute(ctx, conv, json.RawMessage(args)); err != nil || res.Status != command.StatusSuccess {
			t.Fatalf("write %s: %+v, %v", args, res, err)
		}
	}
	res, err := w.read.Execute(ctx, conv, json.RawMessage(`{}`))
	if err != nil || !strings.Contains(res.Output.Text, "Sub notes\nmore") || strings.Contains(res.Output.Text, "Parent") {
		t.Fatalf("read in the context store: %+v, %v", res, err)
	}
	if got := w.store.pads["c1"].Content; got != "Parent plan" {
		t.Fatalf("the conversation's scratchpad is %q", got)
	}
}
