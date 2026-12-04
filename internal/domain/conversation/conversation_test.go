package conversation_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/ports"
)

// The late result of a call joins its usage and replaces its data, on the
// latest result of that call only.
func TestSetLateResult(t *testing.T) {
	first := ports.MessageUsage{Provider: "anthropic", Model: "claude", InputTokens: 1}
	late := ports.MessageUsage{Provider: "openai", Model: "gpt", InputTokens: 2}
	c := &ports.Conversation{Messages: []ports.Message{
		conversation.ToolMessage([]ports.ToolResultPart{{CallID: "other", Content: "x"}}),
		conversation.ToolMessage([]ports.ToolResultPart{
			{CallID: "d1", Content: "sub-agent r started", Data: json.RawMessage(`{"state":"running"}`), Usage: []ports.MessageUsage{first}},
		}),
	}}
	ok := conversation.SetLateResult(c, "d1", ports.LateResult{
		Usage: []ports.MessageUsage{late}, Data: json.RawMessage(`{"state":"done"}`),
	})
	if !ok {
		t.Fatal("the result was not found")
	}
	got := c.Messages[1].Parts[0].(ports.ToolResultPart)
	if string(got.Data) != `{"state":"done"}` || len(got.Usage) != 2 || got.Usage[0] != first || got.Usage[1] != late {
		t.Fatalf("result %+v", got)
	}
	if got.Content != "sub-agent r started" {
		t.Fatalf("content changed: %q", got.Content)
	}
	if other := c.Messages[0].Parts[0].(ports.ToolResultPart); other.Data != nil || other.Usage != nil {
		t.Fatalf("another result changed: %+v", other)
	}
}

// Without data, the result keeps its own; an unknown call changes nothing.
func TestSetLateResultKeepsDataAndReportsUnknownCalls(t *testing.T) {
	c := &ports.Conversation{Messages: []ports.Message{
		conversation.ToolMessage([]ports.ToolResultPart{{CallID: "d1", Data: json.RawMessage(`{"state":"running"}`)}}),
	}}
	if !conversation.SetLateResult(c, "d1", ports.LateResult{}) {
		t.Fatal("the result was not found")
	}
	if got := c.Messages[0].Parts[0].(ports.ToolResultPart); string(got.Data) != `{"state":"running"}` {
		t.Fatalf("data %s", got.Data)
	}
	if conversation.SetLateResult(c, "nope", ports.LateResult{Data: json.RawMessage(`{}`)}) {
		t.Fatal("an unknown call was found")
	}
}

// A failure marker is a message of its own, read back by FailureOf, left out
// of what the model reads and dropped only at the end of the history.
func TestFailureMarker(t *testing.T) {
	part := ports.TurnFailurePart{Code: "agent.turn_limit", Params: map[string]string{"max": "20"}}
	marker := conversation.FailureMessage(part)
	if marker.Role != ports.RoleAssistant || marker.Origin != ports.OriginModel {
		t.Fatalf("marker %+v", marker)
	}
	if got, ok := conversation.FailureOf(marker); !ok || got.Code != part.Code || got.Params["max"] != "20" {
		t.Fatalf("FailureOf(marker) = %+v, %v", got, ok)
	}
	question := conversation.UserMessage("hello")
	mixed := ports.Message{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TextPart{Text: "x"}, part}}
	for _, message := range []ports.Message{question, mixed, {Role: ports.RoleAssistant}} {
		if _, ok := conversation.FailureOf(message); ok {
			t.Errorf("FailureOf(%+v) is a marker", message)
		}
	}

	messages := []ports.Message{question, marker, question, marker}
	if kept := conversation.ForModel(messages); len(kept) != 2 || kept[0].Role != ports.RoleUser || kept[1].Role != ports.RoleUser {
		t.Fatalf("ForModel kept %+v", kept)
	}
	if len(messages) != 4 {
		t.Fatal("ForModel modified the history")
	}

	history := &ports.Conversation{Messages: messages}
	if !conversation.DropFailure(history) || len(history.Messages) != 3 {
		t.Fatalf("the last marker was not dropped: %d messages", len(history.Messages))
	}
	if conversation.DropFailure(history) || len(history.Messages) != 3 {
		t.Fatal("an older marker followed by a message was dropped")
	}
	if conversation.DropFailure(&ports.Conversation{}) {
		t.Fatal("an empty history dropped a marker")
	}
}

// A failure part inside another message is stripped too: no request carries
// one, and a message left without parts is dropped.
func TestForModelStripsFailureParts(t *testing.T) {
	failure := ports.TurnFailurePart{Code: "model.failed"}
	mixed := ports.Message{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TextPart{Text: "Hi."}, failure}}
	twice := ports.Message{Role: ports.RoleAssistant, Parts: []ports.Part{failure, failure}}
	messages := []ports.Message{conversation.UserMessage("hello"), mixed, twice}
	kept := conversation.ForModel(messages)
	if len(kept) != 2 || len(kept[1].Parts) != 1 || conversation.Text(kept[1]) != "Hi." {
		t.Fatalf("ForModel kept %+v", kept)
	}
	if len(mixed.Parts) != 2 || len(messages[1].Parts) != 2 {
		t.Fatal("ForModel modified the history")
	}
}

