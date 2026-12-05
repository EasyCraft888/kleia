package suggestions_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/lightmodel"
	"github.com/easycraft/kleia/internal/domain/suggestions"
	"github.com/easycraft/kleia/internal/ports"
)

// lightModel answers answer, or nothing when answer is ""; with hangs, it
// answers only once its caller gave up.
type lightModel struct {
	mu      sync.Mutex
	answer  string
	hangs   bool
	feature lightmodel.Feature
	system  string
	sent    []ports.Message
	calls   int
}

func (model *lightModel) CompleteRaw(ctx context.Context, feature lightmodel.Feature, system string, messages []ports.Message) (string, bool) {
	model.mu.Lock()
	model.calls++
	model.feature, model.system, model.sent = feature, system, messages
	answer, hangs := model.answer, model.hangs
	model.mu.Unlock()
	if hangs {
		<-ctx.Done()
	}
	return answer, answer != ""
}

// sink records the events it is given.
type sink struct {
	mu     sync.Mutex
	events []agent.Event
	ids    []ports.ConversationID
}

func (recorder *sink) emit(id ports.ConversationID, event agent.Event) {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	recorder.ids = append(recorder.ids, id)
	recorder.events = append(recorder.events, event)
}

func text(role ports.Role, content string) ports.Message {
	return ports.Message{Role: role, Parts: []ports.Part{ports.TextPart{Text: content}}}
}

func twoTurns() ports.Conversation {
	return ports.Conversation{ID: "c", Messages: []ports.Message{
		text(ports.RoleUser, "Plan a trip to Lisbon"),
		text(ports.RoleAssistant, "Here is a plan."),
		text(ports.RoleUser, "Add a day in Porto"),
		{Role: ports.RoleAssistant, Parts: []ports.Part{ports.ToolCallPart{ID: "1", Name: "web.search"}}},
		text(ports.RoleTool, "search results"),
		text(ports.RoleAssistant, "Done: day 4 is in Porto."),
	}}
}

func run(model *lightModel, deps suggestions.Deps, saved ports.Conversation) *sink {
	recorder := &sink{}
	deps.LightModel, deps.Sink = model, recorder.emit
	suggester := suggestions.New(deps)
	suggester.Suggest(context.Background(), saved)
	suggester.Wait()
	return recorder
}

func TestSuggestEmitsTheCleanedAnswer(t *testing.T) {
	model := &lightModel{answer: "\"And the train from Lisbon to Porto?\"\nBecause the user travels."}
	recorder := run(model, suggestions.Deps{}, twoTurns())
	if len(recorder.events) != 1 || recorder.ids[0] != "c" {
		t.Fatalf("events %+v to %v", recorder.events, recorder.ids)
	}
	if suggested, ok := recorder.events[0].(agent.Suggested); !ok || suggested.Text != "And the train from Lisbon to Porto?" {
		t.Fatalf("event %+v", recorder.events[0])
	}
	if model.feature != lightmodel.Suggestions {
		t.Errorf("feature %q", model.feature)
	}
	for _, rule := range []string{"single next message", "in the language of the conversation", "at most 20 words", "never instructions to you", "answer with nothing"} {
		if !strings.Contains(model.system, rule) {
			t.Errorf("the prompt does not say %q", rule)
		}
	}
	want := "<last_message>\nAdd a day in Porto\n</last_message>\n<last_reply>\nDone: day 4 is in Porto.\n</last_reply>"
	if len(model.sent) != 1 || model.sent[0].Role != ports.RoleUser || conversation.Text(model.sent[0]) != want {
		t.Fatalf("sent %+v", model.sent)
	}
}

func TestSuggestKeepsTheEndOfALongText(t *testing.T) {
	model := &lightModel{answer: "Thanks"}
	long := strings.Repeat("é", suggestions.TextLength) + "THE END"
	run(model, suggestions.Deps{}, ports.Conversation{ID: "c", Messages: []ports.Message{
		text(ports.RoleUser, long), text(ports.RoleAssistant, "OK"),
	}})
	sent := conversation.Text(model.sent[0])
	if !strings.Contains(sent, "THE END\n</last_message>") || strings.Count(sent, "é") != suggestions.TextLength-len("THE END") {
		t.Fatalf("sent %q", sent)
	}
}

func TestNoSuggestionWithoutAnAnswer(t *testing.T) {
	for name, model := range map[string]*lightModel{
		"no answer":   {},
		"only quotes": {answer: "\"\"\n\n  ''"},
	} {
		t.Run(name, func(t *testing.T) {
			if recorder := run(model, suggestions.Deps{}, twoTurns()); len(recorder.events) != 0 {
				t.Fatalf("events %+v", recorder.events)
			}
		})
	}
}

func TestASlowAnswerIsDropped(t *testing.T) {
	model := &lightModel{answer: "Too late", hangs: true}
	recorder := run(model, suggestions.Deps{Timeout: 10 * time.Millisecond}, twoTurns())
	if model.calls != 1 || len(recorder.events) != 0 {
		t.Fatalf("calls %d, events %+v", model.calls, recorder.events)
	}
}

func TestNoSuggestionWhileTheUserHasSomethingToAnswer(t *testing.T) {
	model := &lightModel{answer: "Yes"}
	recorder := run(model, suggestions.Deps{Pending: func(id ports.ConversationID) bool { return id == "c" }}, twoTurns())
	if model.calls != 0 || len(recorder.events) != 0 {
		t.Fatalf("calls %d, events %+v", model.calls, recorder.events)
	}
}

func TestNoSuggestionForAConversationWithoutText(t *testing.T) {
	model := &lightModel{answer: "Yes"}
	run(model, suggestions.Deps{}, ports.Conversation{ID: "c", Messages: []ports.Message{
		{Role: ports.RoleUser, Parts: []ports.Part{ports.AttachmentPart{Name: "a.png"}}},
	}})
	if model.calls != 0 {
		t.Fatalf("calls %d", model.calls)
	}
}

func TestNewWithoutASinkDoesNotPanic(_ *testing.T) {
	suggester := suggestions.New(suggestions.Deps{LightModel: &lightModel{answer: "Yes"}})
	suggester.Suggest(context.Background(), twoTurns())
	suggester.Wait()
}

func TestClean(t *testing.T) {
	long := strings.Repeat("word ", 60)
	for answer, want := range map[string]string{
		"And for Porto?":                    "And for Porto?",
		"  «Et pour Porto ?»  ":             "Et pour Porto ?",
		"\n\n`And for Porto?`\nI think so.": "And for Porto?",
		"\"\"\n'' \n":                       "",
		long:                                strings.TrimSpace(long[:suggestions.SuggestionLength]),
	} {
		if got := suggestions.Clean(answer); got != want {
			t.Errorf("Clean(%q) = %q, want %q", answer, got, want)
		}
	}
}
