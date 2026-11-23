package session_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// holdingModels is a session.Models that also holds a process per
// conversation (E20-3): Acquire(ctx, conversation, provider) and
// Release(ctx, conversation, provider). It logs every call, in order.
type holdingModels struct {
	llm        ports.LLM
	acquireErr error

	mu  sync.Mutex
	log []string
}

func (h *holdingModels) note(s string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.log = append(h.log, s)
}

func (h *holdingModels) calls() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.log)
}

func (h *holdingModels) Acquire(_ context.Context, conv ports.ConversationID, provider string) error {
	h.note("acquire " + string(conv) + " " + provider)
	return h.acquireErr
}

func (h *holdingModels) Release(_ context.Context, conv ports.ConversationID, provider string) error {
	h.note("release " + string(conv) + " " + provider)
	return nil
}

func (h *holdingModels) LLM(provider, _ string) (ports.LLM, error) {
	h.note("llm " + provider)
	if provider == "ghost" {
		return nil, errors.New("unknown provider")
	}
	return h.llm, nil
}

func (*holdingModels) Available() []session.ModelInfo {
	return []session.ModelInfo{
		{Model: session.Model{Provider: "sandboxed", Model: "qwen3.gguf"}, Local: true},
		{Model: session.Model{Provider: "sandboxed", Model: "other.gguf"}, Local: true},
		{Model: session.Model{Provider: "lmstudio", Model: "qwen3-32b"}, Local: true},
	}
}
func (*holdingModels) Discover(context.Context, session.Model) {}
func (*holdingModels) Default() (session.Model, bool) {
	return session.Model{Provider: "sandboxed", Model: "qwen3.gguf"}, true
}

func holdingSetup(t *testing.T, models *holdingModels, conv ports.Conversation) (*session.Manager, *memStore) {
	t.Helper()
	store := &memStore{convs: map[ports.ConversationID]ports.Conversation{conv.ID: conv}}
	m, err := session.New(session.Deps{Store: store, Models: models})
	if err != nil {
		t.Fatal(err)
	}
	return m, store
}

func onSandboxed() ports.Conversation {
	return ports.Conversation{ID: "c", Provider: "sandboxed", Model: "qwen3.gguf"}
}

func wait(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the run did not finish")
	}
}

func TestStartAcquiresTheProvidersProcessBeforeAskingForTheModel(t *testing.T) {
	models := &holdingModels{llm: llmtest.New(llmtest.Text("ok"), llmtest.Text("ok"))}
	m, _ := holdingSetup(t, models, onSandboxed())
	for range 2 {
		done, err := m.Start(context.Background(), "c", "hello")
		if err != nil {
			t.Fatal(err)
		}
		wait(t, done)
	}
	want := []string{"acquire c sandboxed", "llm sandboxed", "acquire c sandboxed", "llm sandboxed"}
	if got := models.calls(); !slices.Equal(got, want) {
		t.Errorf("calls %v, want %v", got, want)
	}
}

func TestStartAcquiresTheDefaultModelsProviderForANewConversation(t *testing.T) {
	models := &holdingModels{llm: llmtest.New(llmtest.Text("ok"))}
	m, _ := holdingSetup(t, models, ports.Conversation{ID: "c"})
	done, err := m.Start(context.Background(), "c", "hello")
	if err != nil {
		t.Fatal(err)
	}
	wait(t, done)
	if got := models.calls(); len(got) == 0 || got[0] != "acquire c sandboxed" {
		t.Errorf("calls %v", got)
	}
}

// The code of a process that cannot start reaches the caller as it is: it is
// not turned into model.not_configured, which is what a failing LLM() gives.
func TestAcquireErrorIsReturnedAsItsOwnCode(t *testing.T) {
	models := &holdingModels{
		llm:        llmtest.New(llmtest.Text("ok")),
		acquireErr: errcode.New(errcode.SandboxExecutableMissing),
	}
	m, store := holdingSetup(t, models, onSandboxed())
	done, err := m.Start(context.Background(), "c", "hello")
	if err == nil || done != nil {
		t.Fatalf("Start gave %v, %v", done, err)
	}
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SandboxExecutableMissing {
		t.Errorf("error %v, want the code %s", err, errcode.SandboxExecutableMissing)
	}
	if got := models.calls(); slices.Contains(got, "llm sandboxed") {
		t.Errorf("the model was asked for after a failed start: %v", got)
	}
	if m.Running("c") || len(store.convs["c"].Messages) != 0 {
		t.Errorf("running %v, messages %+v", m.Running("c"), store.convs["c"].Messages)
	}
}

func TestAProviderWithoutAModelStillFailsAsNotConfigured(t *testing.T) {
	models := &holdingModels{llm: llmtest.New()}
	m, _ := holdingSetup(t, models, ports.Conversation{ID: "c", Provider: "ghost", Model: "x"})
	_, err := m.Start(context.Background(), "c", "hello")
	if c, ok := errcode.As(err); !ok || c.Code != errcode.ModelNotConfigured {
		t.Errorf("error %v, want the code %s", err, errcode.ModelNotConfigured)
	}
}

func TestSwitchingAwayFromAProviderReleasesIt(t *testing.T) {
	models := &holdingModels{llm: llmtest.New()}
	m, store := holdingSetup(t, models, onSandboxed())
	if err := m.SetModel(context.Background(), "c", session.Model{Provider: "lmstudio", Model: "qwen3-32b"}); err != nil {
		t.Fatal(err)
	}
	if got, want := models.calls(), []string{"release c sandboxed"}; !slices.Equal(got, want) {
		t.Errorf("calls %v, want %v", got, want)
	}
	if c := store.convs["c"]; c.Provider != "lmstudio" {
		t.Errorf("conversation %+v", c)
	}
}

func TestSwitchingToAnotherModelOfTheSameProviderKeepsIt(t *testing.T) {
	models := &holdingModels{llm: llmtest.New()}
	m, _ := holdingSetup(t, models, onSandboxed())
	if err := m.SetModel(context.Background(), "c", session.Model{Provider: "sandboxed", Model: "other.gguf"}); err != nil {
		t.Fatal(err)
	}
	if got := models.calls(); len(got) != 0 {
		t.Errorf("calls %v, want none", got)
	}
}

// A run in progress still uses the process: it is released once the run has
// returned, never under it.
func TestReleaseWaitsForTheRunningRun(t *testing.T) {
	models := &holdingModels{llm: llmtest.New(llmtest.Hang(ports.TextDelta{Text: "Thinking"}))}
	m, _ := holdingSetup(t, models, onSandboxed())
	done, err := m.Start(context.Background(), "c", "hello")
	if err != nil {
		t.Fatal(err)
	}
	switched := make(chan error, 1)
	go func() {
		switched <- m.SetModel(context.Background(), "c", session.Model{Provider: "lmstudio", Model: "qwen3-32b"})
	}()

	time.Sleep(100 * time.Millisecond)
	if got := models.calls(); slices.Contains(got, "release c sandboxed") {
		t.Fatalf("released while the run was going: %v", got)
	}

	m.Cancel("c")
	<-done //nolint:errcheck // channel receive of the run result; asserted elsewhere
	select {
	case err := <-switched:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the switch did not finish after the run")
	}
	if got := models.calls(); !slices.Contains(got, "release c sandboxed") {
		t.Errorf("never released: %v", got)
	}
}
