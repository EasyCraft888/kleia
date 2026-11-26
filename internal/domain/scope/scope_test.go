package scope_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func abs(p string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(`C:\`, filepath.FromSlash(p))
	}
	return filepath.FromSlash("/" + p)
}

func settings(sources ...ports.KnowledgeScopeSource) ports.KnowledgeSettings {
	return ports.KnowledgeSettings{DefaultScope: "d", Scopes: []ports.KnowledgeScope{{ID: "d", Name: "D", Sources: sources}}}
}

func TestValidate(t *testing.T) {
	notes := abs("notes")
	ok := []ports.KnowledgeSettings{
		settings(),
		settings(ports.KnowledgeScopeSource{Kind: "file", Ref: notes, Exclude: []ports.KnowledgeRule{{Dimension: "path", Value: filepath.Join(notes, "private")}}}),
		settings(ports.KnowledgeScopeSource{Kind: "email", Ref: "pro", Include: []ports.KnowledgeRule{{Dimension: "folder", Value: "INBOX"}, {Dimension: "since", Value: "2026-01-31"}},
			Exclude: []ports.KnowledgeRule{{Dimension: "sender", Value: "x@y"}}}),
		settings(ports.KnowledgeScopeSource{Kind: "note", Include: []ports.KnowledgeRule{{Dimension: "folder", Value: "Work"}}}),
		settings(ports.KnowledgeScopeSource{Kind: "contact", Ref: "pro"}, ports.KnowledgeScopeSource{Kind: "memory"}),
		settings(ports.KnowledgeScopeSource{Kind: "event", Ref: "cal", Exclude: []ports.KnowledgeRule{{Dimension: "folder", Value: "Birthdays"}}}),
		settings(ports.KnowledgeScopeSource{Kind: "conversation", Include: []ports.KnowledgeRule{{Dimension: "since", Value: "2026-01-01"}}}),
	}
	for i, k := range ok {
		if err := scope.Validate(k); err != nil {
			t.Errorf("valid %d: %v", i, err)
		}
	}
	bad := map[errcode.Code]ports.KnowledgeSettings{
		errcode.KnowledgeDefaultScopeMissing: {DefaultScope: "x", Scopes: []ports.KnowledgeScope{{ID: "d", Name: "D"}}},
		errcode.KnowledgeInvalidScope:        {DefaultScope: "d", Scopes: []ports.KnowledgeScope{{ID: "d", Name: "D"}, {ID: "d", Name: "E"}}},
		errcode.KnowledgeInvalidScopeName:    {DefaultScope: "d", Scopes: []ports.KnowledgeScope{{ID: "d", Name: " "}}},
		errcode.KnowledgeUnknownKind:         settings(ports.KnowledgeScopeSource{Kind: "fax", Ref: "x"}),
		errcode.KnowledgeInvalidSource:       settings(ports.KnowledgeScopeSource{Kind: "file", Ref: "notes"}),
		errcode.KnowledgeInvalidSourceRef:    settings(ports.KnowledgeScopeSource{Kind: "memory", Ref: "x"}),
		errcode.KnowledgeInvalidRule:         settings(ports.KnowledgeScopeSource{Kind: "email", Ref: "pro", Exclude: []ports.KnowledgeRule{{Dimension: "since", Value: "2026-01-01"}}}),
		errcode.KnowledgeInvalidRuleValue:    settings(ports.KnowledgeScopeSource{Kind: "file", Ref: notes, Exclude: []ports.KnowledgeRule{{Dimension: "path", Value: abs("elsewhere")}}}),
	}
	for want, k := range bad {
		c, isCoded := errcode.As(scope.Validate(k))
		if !isCoded || c.Code != want {
			t.Errorf("%s: got %v", want, c)
		}
	}
	for name, src := range map[string]ports.KnowledgeScopeSource{
		"an email with no account":  {Kind: "email"},
		"a path that is the source": {Kind: "file", Ref: notes, Exclude: []ports.KnowledgeRule{{Dimension: "path", Value: notes}}},
		"a since that is no date":   {Kind: "conversation", Include: []ports.KnowledgeRule{{Dimension: "since", Value: "soon"}}},
		"an empty folder":           {Kind: "note", Include: []ports.KnowledgeRule{{Dimension: "folder", Value: " "}}},
		"an include on path":        {Kind: "file", Ref: notes, Include: []ports.KnowledgeRule{{Dimension: "path", Value: notes}}},
	} {
		if scope.Validate(settings(src)) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestFileSources(t *testing.T) {
	notes, plan := abs("notes"), abs("plan.md")
	k := ports.KnowledgeSettings{DefaultScope: "d", Scopes: []ports.KnowledgeScope{
		{ID: "d", Name: "D", Sources: []ports.KnowledgeScopeSource{
			{Kind: "file", Ref: notes, Exclude: []ports.KnowledgeRule{{Dimension: "path", Value: filepath.Join(notes, "trips")}}},
			{Kind: "email", Ref: "pro"},
		}},
		{ID: "w", Name: "W", Sources: []ports.KnowledgeScopeSource{{Kind: "file", Ref: plan}}},
	}}
	got := scope.FileSources(k)
	if len(got) != 2 || got[0].Root != notes || len(got[0].Exclude) != 1 || got[1].Root != plan {
		t.Fatalf("file sources %+v", got)
	}
	if !got[0].Keeps(filepath.Join(notes, "a.md")) || got[0].Keeps(filepath.Join(notes, "trips", "lyon.txt")) ||
		got[0].Keeps(abs("notes2/a.md")) || !got[1].Keeps(plan) {
		t.Error("Keeps")
	}
	if a := scope.Active(k); a.ID != "d" {
		t.Errorf("active %+v", a)
	}
	if a := scope.Active(ports.KnowledgeSettings{}); a.ID != "" || len(a.Sources) != 0 {
		t.Errorf("no default scope: %+v", a)
	}
	if d := scope.Default([]string{notes}); d.ID != scope.DefaultID || d.Name != scope.DefaultName || len(d.Sources) != 1 || d.Sources[0].Ref != notes {
		t.Errorf("default %+v", d)
	}
}

func TestIncludes(t *testing.T) {
	k := ports.KnowledgeSettings{Scopes: []ports.KnowledgeScope{
		{ID: "a", Sources: []ports.KnowledgeScopeSource{{Kind: ports.KnowledgeFile, Ref: abs("Notes")}}},
		{ID: "b", Sources: []ports.KnowledgeScopeSource{{Kind: ports.KnowledgeNote}}},
	}}
	if !scope.Includes(k, ports.KnowledgeNote) || !scope.Includes(k, ports.KnowledgeFile) {
		t.Error("a kind of a scope is included")
	}
	if scope.Includes(k, ports.KnowledgeMemory) || scope.Includes(ports.KnowledgeSettings{}, ports.KnowledgeNote) {
		t.Error("a kind of no scope is not included")
	}
}

func TestForConversation(t *testing.T) {
	k := ports.KnowledgeSettings{DefaultScope: "d", Scopes: []ports.KnowledgeScope{{ID: "d", Name: "D"}, {ID: "p", Name: "Project"}}}
	for name, c := range map[string]struct {
		id, want string
		missing  bool
	}{
		"chosen":            {id: "p", want: "p"},
		"no choice":         {id: "", want: "d"},
		"the default named": {id: "d", want: "d"},
		"deleted since":     {id: "gone", want: "d", missing: true},
	} {
		got, missing := scope.ForConversation(k, c.id)
		if got.ID != c.want || missing != c.missing {
			t.Errorf("%s: %q, missing %v", name, got.ID, missing)
		}
	}
	// No default scope (invalid settings): a missing choice finds nothing.
	if got, missing := scope.ForConversation(ports.KnowledgeSettings{}, "gone"); got.ID != "" || len(got.Sources) != 0 || !missing {
		t.Errorf("no default: %+v, %v", got, missing)
	}
}
