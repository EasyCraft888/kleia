package session_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// failures lists the failure markers of a history, by code.
func failures(messages []ports.Message) []string {
	var codes []string
	for _, message := range messages {
		if part, ok := conversation.FailureOf(message); ok {
			codes = append(codes, part.Code)
		}
	}
	return codes
}

// A turn that fails after the user's message was added leaves a marker, at
// the session's clock, in the same save (ADR 0089).
func TestAFailedTurnLeavesAMarker(t *testing.T) {
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	store := &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c"}}}
	manager, err := session.New(session.Deps{
		Store:  store,
		Models: models{llm: llmtest.New(llmtest.Fail(errors.New("overloaded"), true)), def: &session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
		Now:    func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	done, err := manager.Start(context.Background(), "c", "Summarise my week")
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Fatal("the turn did not fail")
	}
	messages := store.convs["c"].Messages
	if len(messages) != 2 {
		t.Fatalf("saved %d messages, expected the user's and the marker", len(messages))
	}
	part, ok := conversation.FailureOf(messages[1])
	if !ok || part.Code != string(errcode.ModelFailed) || !messages[1].At.Equal(now) {
		t.Fatalf("last saved message %+v", messages[1])
	}
}

// Resume needs a failure marker as the last message.
func TestResumeWithoutAFailureIsRefused(t *testing.T) {
	llm := llmtest.New(llmtest.Text("never"))
	manager, store, _, _ := setup(t, llm)
	store.convs["c"] = ports.Conversation{ID: "c", Messages: []ports.Message{
		conversation.UserMessage("hello"),
		conversation.FailureMessage(ports.TurnFailurePart{Code: "model.failed"}),
		conversation.UserMessage("again"),
		{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "Hi."}}},
	}}
	if _, err := manager.Resume(context.Background(), "c"); !isCode(err, errcode.AgentNotResumable) {
		t.Fatalf("Resume = %v, expected agent.not_resumable", err)
	}
	if _, err := manager.Resume(context.Background(), "unknown"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("Resume of an unknown conversation = %v", err)
	}
	if len(llm.Requests()) != 0 {
		t.Fatal("the model was called")
	}
}

// A resume runs one at a time; until its save, the stored conversation keeps
// its marker, so an app that dies mid-retry still shows the failed turn. The
// save replaces the marker: one at most at the end.
func TestResumeKeepsTheMarkerUntilItsSave(t *testing.T) {
	manager, store, _, _ := setup(t, llmtest.New(llmtest.Hang(ports.TextDelta{Text: "Your week"})))
	store.convs["c"] = ports.Conversation{ID: "c", Messages: []ports.Message{
		conversation.UserMessage("Summarise my week"),
		conversation.FailureMessage(ports.TurnFailurePart{Code: "model.failed"}),
	}}
	done, err := manager.Resume(context.Background(), "c")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for !manager.Running("c") && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if _, err := manager.Resume(context.Background(), "c"); !isCode(err, errcode.AgentBusy) {
		t.Errorf("second resume: %v, expected agent.busy", err)
	}
	if got := failures(store.convs["c"].Messages); len(got) != 1 || got[0] != "model.failed" {
		t.Errorf("stored markers while resuming: %v", got)
	}
	manager.Cancel("c")
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("outcome %v", err)
	}
	saved := store.convs["c"].Messages
	if got := failures(saved); len(saved) != 2 || len(got) != 1 || got[0] != string(errcode.Cancelled) {
		t.Fatalf("saved %d messages, markers %v; expected the user's and a cancellation", len(saved), got)
	}
}

// A history the model cannot go on from (a final answer before the marker)
// is refused at once, and the stored conversation keeps its marker: refused,
// never repaired.
func TestResumeOfAnAnsweredTurnIsRefusedAtOnce(t *testing.T) {
	llm := llmtest.New(llmtest.Text("never"))
	manager, store, _, _ := setup(t, llm)
	stored := ports.Conversation{ID: "c", Messages: []ports.Message{
		conversation.UserMessage("hello"),
		{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "Hi."}}},
		conversation.FailureMessage(ports.TurnFailurePart{Code: "model.failed"}),
	}}
	store.convs["c"] = stored
	if _, err := manager.Resume(context.Background(), "c"); !isCode(err, errcode.AgentNotResumable) {
		t.Fatalf("Resume = %v, expected agent.not_resumable", err)
	}
	if manager.Running("c") {
		t.Error("the refused resume left the conversation running")
	}
	if got := failures(store.convs["c"].Messages); len(store.convs["c"].Messages) != 3 || len(got) != 1 || got[0] != "model.failed" {
		t.Errorf("stored %d messages, markers %v", len(store.convs["c"].Messages), got)
	}
	if len(llm.Requests()) != 0 {
		t.Fatal("the model was called")
	}
}

// blockingStore holds Load until released: a request still loading the
// conversation.
type blockingStore struct {
	*memStore
	loading chan struct{}
	release chan struct{}
}

func (store *blockingStore) Load(ctx context.Context, id ports.ConversationID) (ports.Conversation, error) {
	store.loading <- struct{}{}
	<-store.release
	return store.memStore.Load(ctx, id)
}

// The slot is taken before the conversation is loaded: a request loading it
// makes another one busy, so a stale copy never overwrites a save.
func TestASecondRequestIsBusyWhileTheFirstLoads(t *testing.T) {
	store := &blockingStore{
		memStore: &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c", Messages: []ports.Message{
			conversation.UserMessage("Summarise my week"),
			conversation.FailureMessage(ports.TurnFailurePart{Code: "model.failed"}),
		}}}},
		loading: make(chan struct{}),
		release: make(chan struct{}),
	}
	manager, err := session.New(session.Deps{
		Store:  store,
		Models: models{llm: llmtest.New(llmtest.Text("Your week")), def: &session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		done <-chan error
		err  error
	}
	resumed := make(chan outcome, 1)
	go func() {
		done, err := manager.Resume(context.Background(), "c")
		resumed <- outcome{done, err}
	}()
	<-store.loading
	if _, err := manager.Start(context.Background(), "c", "again"); !isCode(err, errcode.AgentBusy) {
		t.Errorf("Start while the resume loads = %v, expected agent.busy", err)
	}
	close(store.release)
	result := <-resumed
	if result.err != nil {
		t.Fatal(result.err)
	}
	if err := <-result.done; err != nil {
		t.Fatal(err)
	}
	if manager.Running("c") {
		t.Error("the conversation is still running")
	}
}
