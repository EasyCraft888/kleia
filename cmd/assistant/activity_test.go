package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/modules/artifact"
	"github.com/easycraft/kleia/internal/modules/askuser"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/coderun"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/modules/help"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/modules/notes"
	"github.com/easycraft/kleia/internal/modules/scratchpad"
	"github.com/easycraft/kleia/internal/modules/skills"
	"github.com/easycraft/kleia/internal/modules/subagent"
	"github.com/easycraft/kleia/internal/modules/todo"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// builtinTools are the tools Kleia registers, every module enabled: each
// reads as an action in the thread (F1-8). artifact.fetch is left out: it is
// never registered, so no call of it is ever shown.
var builtinTools = []string{
	"artifact.create", "artifact.update",
	"bash.run",
	"calendar.create", "calendar.delete", "calendar.list", "calendar.read", "calendar.search", "calendar.update",
	"code.run",
	"contacts.create", "contacts.list", "contacts.read", "contacts.search", "contacts.update",
	"core.ask_user", "core.delegate", "core.subagent_stop", "core.subagent_wait",
	"email.list", "email.read", "email.search", "email.send",
	"files.create", "files.delete", "files.move", "files.read", "files.search",
	"gh.destructive", "gh.read", "gh.write",
	"help.list", "help.read", "help.search",
	"knowledge.search",
	"memory.save", "memory.search",
	"notes.create", "notes.delete", "notes.list", "notes.read", "notes.search", "notes.update",
	"pandoc.read", "pandoc.write",
	"permissions.request",
	"scratchpad.read", "scratchpad.write",
	"skills.load",
	"tasks.add", "tasks.complete", "tasks.delete", "tasks.list", "tasks.update",
	"websearch.fetch", "websearch.search",
}

// TestEveryBuiltinToolReadsAsAnAction: every built-in tool declares how its
// calls read (command.Spec.Activity), on an argument of its own, and has its
// verbs tool.action.<name>.running and .done in every locale; no locale
// holds the verbs of a tool Kleia does not have (F1-8).
func TestEveryBuiltinToolReadsAsAnAction(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{})
	tools := registry.New()
	knowledgeSearch := knowledge.NewSearch(knowledge.SearchDeps{})
	modules, err := builtinModules(env.Core, tools, func() ports.Settings { return ports.Settings{} }, emptyKeychain{}, nil, nil, nil,
		email.Deps{}, knowledgeSearch, calendar.Deps{}, contacts.Deps{}, cli.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	all := ports.Settings{Modules: map[string]ports.ModuleConfig{}}
	for _, manifest := range modules.Manifests() {
		all.Modules[manifest.ID] = ports.ModuleConfig{Enabled: true, Config: json.RawMessage(`{}`)}
	}
	if err := modules.Apply(all); err != nil {
		t.Fatal(err)
	}
	guide, err := help.Load(kleia.UserGuide)
	if err != nil {
		t.Fatal(err)
	}
	handlers := append(files.Handlers(files.Deps{}), notes.Handlers(notes.Deps{})...)
	handlers = append(handlers, scratchpad.Handlers(scratchpad.Deps{})...)
	handlers = append(handlers, todo.NewStore(todo.Deps{}).Handlers()...)
	handlers = append(handlers, artifact.Handlers(artifact.Deps{})...)
	handlers = append(handlers, help.Handlers(help.Deps{Guide: guide})...)
	handlers = append(handlers, skills.New(nil), askuser.New(nil), env.Core.PermissionRequest(tools.Lookup), coderun.New(nil))
	handlers = append(handlers, subagent.New(tools, nil, nil, nil, nil, nil).Handlers()...)
	for _, handler := range handlers {
		// Wrap refuses an object that is not an argument of the tool.
		wrapped, err := env.Core.Wrap(handler)
		if err != nil {
			t.Fatal(err)
		}
		if err := tools.Register(wrapped); err != nil {
			t.Fatal(err)
		}
	}
	names := tools.Names()
	if !slices.Equal(names, builtinTools) {
		t.Fatalf("built-in tools %v\nwant %v", names, builtinTools)
	}
	for _, name := range names {
		if wrapped, _ := tools.Lookup(name); wrapped.Spec().Activity == nil {
			t.Errorf("%s declares no activity: its calls would read as a tool Kleia does not know", name)
		}
	}
	for _, locale := range []string{"en", "fr"} {
		tree := locales(t, locale)
		for _, name := range names {
			for _, state := range []string{"running", "done"} {
				if !translated(tree, "tool.action."+name+"."+state) {
					t.Errorf("%s.json: no verb tool.action.%s.%s", locale, name, state)
				}
			}
		}
		for _, name := range actions(tree) {
			if !slices.Contains(names, name) {
				t.Errorf("%s.json: tool.action.%s is not a built-in tool", locale, name)
			}
		}
	}
}

// locales reads the locale file of the frontend.
func locales(t *testing.T, locale string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "frontend", "src", "shared", "i18n", "locales", locale+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var tree map[string]any
	if err := json.Unmarshal(data, &tree); err != nil {
		t.Fatalf("%s.json: %v", locale, err)
	}
	return tree
}

// translated tells whether the key is a non-empty text of the tree (as the
// errcode catalogue test reads it).
func translated(tree map[string]any, key string) bool {
	var node any = tree
	for _, part := range strings.Split(key, ".") {
		branch, ok := node.(map[string]any)
		if !ok {
			return false
		}
		node = branch[part]
	}
	text, ok := node.(string)
	return ok && text != ""
}

// actions are the tools the tree has verbs for: the paths under tool.action
// whose leaves are texts, without the leaf (running, done).
func actions(tree map[string]any) []string {
	tool, _ := tree["tool"].(map[string]any)
	action, _ := tool["action"].(map[string]any)
	var names []string
	var walk func(prefix string, node map[string]any)
	walk = func(prefix string, node map[string]any) {
		for key, child := range node {
			switch typed := child.(type) {
			case map[string]any:
				walk(prefix+key+".", typed)
			default:
				if name := strings.TrimSuffix(prefix, "."); !slices.Contains(names, name) {
					names = append(names, name)
				}
			}
		}
	}
	walk("", action)
	return names
}
