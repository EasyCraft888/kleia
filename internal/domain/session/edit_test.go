package session_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// editFixture is a Manager over a stored conversation, counting the Changed
// calls.
type editFixture struct {
	manager *session.Manager
	store   *memStore
	usage   *usage
	changed *atomic.Int32
}

// editSetup stores the history as conversation "c" and returns a Manager on
// the llm; deps completes the dependencies (blobs, limits).
func editSetup(t *testing.T, llm ports.LLM, history ports.Conversation, deps func(*session.Deps)) editFixture {
	t.Helper()
	history.ID = "c"
	fixture := editFixture{
		store:   &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": history}},
		usage:   &usage{},
		changed: &atomic.Int32{},
	}
	dependencies := session.Deps{
		Store: fixture.store, Usage: fixture.usage,
		Models:  models{llm: llm, def: &session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
		Changed: func(ports.ConversationID) { fixture.changed.Add(1) },
	}
	if deps != nil {
		deps(&dependencies)
	}
	manager, err := session.New(dependencies)
	if err != nil {
		t.Fatal(err)
	}
	fixture.manager = manager
	return fixture
}

func answer(text string) ports.Message {
	return ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: text}}}
}

// texts describes the messages as role: text.
func texts(messages []ports.Message) []string {
	out := make([]string, 0, len(messages))
	for _, message := range messages {
		out = append(out, string(message.Role)+": "+conversation.Text(message))
	}
	return out
}

func twoExchanges() ports.Conversation {
	return ports.Conversation{Title: "Summarise my week", Messages: []ports.Message{
		conversation.UserMessage("Summarise my week"), answer("Your week is busy."),
		conversation.UserMessage("How many meetings?"), answer("You have 3 meetings."),
	}}
}

// wait returns the outcome of a started edit.
func wait(t *testing.T, done <-chan error, err error) error {
	t.Helper()
	if err != nil {
		t.Fatalf("the edit was refused: %v", err)
	}
	return <-done
}

// The edited message replaces the stored one and everything after it; the
// model reads the history up to it, the title stays.
func TestEditReplacesTheMessageAndRunsAgain(t *testing.T) {
	llm := llmtest.New(llmtest.Text("Your month is calm."))
	fixture := editSetup(t, llm, twoExchanges(), nil)
	done, err := fixture.manager.Edit(context.Background(), "c", 2, "How many calls?")
	if err := wait(t, done, err); err != nil {
		t.Fatal(err)
	}
	saved := fixture.store.convs["c"]
	want := []string{"user: Summarise my week", "assistant: Your week is busy.", "user: How many calls?", "assistant: Your month is calm."}
	if got := texts(saved.Messages); !reflect.DeepEqual(got, want) {
		t.Fatalf("saved %v", got)
	}
	if saved.Title != "Summarise my week" {
		t.Errorf("title %q", saved.Title)
	}
	request, _ := llm.LastRequest()
	if got := texts(request.Messages); !reflect.DeepEqual(got, want[:3]) {
		t.Errorf("request %v", got)
	}
	if len(fixture.usage.recorded) != 1 || fixture.changed.Load() != 1 {
		t.Errorf("recorded %d calls, changed %d times", len(fixture.usage.recorded), fixture.changed.Load())
	}
}

// One request at a time: an edit while a request runs is agent.busy, and the
// stored conversation is untouched.
func TestEditWhileRunningIsBusy(t *testing.T) {
	fixture := editSetup(t, llmtest.New(llmtest.Hang(ports.TextDelta{Text: "…"})), twoExchanges(), nil)
	done, err := fixture.manager.Start(context.Background(), "c", "Write a novel")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.manager.Edit(context.Background(), "c", 0, "Hi"); !isCode(err, errcode.AgentBusy) {
		t.Errorf("Edit while running = %v, expected agent.busy", err)
	}
	fixture.manager.Cancel("c")
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("outcome %v", err)
	}
	if got := texts(fixture.store.convs["c"].Messages); len(got) != 6 || got[0] != "user: Summarise my week" {
		t.Errorf("saved %v", got)
	}
}