// Resumable: the last message the model reads waits for its answer.
func TestResumable(t *testing.T) {
	question := conversation.UserMessage("hello")
	answer := ports.Message{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TextPart{Text: "Hi."}}}
	results := conversation.ToolMessage([]ports.ToolResultPart{{CallID: "1"}})
	marker := conversation.FailureMessage(ports.TurnFailurePart{Code: "model.failed"})
	cases := []struct {
		name     string
		messages []ports.Message
		want     bool
	}{
		{"empty", nil, false},
		{"a question", []ports.Message{question}, true},
		{"tool results", []ports.Message{question, results}, true},
		{"an answer", []ports.Message{question, answer}, false},
		{"an answer, then a marker", []ports.Message{question, answer, marker}, false},
		{"a question, then a marker", []ports.Message{question, marker}, true},
	}
	for _, test := range cases {
		if got := conversation.Resumable(ports.Conversation{Messages: test.messages}); got != test.want {
			t.Errorf("%s: Resumable = %v", test.name, got)
		}
	}
}

// Rewind cuts the history before a message the user wrote and returns the
// parts of that message other than its text.
func TestRewindCutsBeforeTheUserMessage(t *testing.T) {
	attachment := ports.AttachmentPart{ID: "blob", Name: "notes.md", Kind: ports.AttachmentText}
	history := &ports.Conversation{Messages: []ports.Message{
		conversation.UserMessage("first"),
		{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "answer"}}},
		conversation.UserMessage("second", attachment),
		{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "later"}}},
	}}
	kept, ok := conversation.Rewind(history, 2)
	if !ok {
		t.Fatal("the user's message was refused")
	}
	if len(kept) != 1 || !reflect.DeepEqual(kept[0], attachment) {
		t.Fatalf("kept parts %+v, expected the attachment only", kept)
	}
	if len(history.Messages) != 2 || conversation.Text(history.Messages[1]) != "answer" {
		t.Fatalf("history %+v, expected the two first messages", history.Messages)
	}
	// Clipped: an appended message does not overwrite a cut one.
	if cap(history.Messages) != 2 {
		t.Fatalf("capacity %d, expected the cut history clipped", cap(history.Messages))
	}
}

// A summary covering only messages before the cut is kept; one covering the
// edited message or a later one is dropped.
func TestRewindDropsASummaryPastTheCut(t *testing.T) {
	for _, test := range []struct {
		covers int
		kept   bool
	}{{covers: 2, kept: true}, {covers: 3, kept: false}, {covers: 1, kept: true}} {
		history := &ports.Conversation{Summary: &ports.Summary{Text: "summary", Covers: test.covers}}
		for range 4 {
			history.Messages = append(history.Messages, conversation.UserMessage("message"))
		}
		if _, ok := conversation.Rewind(history, 2); !ok {
			t.Fatal("the user's message was refused")
		}
		if (history.Summary != nil) != test.kept {
			t.Fatalf("summary covering %d: %+v, kept expected %v", test.covers, history.Summary, test.kept)
		}
	}
}

// Rewind refuses a position that names no message the user wrote, and leaves
// the history untouched.
func TestRewindRefusesAnotherMessage(t *testing.T) {
	messages := []ports.Message{
		conversation.UserMessage("question"),
		{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "answer"}}},
		conversation.ToolMessage([]ports.ToolResultPart{{CallID: "c1", Content: "result"}}),
		{Role: ports.RoleUser, Origin: ports.OriginExternal, Parts: []ports.Part{ports.TextPart{Text: "external"}}},
	}
	for _, index := range []int{-1, 1, 2, 3, 4} {
		history := &ports.Conversation{Messages: slices.Clone(messages), Summary: &ports.Summary{Covers: 1}}
		if kept, ok := conversation.Rewind(history, index); ok || kept != nil {
			t.Fatalf("position %d accepted, kept %+v", index, kept)
		}
		if len(history.Messages) != len(messages) || history.Summary == nil {
			t.Fatalf("position %d: the history changed: %+v", index, history)
		}
	}
}

