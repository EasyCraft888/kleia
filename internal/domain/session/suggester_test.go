package session_test

import (
	"context"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// suggester records the conversations it is given.
type suggester struct{ given []ports.Conversation }

func (recorder *suggester) Suggest(_ context.Context, conversation ports.Conversation) {
	recorder.given = append(recorder.given, conversation)
}

func suggestingManager(t *testing.T, store *memStore, llm ports.LLM, recorder *suggester) *session.Manager {
	t.Helper()
	manager, err := session.New(session.Deps{
		Store: store, Suggester: recorder,
		Models: models{llm: llm, def: &session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return manager
}

func TestEveryFinishedTurnIsGivenToTheSuggester(t *testing.T) {
	store := &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c"}}}
	recorder := &suggester{}
	manager := suggestingManager(t, store, llmtest.New(llmtest.Text("Paris"), llmtest.Text("Lyon")), recorder)
	if err := send(t, manager, "Capital of France?"); err != nil {
		t.Fatal(err)
	}
	if err := send(t, manager, "And its second city?"); err != nil {
		t.Fatal(err)
	}
	if len(recorder.given) != 2 || len(recorder.given[1].Messages) != 4 {
		t.Fatalf("given %+v", recorder.given)
	}
}

func TestAFailedTurnIsNotGivenToTheSuggester(t *testing.T) {
	store := &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c"}}}
	recorder := &suggester{}
	failure := errcode.New(errcode.SettingsProviderUnreachable, "provider", "anthropic")
	manager := suggestingManager(t, store, llmtest.New(llmtest.Fail(failure, false)), recorder)
	if err := send(t, manager, "Capital of France?"); err == nil {
		t.Fatal("the turn should fail")
	}
	if len(recorder.given) != 0 {
		t.Fatalf("given %+v", recorder.given)
	}
}

func TestACancelledTurnIsNotGivenToTheSuggester(t *testing.T) {
	store := &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c"}}}
	recorder := &suggester{}
	manager := suggestingManager(t, store, llmtest.New(llmtest.Hang(ports.TextDelta{Text: "Par"})), recorder)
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

func TestAResumedTurnThatFinishesIsGivenToTheSuggester(t *testing.T) {
	store := &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c", Messages: []ports.Message{
		conversation.UserMessage("Summarise my week"),
		conversation.FailureMessage(ports.TurnFailurePart{Code: "model.failed"}),
	}}}}
	recorder := &suggester{}
	manager := suggestingManager(t, store, llmtest.New(llmtest.Text("Your week was busy.")), recorder)
	done, err := manager.Resume(context.Background(), "c")
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(recorder.given) != 1 {
		t.Fatalf("given %+v", recorder.given)
	}
}
