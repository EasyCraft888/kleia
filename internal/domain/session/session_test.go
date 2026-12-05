package session_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// memStore is an in-memory ConversationStore.
type memStore struct {
	convs map[ports.ConversationID]ports.Conversation
}

func (s *memStore) Save(_ context.Context, c ports.Conversation) error {
	s.convs[c.ID] = c
	return nil
}

func (s *memStore) Load(_ context.Context, id ports.ConversationID) (ports.Conversation, error) {
	c, ok := s.convs[id]
	if !ok {
		return c, ports.ErrConversationNotFound
	}
	return c, nil
}
func (s *memStore) List(context.Context) ([]ports.ConversationSummary, error) { return nil, nil }
func (s *memStore) Search(context.Context, string) ([]ports.ConversationSummary, error) {
	return nil, nil
}
func (s *memStore) SetPinned(context.Context, ports.ConversationID, bool) error  { return nil }
func (s *memStore) SetTitle(context.Context, ports.ConversationID, string) error { return nil }
func (s *memStore) ReplaceTitle(context.Context, ports.ConversationID, string, string) (bool, error) {
	return false, nil
}
func (s *memStore) Delete(context.Context, ports.ConversationID) ([]string, error) {
	return nil, nil
}
func (s *memStore) AttachmentIDs(context.Context) ([]string, error) { return nil, nil }
func (s *memStore) SavedTranscript(context.Context, string) (*ports.AttachmentTranscript, error) {
	return nil, nil
}

func (s *memStore) SavedSummary(context.Context, string) (*ports.AttachmentDerived, error) {
	return nil, nil
}

type models struct {
	llm ports.LLM
	def *session.Model
}

