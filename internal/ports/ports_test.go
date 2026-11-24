package ports_test

import (
	"go/build"
	"reflect"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

// Closed interfaces have a single unexported method: no type outside
// the package can implement them.
func TestClosedInterfaces(t *testing.T) {
	for _, typ := range []reflect.Type{reflect.TypeFor[ports.Part](), reflect.TypeFor[ports.Event]()} {
		if typ.NumMethod() != 1 {
			t.Fatalf("%s: %d methods, want 1", typ, typ.NumMethod())
		}
		if m := typ.Method(0); m.IsExported() {
			t.Errorf("%s: method %s is exported, the interface is not closed", typ, m.Name)
		}
	}
}

func TestClosedInterfaceVariants(t *testing.T) {
	parts := []ports.Part{ports.TextPart{}, ports.ToolCallPart{}, ports.ToolResultPart{}, ports.ImagePart{}, ports.AttachmentPart{}}
	events := []ports.Event{ports.TextDelta{}, ports.ToolCall{}, ports.Done{}, ports.Failure{}}
	if len(parts) != 5 || len(events) != 4 {
		t.Fatal("variantes manquantes")
	}
}

func TestPorts(t *testing.T) {
	want := map[string]reflect.Type{
		"LLM":               reflect.TypeFor[ports.LLM](),
		"Approver":          reflect.TypeFor[ports.Approver](),
		"ConversationStore": reflect.TypeFor[ports.ConversationStore](),
		"Journal":           reflect.TypeFor[ports.Journal](),
		"Secrets":           reflect.TypeFor[ports.Secrets](),
		"Config":            reflect.TypeFor[ports.Config](),
		"Notifier":          reflect.TypeFor[ports.Notifier](),
		"Questioner":        reflect.TypeFor[ports.Questioner](),
		"UsageLedger":       reflect.TypeFor[ports.UsageLedger](),
		"WebSearch":         reflect.TypeFor[ports.WebSearch](),
		"MemoryStore":       reflect.TypeFor[ports.MemoryStore](),
		"ToolRunHistory":    reflect.TypeFor[ports.ToolRunHistory](),
		"AttachmentStore":   reflect.TypeFor[ports.AttachmentStore](),
		"Embedder":          reflect.TypeFor[ports.Embedder](),
		"ScheduleStore":     reflect.TypeFor[ports.ScheduleStore](),
		"JobStore":          reflect.TypeFor[ports.JobStore](),
	}
	for name, typ := range want {
		if typ.Kind() != reflect.Interface || typ.NumMethod() == 0 {
			t.Errorf("port %s must be a non-empty interface", name)
		}
	}
	// The schedule ports grow ticket by ticket (E22-1, E22-2, E22-4).
	methods := map[string][]string{
		"ScheduleStore": {"Put", "Cancel", "Due", "MarkMissed", "Dispatch", "List", "Dismiss", "CancelByConversation"},
		"JobStore":      {"Claim", "Succeed", "Fail", "Release", "FailRunning"},
	}
	for name, list := range methods {
		for _, m := range list {
			if _, ok := want[name].MethodByName(m); !ok {
				t.Errorf("port %s has no method %s", name, m)
			}
		}
		if got := want[name].NumMethod(); got != len(list) {
			t.Errorf("port %s has %d methods, want %d", name, got, len(list))
		}
	}
}

// The ports depend only on the standard library.
func TestNoInternalImports(t *testing.T) {
	pkg, err := build.ImportDir(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, imp := range pkg.Imports {
		if strings.Contains(imp, ".") {
			t.Errorf("import interdit dans ports: %s", imp)
		}
	}
}

func TestEmbedPurposeString(t *testing.T) {
	cases := map[ports.EmbedPurpose]string{
		ports.EmbedDocument:   "document",
		ports.EmbedQuery:      "query",
		ports.EmbedPurpose(9): "unknown",
	}
	for p, want := range cases {
		if got := p.String(); got != want {
			t.Errorf("%d: %q, want %q", int(p), got, want)
		}
	}
}