// A position that names no message the user wrote, or a blank text with no
// attachment, is command.invalid_arguments; a conversation without a model
// model.not_configured. The slot is given back and the model is not called.
func TestEditRefusals(t *testing.T) {
	llm := llmtest.New(llmtest.Text("never"))
	fixture := editSetup(t, llm, twoExchanges(), nil)
	for _, test := range []struct {
		index int
		text  string
	}{{index: 1, text: "Goodbye."}, {index: -1, text: "Hi"}, {index: 4, text: "Hi"}, {index: 0, text: "  \n"}} {
		if _, err := fixture.manager.Edit(context.Background(), "c", test.index, test.text); !isCode(err, errcode.CommandInvalidArguments) {
			t.Errorf("Edit(%d, %q) = %v, expected command.invalid_arguments", test.index, test.text, err)
		}
		if fixture.manager.Running("c") {
			t.Fatalf("Edit(%d) left the conversation running", test.index)
		}
	}
	if _, err := fixture.manager.Edit(context.Background(), "unknown", 0, "Hi"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Errorf("Edit of an unknown conversation = %v", err)
	}
	unconfigured := editSetup(t, llm, twoExchanges(), func(deps *session.Deps) { deps.Models = models{} })
	if _, err := unconfigured.manager.Edit(context.Background(), "c", 0, "Hi"); !isCode(err, errcode.ModelNotConfigured) {
		t.Errorf("Edit without a model = %v, expected model.not_configured", err)
	}
	if unconfigured.manager.Running("c") {
		t.Error("the refused edit left the conversation running")
	}
	if len(llm.Requests()) != 0 {
		t.Error("the model was called")
	}
	if got := texts(fixture.store.convs["c"].Messages); len(got) != 4 {
		t.Errorf("saved %v", got)
	}
}

// An edited message the agent refuses (an image the model cannot read)
// saves nothing: the history stays as stored, and Changed still tells the
// interface the request ended.
func TestARefusedEditLeavesTheStoreUnchanged(t *testing.T) {
	llm := llmtest.New(llmtest.Text("never")).WithCapabilities(ports.Capabilities{Tools: true, ContextWindow: 200_000})
	image := ports.AttachmentPart{ID: "p", Name: "cat.png", MediaType: "image/png", Size: 3, Kind: ports.AttachmentImage}
	stored := ports.Conversation{Messages: []ports.Message{conversation.UserMessage("Look", image), answer("A cat.")}}
	fixture := editSetup(t, llm, stored, func(deps *session.Deps) { deps.Blobs = blobs{"p": tinyPNG(t)} })
	before := fixture.store.convs["c"]
	done, err := fixture.manager.Edit(context.Background(), "c", 0, "Look again")
	if err := wait(t, done, err); err == nil {
		t.Fatal("the edit was accepted")
	}
	if !reflect.DeepEqual(fixture.store.convs["c"], before) {
		t.Errorf("stored %+v, expected %+v", fixture.store.convs["c"], before)
	}
	if fixture.changed.Load() != 1 || fixture.manager.Running("c") || len(llm.Requests()) != 0 {
		t.Errorf("changed %d, running %v, %d requests", fixture.changed.Load(), fixture.manager.Running("c"), len(llm.Requests()))
	}
}

// An edited turn that fails leaves its marker, like a sent one (ADR 0089);
// the marker of the cut turn goes with the rest.
func TestAFailedEditedTurnLeavesAMarker(t *testing.T) {
	stored := ports.Conversation{Messages: []ports.Message{
		conversation.UserMessage("Summarise my week"),
		conversation.FailureMessage(ports.TurnFailurePart{Code: "model.timeout"}),
	}}
	fixture := editSetup(t, llmtest.New(llmtest.Fail(errors.New("overloaded"), true)), stored, nil)
	done, err := fixture.manager.Edit(context.Background(), "c", 0, "Summarise my month")
	if err := wait(t, done, err); err == nil {
		t.Fatal("the turn did not fail")
	}
	saved := fixture.store.convs["c"].Messages
	if got := failures(saved); len(saved) != 2 || len(got) != 1 || got[0] != string(errcode.ModelFailed) {
		t.Fatalf("saved %v, markers %v", texts(saved), got)
	}
	if conversation.Text(saved[0]) != "Summarise my month" {
		t.Errorf("user message %q", conversation.Text(saved[0]))
	}
}

// Contamination never decreases: cutting the content that brought it keeps
// the conversation contaminated.
func TestEditKeepsTheConversationContaminated(t *testing.T) {
	stored := twoExchanges()
	stored.Contaminated = true
	fixture := editSetup(t, llmtest.New(llmtest.Text("Calm.")), stored, nil)
	done, err := fixture.manager.Edit(context.Background(), "c", 0, "Summarise my month")
	if err := wait(t, done, err); err != nil {
		t.Fatal(err)
	}
	if !fixture.store.convs["c"].Contaminated {
		t.Error("the conversation is no longer contaminated")
	}
}

// A summary covering a cut message is dropped, and the drop is saved; one
// covering only earlier messages stays.
func TestEditDropsASummaryPastTheCut(t *testing.T) {
	for _, test := range []struct {
		covers int
		kept   bool
	}{{covers: 2, kept: true}, {covers: 3, kept: false}} {
		stored := twoExchanges()
		stored.Summary = &ports.Summary{Text: "The user asked about the week.", Covers: test.covers, CreatedAt: time.Now()}
		fixture := editSetup(t, llmtest.New(llmtest.Text("Two.")), stored, nil)
		done, err := fixture.manager.Edit(context.Background(), "c", 2, "How many calls?")
		if err := wait(t, done, err); err != nil {
			t.Fatal(err)
		}
		if saved := fixture.store.convs["c"].Summary; (saved != nil) != test.kept {
			t.Errorf("summary covering %d: saved %+v, kept expected %v", test.covers, saved, test.kept)
		}
	}
}