// forkHistory is a history of four turns: a final answer, an answer that
// called a tool and then answered, an answer that stopped on a tool call,
// and a failed one.
func forkHistory() []ports.Message {
	answer := func(text string, parts ...ports.Part) ports.Message {
		if text != "" {
			parts = append([]ports.Part{ports.TextPart{Text: text}}, parts...)
		}
		return ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: parts}
	}
	call := ports.ToolCallPart{ID: "call", Name: "calendar.list"}
	result := conversation.ToolMessage([]ports.ToolResultPart{{CallID: "call", Content: "3 events"}})
	return []ports.Message{
		conversation.UserMessage("Plan a trip"),       // 0
		answer("Lisbon."),                             // 1: final answer
		conversation.UserMessage("Check my calendar"), // 2
		answer("", call),                              // 3: opens a turn that answers at 5
		result,                                        // 4
		answer("Free on Monday."),                     // 5
		conversation.UserMessage("Book it"),           // 6
		answer("Let me look.", call),                  // 7: stops on a tool call
		result,                                        // 8
		conversation.UserMessage("And then"),          // 9
		answer("   "),                                 // 10: no text
		conversation.UserMessage("Again"),             // 11
		conversation.FailureMessage(ports.TurnFailurePart{Code: "provider.unavailable"}), // 12
	}
}

// Only a turn opening on an assistant message and ending on a final answer
// can be forked from; the end is the turn's last message.
func TestForkEnd(t *testing.T) {
	messages := forkHistory()
	cases := []struct {
		name  string
		index int
		end   int
		ok    bool
	}{
		{"a final answer", 1, 1, true},
		{"an answer after a tool call, from the turn's start", 3, 5, true},
		{"inside a turn, not its start", 5, 0, false},
		{"a tool result", 4, 0, false},
		{"a message of the user", 0, 0, false},
		{"another message of the user", 6, 0, false},
		{"a turn ending on a tool call", 7, 0, false},
		{"an answer without text", 10, 0, false},
		{"a failed turn", 12, 0, false},
		{"before the history", -1, 0, false},
		{"past the history", len(messages), 0, false},
	}
	for _, testCase := range cases {
		end, ok := conversation.ForkEnd(messages, testCase.index)
		if ok != testCase.ok || end != testCase.end {
			t.Errorf("%s: ForkEnd(%d) = %d, %v, expected %d, %v", testCase.name, testCase.index, end, ok, testCase.end, testCase.ok)
		}
	}
	if _, ok := conversation.ForkEnd(nil, 0); ok {
		t.Error("an empty history has no answer to fork from")
	}
}

// The copy holds the messages up to the end of the turn, under its own id
// and title, keeps the model, the incognito flag and the contamination,
// and never shares its history with the source.
func TestForkCopiesUpToTheAnswer(t *testing.T) {
	created := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	now := created.Add(time.Hour)
	source := ports.Conversation{
		ID: "c1", Title: "Trip", Messages: forkHistory(), Contaminated: true, Incognito: true,
		Provider: "anthropic", Model: "claude", CreatedAt: created, UpdatedAt: created,
	}
	copied, ok := conversation.Fork(source, 3, "c2", "Trip (fork)", now)
	if !ok {
		t.Fatal("the fork was refused")
	}
	want := ports.Conversation{
		ID: "c2", Title: "Trip (fork)", Messages: source.Messages[:6], Contaminated: true, Incognito: true,
		Provider: "anthropic", Model: "claude", CreatedAt: now, UpdatedAt: now,
	}
	if !reflect.DeepEqual(copied, want) {
		t.Fatalf("copy = %+v\nexpected %+v", copied, want)
	}
	copied.Messages[0] = conversation.UserMessage("changed")
	_ = append(copied.Messages, conversation.UserMessage("next"))
	if conversation.Text(source.Messages[0]) != "Plan a trip" || conversation.Text(source.Messages[6]) != "Book it" {
		t.Fatal("the copy shares its history with the source")
	}
	if _, ok := conversation.Fork(source, 0, "c3", "x", now); ok {
		t.Fatal("a message of the user cannot be forked from")
	}
}

// A contaminated source gives a contaminated copy even when the fork point
// is before the external content.
func TestForkKeepsTheContamination(t *testing.T) {
	source := ports.Conversation{Messages: forkHistory(), Contaminated: true}
	copied, ok := conversation.Fork(source, 1, "c2", "x", time.Time{})
	if !ok || !copied.Contaminated {
		t.Fatalf("copy contaminated = %v, ok = %v", copied.Contaminated, ok)
	}
}

// The summary is kept when it covers no message past the fork point, as a
// copy of its own; dropped otherwise.
func TestForkSummaryBoundary(t *testing.T) {
	for _, testCase := range []struct {
		covers int
		kept   bool
	}{{2, true}, {6, true}, {7, false}} {
		source := ports.Conversation{Messages: forkHistory(), Summary: &ports.Summary{Text: "s", Covers: testCase.covers}}
		copied, _ := conversation.Fork(source, 3, "c2", "x", time.Time{})
		if (copied.Summary != nil) != testCase.kept {
			t.Errorf("covers %d: summary kept = %v, expected %v", testCase.covers, copied.Summary != nil, testCase.kept)
		}
		if copied.Summary != nil && copied.Summary == source.Summary {
			t.Errorf("covers %d: the copy shares the source's summary", testCase.covers)
		}
	}
}
