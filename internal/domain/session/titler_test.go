package session_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// titler records the conversations it is given.
type titler struct{ given []ports.Conversation }

func (recorder *titler) Title(_ context.Context, conversation ports.Conversation) {
	recorder.given = append(recorder.given, conversation)
}

func titledManager(t *testing.T, store *memStore, llm ports.LLM, recorder *titler) *session.Manager {
	t.Helper()
	manager, err := session.New(session.Deps{
		Store: store, Titler: recorder,
		Models: models{llm: llm, def: &session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return manager
}

func send(t *testing.T, manager *session.Manager, text string) error {
	t.Helper()
	done, err := manager.Start(context.Background(), "c", text)
	if err != nil {
		t.Fatal(err)
	}
	return <-done
}

func TestTheFirstFinishedTurnIsGivenToTheTitler(t *testing.T) {
	store := &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c"}}}
	recorder := &titler{}
	manager := titledManager(t, store, llmtest.New(llmtest.Text("Paris"), llmtest.Text("Lyon")), recorder)
	if err := send(t, manager, "Capital of France?"); err != nil {
		t.Fatal(err)
	}
	if len(recorder.given) != 1 || recorder.given[0].Title != "Capital of France?" || len(recorder.given[0].Messages) != 2 {
		t.Fatalf("given %+v", recorder.given)
	}
	if err := send(t, manager, "And its second city?"); err != nil {
		t.Fatal(err)
	}
	if len(recorder.given) != 1 {
		t.Fatalf("a later turn was given: %d", len(recorder.given))
	}
}

func TestAFailedFirstTurnIsNotGivenToTheTitler(t *testing.T) {
	store := &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c"}}}
	recorder := &titler{}
	failure := errcode.New(errcode.SettingsProviderUnreachable, "provider", "anthropic")
	manager := titledManager(t, store, llmtest.New(llmtest.Fail(failure, false), llmtest.Text("Paris")), recorder)
	if err := send(t, manager, "Capital of France?"); err == nil {
		t.Fatal("the turn should fail")
	}
	if err := send(t, manager, "Capital of France?"); err != nil {
		t.Fatal(err)
	}
	if len(recorder.given) != 0 {
		t.Fatalf("given %+v", recorder.given)
	}
}

func TestACancelledFirstTurnIsNotGivenToTheTitler(t *testing.T) {
	store := &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c"}}}
	recorder := &titler{}
	manager := titledManager(t, store, llmtest.New(llmtest.Hang(ports.TextDelta{Text: "Par"})), recorder)
	done, err := manager.Start(context.Background(), "c", "Capital of France?")
	if err != nil {
		t.Fatal(err)
	}
	for !manager.Running("c") {
		continue
	}
	manager.Cancel("c")
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if len(recorder.given) != 0 {
		t.Fatalf("given %+v", recorder.given)
	}
}

func TestCutTitle(t *testing.T) {
	if got := session.CutTitle("  Short  "); got != "Short" {
		t.Errorf("got %q", got)
	}
	long := strings.Repeat("word ", 20)
	if got := session.CutTitle(long); len([]rune(got)) != session.TitleLength || !strings.HasSuffix(got, "…") {
		t.Errorf("got %q", got)
	}
}