// Only the text changes: the attachments of the message are sent again as
// stored, and the model reads them.
func TestEditKeepsTheAttachments(t *testing.T) {
	llm := llmtest.New(llmtest.Text("A dog."))
	image := ports.AttachmentPart{ID: "p", Name: "cat.png", MediaType: "image/png", Size: 3, Kind: ports.AttachmentImage}
	stored := ports.Conversation{Messages: []ports.Message{conversation.UserMessage("Look", image), answer("A cat.")}}
	fixture := editSetup(t, llm, stored, func(deps *session.Deps) { deps.Blobs = blobs{"p": tinyPNG(t)} })
	done, err := fixture.manager.Edit(context.Background(), "c", 0, "")
	if err := wait(t, done, err); err != nil {
		t.Fatal(err)
	}
	parts := fixture.store.convs["c"].Messages[0].Parts
	if len(parts) != 1 || !reflect.DeepEqual(parts[0], image) {
		t.Errorf("saved parts %+v, expected the attachment only", parts)
	}
	request, _ := llm.LastRequest()
	if _, ok := request.Messages[0].Parts[len(request.Messages[0].Parts)-1].(ports.ImagePart); !ok {
		t.Errorf("request %+v, expected the image", request.Messages[0].Parts)
	}
}

// A text attachment over the budget, sent with its head, is settled again
// as it was: the edit is not refused for a choice already made.
func TestEditSettlesAStoredTextOverTheBudgetAgain(t *testing.T) {
	llm := llmtest.New(llmtest.Text("A log."))
	content := []byte(strings.Repeat("line\n", 100))
	log := ports.AttachmentPart{
		ID: "l", Name: "a.log", MediaType: "text/plain; charset=utf-8", Kind: ports.AttachmentText,
		Lines: 100, TextBytes: int64(len(content)), Derived: &ports.AttachmentDerived{Mode: ports.DerivedTruncated, Lines: 20},
	}
	stored := ports.Conversation{Messages: []ports.Message{conversation.UserMessage("Read", log), answer("A log.")}}
	fixture := editSetup(t, llm, stored, func(deps *session.Deps) {
		deps.Blobs = blobs{"l": content}
		deps.Limits = func() ports.AttachmentLimits { return ports.AttachmentLimits{MaxTextBytes: 100} }
	})
	done, err := fixture.manager.Edit(context.Background(), "c", 0, "Read it again")
	if err := wait(t, done, err); err != nil {
		t.Fatal(err)
	}
	parts := fixture.store.convs["c"].Messages[0].Parts
	if len(parts) != 2 || !reflect.DeepEqual(parts[1], log) {
		t.Errorf("saved parts %+v, expected the text and the attachment as stored", parts)
	}
	request, _ := llm.LastRequest()
	if !strings.Contains(conversation.Text(request.Messages[0]), "truncated") {
		t.Errorf("request %q, expected the head of the log", conversation.Text(request.Messages[0]))
	}
}

// A kept text attachment over the budget of the current model, with no
// choice made, is refused at once, as a new message's: the refusal comes
// back from Edit, the slot is given back, the model is not called and the
// conversation stays as stored.
func TestEditRefusesAKeptTextOverTheBudgetAtOnce(t *testing.T) {
	llm := llmtest.New(llmtest.Text("never"))
	log := ports.AttachmentPart{ID: "l", Name: "a.log", MediaType: "text/plain; charset=utf-8", Kind: ports.AttachmentText}
	stored := ports.Conversation{Messages: []ports.Message{conversation.UserMessage("Read", log), answer("A log.")}}
	fixture := editSetup(t, llm, stored, func(deps *session.Deps) {
		deps.Blobs = blobs{"l": []byte(strings.Repeat("line\n", 100))}
		deps.Limits = func() ports.AttachmentLimits { return ports.AttachmentLimits{MaxTextBytes: 100} }
	})
	before := fixture.store.convs["c"]
	if _, err := fixture.manager.Edit(context.Background(), "c", 0, "Read it again"); !isCode(err, errcode.AttachmentOverBudget) {
		t.Fatalf("Edit = %v, expected attachment.over_budget", err)
	}
	if fixture.manager.Running("c") || len(llm.Requests()) != 0 {
		t.Errorf("running %v, %d requests", fixture.manager.Running("c"), len(llm.Requests()))
	}
	if !reflect.DeepEqual(fixture.store.convs["c"], before) {
		t.Errorf("stored %+v, expected %+v", fixture.store.convs["c"], before)
	}
}
