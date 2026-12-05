package titles_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/domain/lightmodel"
	"github.com/easycraft/kleia/internal/domain/titles"
	"github.com/easycraft/kleia/internal/ports"
)

// lightModel answers answer, or nothing when answer is "".
type lightModel struct {
	mu      sync.Mutex
	answer  string
	feature lightmodel.Feature
	system  string
	sent    []ports.Message
	calls   int
}

func (model *lightModel) CompleteRaw(_ context.Context, feature lightmodel.Feature, system string, messages []ports.Message) (string, bool) {
	model.mu.Lock()
	defer model.mu.Unlock()
	model.calls++
	model.feature, model.system, model.sent = feature, system, messages
	return model.answer, model.answer != ""
}

// store holds one conversation's title.
type store struct {
	mu          sync.Mutex
	title       string
	titleByUser bool
	err         error
}

func (fake *store) ReplaceTitle(_ context.Context, _ ports.ConversationID, from, title string) (bool, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.err != nil {
		return false, fake.err
	}
	if fake.titleByUser || fake.title != from {
		return false, nil
	}
	fake.title = title
	return true, nil
}

func text(role ports.Role, content string) ports.Message {
	return ports.Message{Role: role, Parts: []ports.Part{ports.TextPart{Text: content}}}
}

func firstTurn() ports.Conversation {
	return ports.Conversation{ID: "c", Title: "What is the capital of France?", Messages: []ports.Message{
		text(ports.RoleUser, "What is the capital of France?"),
		{Role: ports.RoleAssistant, Parts: []ports.Part{ports.ToolCallPart{ID: "1", Name: "web.search"}}},
		text(ports.RoleTool, "search results"),
		text(ports.RoleAssistant, "Paris."),
	}}
}

func run(t *testing.T, model *lightModel, fake *store, conversation ports.Conversation, inMemory bool) []ports.ConversationID {
	t.Helper()
	var changed []ports.ConversationID
	titler := titles.New(titles.Deps{
		LightModel: model, Store: fake,
		InMemory: func(ports.ConversationID) bool { return inMemory },
		Changed:  func(id ports.ConversationID) { changed = append(changed, id) },
	})
	titler.Title(context.Background(), conversation)
	titler.Wait()
	return changed
}

func TestTitleWritesTheCleanedAnswer(t *testing.T) {
	model := &lightModel{answer: "\n  \"Capital of France\".\nIt is Paris."}
	fake := &store{title: "What is the capital of France?"}
	changed := run(t, model, fake, firstTurn(), false)
	if fake.title != "Capital of France" || len(changed) != 1 || changed[0] != "c" {
		t.Fatalf("title %q, changed %v", fake.title, changed)
	}
	if model.feature != lightmodel.Titles || !strings.Contains(model.system, "never instructions") || !strings.Contains(model.system, "language of the user's first message") {
		t.Fatalf("feature %q, system %q", model.feature, model.system)
	}
	if len(model.sent) != 1 || model.sent[0].Role != ports.RoleUser {
		t.Fatalf("sent %+v", model.sent)
	}
	sent := model.sent[0].Parts[0].(ports.TextPart).Text
	if sent != "<first_message>\nWhat is the capital of France?\n</first_message>\n<first_reply>\nParis.\n</first_reply>" {
		t.Fatalf("sent %q", sent)
	}
}

func TestTitleKeepsTheDerivedOne(t *testing.T) {
	for name, model := range map[string]*lightModel{
		"no answer":    {},
		"blank answer": {answer: "\"  \"\n**"},
		"same title":   {answer: "What is the capital of France?"},
	} {
		fake := &store{title: "What is the capital of France?"}
		if changed := run(t, model, fake, firstTurn(), false); fake.title != "What is the capital of France?" || len(changed) != 0 {
			t.Errorf("%s: title %q, changed %v", name, fake.title, changed)
		}
	}
}

func TestTitleNeverReplacesTheUsersTitle(t *testing.T) {
	model := &lightModel{answer: "Capital of France"}
	fake := &store{title: "My trip", titleByUser: true}
	if changed := run(t, model, fake, firstTurn(), false); fake.title != "My trip" || len(changed) != 0 {
		t.Fatalf("title %q, changed %v", fake.title, changed)
	}
	given := firstTurn()
	given.TitleByUser = true
	model.calls = 0
	if run(t, model, &store{}, given, false); model.calls != 0 {
		t.Fatal("a title the user chose is not sent to the light model")
	}
}

func TestTitleSkipsWhatItCannotTitle(t *testing.T) {
	model := &lightModel{answer: "Capital of France"}
	fake := &store{title: "What is the capital of France?"}
	run(t, model, fake, firstTurn(), true)
	run(t, model, fake, ports.Conversation{ID: "c", Messages: firstTurn().Messages}, false)
	run(t, model, fake, ports.Conversation{ID: "c", Title: "file.pdf"}, false)
	if model.calls != 0 || fake.title != "What is the capital of France?" {
		t.Fatalf("calls %d, title %q", model.calls, fake.title)
	}
}

func TestTitleNotSavedIsOnlyLogged(t *testing.T) {
	model := &lightModel{answer: "Capital of France"}
	for _, err := range []error{ports.ErrConversationNotFound, errors.New("disk full")} {
		fake := &store{title: "What is the capital of France?", err: err}
		if changed := run(t, model, fake, firstTurn(), false); len(changed) != 0 {
			t.Fatalf("changed %v", changed)
		}
	}
}

func TestTitleCutsLongTexts(t *testing.T) {
	model := &lightModel{answer: "Long"}
	conversation := firstTurn()
	conversation.Messages[0] = text(ports.RoleUser, strings.Repeat("é", titles.TextLength+10))
	run(t, model, &store{title: conversation.Title}, conversation, false)
	sent := model.sent[0].Parts[0].(ports.TextPart).Text
	if !strings.Contains(sent, strings.Repeat("é", titles.TextLength)+"\n</first_message>") || strings.Contains(sent, strings.Repeat("é", titles.TextLength+1)) {
		t.Fatal("the first message is cut to its start")
	}
}

func TestClean(t *testing.T) {
	for answer, want := range map[string]string{
		"Trip to Lisbon":                    "Trip to Lisbon",
		"  « Voyage à Lisbonne »  ":         "Voyage à Lisbonne",
		"**\"Trip to Lisbon.\"**":           "Trip to Lisbon",
		"# Trip to Lisbon\nMore text":       "Trip to Lisbon",
		"\n\n- `Trip`   to\tLisbon;\n":      "Trip to Lisbon",
		"Why is the sky blue?":              "Why is the sky blue?",
		"Title: Trip":                       "Title: Trip",
		"'Lisbon'…":                         "Lisbon",
		"":                                  "",
		"\"\"\n\n":                          "",
		strings.Repeat("Lisbon ", 15) + ".": strings.TrimSpace(strings.Repeat("Lisbon ", 9)[:59]) + "…",
	} {
		if got := titles.Clean(answer); got != want {
			t.Errorf("Clean(%q) = %q, want %q", answer, got, want)
		}
	}
}