func (m models) LLM(string, string) (ports.LLM, error) { return m.llm, nil }
func (m models) Available() []session.ModelInfo {
	return []session.ModelInfo{
		{Model: session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
		{Model: session.Model{Provider: "lmstudio", Model: "qwen3-32b"}, Local: true},
	}
}
func (models) Discover(context.Context, session.Model) {}
func (m models) Default() (session.Model, bool) {
	if m.def == nil {
		return session.Model{}, false
	}
	return *m.def, true
}

type usage struct{ recorded []ports.Usage }

func (u *usage) Price(_, _ string, x ports.Usage) (float64, bool, bool) {
	return float64(x.InputTokens+x.OutputTokens) / 100, true, false
}

func (u *usage) Record(_ context.Context, _ ports.ConversationID, _, _ string, x ports.Usage) error {
	u.recorded = append(u.recorded, x)
	return nil
}

func setup(t *testing.T, llm ports.LLM) (*session.Manager, *memStore, *usage, *[]agent.Event) {
	t.Helper()
	store := &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c"}}}
	u := &usage{}
	var events []agent.Event
	m, err := session.New(session.Deps{
		Store: store, Usage: u,
		Models: models{llm: llm, def: &session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
		Sink:   func(_ ports.ConversationID, e agent.Event) { events = append(events, e) },
	})
	if err != nil {
		t.Fatal(err)
	}
	return m, store, u, &events
}

func TestSendSavesTitleModelAndUsage(t *testing.T) {
	m, store, u, _ := setup(t, llmtest.New(llmtest.Text("Hello", " there")))
	done, err := m.Start(context.Background(), "c", "Prepare Friday's committee\nwith the minutes")
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	c := store.convs["c"]
	if c.Title != "Prepare Friday's committee" || c.Provider != "anthropic" || c.Model != "claude-sonnet-5-5" {
		t.Errorf("conversation %+v", c)
	}
	if len(c.Messages) != 2 || c.Messages[0].At.IsZero() {
		t.Errorf("messages %+v", c.Messages)
	}
	if len(u.recorded) != 1 || u.recorded[0].OutputTokens != 5 {
		t.Errorf("usage %+v", u.recorded)
	}
}

// Changed means "conversation and usage committed": the costs screen
// refreshes on it, so the usage must already be recorded.
func TestSendRecordsUsageBeforeChanged(t *testing.T) {
	store := &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c"}}}
	u := &usage{}
	var recordedAtChange []int
	m, err := session.New(session.Deps{
		Store: store, Usage: u,
		Models:  models{llm: llmtest.New(llmtest.Text("Hello")), def: &session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
		Changed: func(ports.ConversationID) { recordedAtChange = append(recordedAtChange, len(u.recorded)) },
	})
	if err != nil {
		t.Fatal(err)
	}
	done, err := m.Start(context.Background(), "c", "hi")
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(recordedAtChange) != 1 || recordedAtChange[0] != 1 {
		t.Errorf("usage records seen by Changed: %v, expected [1]", recordedAtChange)
	}
}

func TestCancelStopsImmediately(t *testing.T) {
	m, store, _, events := setup(t, llmtest.New(llmtest.Hang(ports.TextDelta{Text: "Thinking"})))
	done, err := m.Start(context.Background(), "c", "long task")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for !m.Running("c") && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if _, err := m.Start(context.Background(), "c", "again"); !isCode(err, errcode.AgentBusy) {
		t.Errorf("second request: %v", err)
	}
	if !m.Cancel("c") {
		t.Fatal("nothing to cancel")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("outcome %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancel did not stop the request")
	}
	if len(store.convs["c"].Messages) == 0 {
		t.Error("the user's message was not saved")
	}
	last := (*events)[len(*events)-1]
	if f, ok := last.(agent.Finished); !ok || !errors.Is(f.Err, context.Canceled) {
		t.Errorf("last event %#v", last)
	}
}

func TestStopWaitsForTheRequestToLeave(t *testing.T) {
	m, _, _, _ := setup(t, llmtest.New(llmtest.Hang(ports.TextDelta{Text: "Thinking"})))
	if err := m.Stop(context.Background(), "c"); err != nil {
		t.Fatalf("nothing running: %v", err)
	}
	done, err := m.Start(context.Background(), "c", "long task")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for !m.Running("c") && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := m.Stop(ctx, "c"); err != nil {
		t.Fatal(err)
	}
	if m.Running("c") {
		t.Fatal("still running after Stop")
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("outcome %v", err)
	}
}

func TestStopGivesUpWithItsContext(t *testing.T) {
	m, _, _, _ := setup(t, llmtest.New(llmtest.Hang(ports.TextDelta{Text: "Thinking"})))
	done, err := m.Start(context.Background(), "c", "long task")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for !m.Running("c") && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// The request is cancelled all the same; an ended context may win the race.
	if err := m.Stop(ctx, "c"); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("stop: %v", err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("outcome %v", err)
	}
}

func TestNoModelConfigured(t *testing.T) {
	store := &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c"}}}
	m, _ := session.New(session.Deps{Store: store, Models: models{}})
	if _, err := m.Start(context.Background(), "c", "hi"); !isCode(err, errcode.ModelNotConfigured) {
		t.Errorf("%v", err)
	}
}

func TestTitle(t *testing.T) {
	long := "aaaaaaaaaa aaaaaaaaaa aaaaaaaaaa aaaaaaaaaa aaaaaaaaaa aaaaaaaaaa aaaa"
	if got := session.Title(long); len([]rune(got)) > session.TitleLength || got[len(got)-3:] != "…" {
		t.Errorf("%q", got)
	}
}

func isCode(err error, code errcode.Code) bool {
	c, ok := errcode.As(err)
	return ok && c.Code == code
}

func TestSelectionAndSetModel(t *testing.T) {
	m, store, _, _ := setup(t, llmtest.New())
	ctx := context.Background()
	sel, ok, err := m.Selection(ctx, "c")
	if err != nil || !ok || sel.Provider != "anthropic" || sel.Local {
		t.Fatalf("default selection %+v %v %v", sel, ok, err)
	}
	local := session.Model{Provider: "lmstudio", Model: "qwen3-32b"}
	if err := m.SetModel(ctx, "c", local); err != nil {
		t.Fatal(err)
	}
	if c := store.convs["c"]; c.Provider != "lmstudio" || c.Model != "qwen3-32b" {
		t.Errorf("saved %+v", c)
	}
	sel, _, _ = m.Selection(ctx, "c")
	if !sel.Local || sel.Model != local {
		t.Errorf("selection %+v", sel)
	}
	if err := m.SetModel(ctx, "c", session.Model{Provider: "x", Model: "y"}); !isCode(err, errcode.ModelNotConfigured) {
		t.Errorf("unknown model: %v", err)
	}
	if sel, ok, _ := m.Selection(ctx, ""); !ok || sel.Provider != "anthropic" {
		t.Errorf("no conversation: %+v", sel)
	}
}

func TestEachModelCallIsPricedAndRecorded(t *testing.T) {
	llm := llmtest.New(
		llmtest.Calls("Looking.", llmtest.Call("1", "tasks.list", `{}`)),
		llmtest.Text("Four tasks."),
	)
	m, store, u, _ := setup(t, llm)
	done, err := m.Start(context.Background(), "c", "List my tasks")
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(u.recorded) != 2 {
		t.Fatalf("ledger rows %+v, want one per model call", u.recorded)
	}
	var priced int
	for _, msg := range store.convs["c"].Messages {
		if msg.Usage != nil {
			priced++
			if msg.Usage.Provider != "anthropic" || msg.Usage.Model != "claude-sonnet-5-5" || msg.Usage.Cost != 0.15 || !msg.Usage.Priced {
				t.Errorf("usage %+v", msg.Usage)
			}
		}
	}
	if priced != 2 {
		t.Errorf("%d priced messages", priced)
	}
}

// A conversation started on a model no longer offered (pinned to Anthropic
// by the old default, a model unticked since) continues with the default
// one, saved with the turn; an offered model is kept.
func TestModelNoLongerOfferedFallsBackToTheDefault(t *testing.T) {
	m, store, _, _ := setup(t, llmtest.New(llmtest.Text("ok"), llmtest.Text("ok")))
	ctx := context.Background()
	store.convs["c"] = ports.Conversation{ID: "c", Provider: "anthropic", Model: "claude-opus-5-5"}
	if sel, ok, _ := m.Selection(ctx, "c"); !ok || sel.Model.Model != "claude-sonnet-5-5" {
		t.Errorf("selection %+v", sel)
	}
	done, err := m.Start(ctx, "c", "what time is it?")
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if c := store.convs["c"]; c.Provider != "anthropic" || c.Model != "claude-sonnet-5-5" {
		t.Errorf("saved %+v", c)
	}

	local := session.Model{Provider: "lmstudio", Model: "qwen3-32b"}
	if err := m.SetModel(ctx, "c", local); err != nil {
		t.Fatal(err)
	}
	if done, err = m.Start(ctx, "c", "again"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if c := store.convs["c"]; c.Provider != "lmstudio" || c.Model != "qwen3-32b" {
		t.Errorf("offered model not kept: %+v", c)
	}
}
