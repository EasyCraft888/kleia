package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/history"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// Export steps (F1-9): the interface's ChatService.Export over the
// conversations of the history (SQLite, and memory for incognito), with the
// native save dialog scripted. The file is written by the real files.create
// tool, wrapped by the shared core world (core_steps_test.go): its rules,
// its approver double, its journal double and its incognito fake are the
// ones the security steps set.

// exportReference is the date of the conversations of the export scenarios.
var exportReference = time.Date(2026, time.December, 3, 9, 0, 0, 0, time.UTC)

// exportDialogOpening is one opening of the save dialog: the folder it
// opened in and the name it proposed.
type exportDialogOpening struct {
	directory string
	name      string
}

// exportDialog is the native save dialog: it returns the path the scenario
// chose (empty: cancelled) and records where it opened and what it proposed.
type exportDialog struct {
	path     string
	openings []exportDialogOpening
}

func (dialog *exportDialog) SaveFile(_ context.Context, directory, name string) (string, error) {
	dialog.openings = append(dialog.openings, exportDialogOpening{directory: directory, name: name})
	return dialog.path, nil
}

type exportWorld struct {
	root     string
	places   map[string]string // the user's folders, by name
	app      appdirs.Dirs
	settings ports.Settings

	store         *sqlite.Store
	history       *history.History
	conversations map[string]ports.ConversationID // by title

	dialog   exportDialog
	chat     *wails.ChatService
	markdown string // what the interface renders
	exported bool
	err      error
}

func newExportWorld() (*exportWorld, error) {
	temporary, err := os.MkdirTemp("", "kleia-export-")
	if err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(temporary)
	if err != nil {
		return nil, err
	}
	scenario := &exportWorld{
		root:          root,
		places:        map[string]string{},
		app:           appdirs.In(filepath.Join(root, "Application Support", appdirs.Name)),
		conversations: map[string]ports.ConversationID{},
	}
	// Desktop is a folder of the user's that is not allowed.
	for _, name := range []string{"Documents", "Projects", "Desktop"} {
		scenario.places[name] = filepath.Join(root, name)
	}
	for _, directory := range append(scenario.folders(), scenario.app.Data) {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return nil, err
		}
	}
	return scenario, nil
}

// folders are the user's folders, allowed or not.
func (scenario *exportWorld) folders() []string {
	return []string{scenario.places["Documents"], scenario.places["Projects"], scenario.places["Desktop"]}
}

func (scenario *exportWorld) close() {
	if scenario.store != nil {
		_ = scenario.store.Close()
	}
	_ = os.RemoveAll(scenario.root)
}

// place is the path a scenario names: "<folder>/<file>".
func (scenario *exportWorld) place(path string) (string, error) {
	folder, rest, _ := strings.Cut(path, "/")
	directory, ok := scenario.places[folder]
	if !ok {
		return "", fmt.Errorf("unknown folder %q", folder)
	}
	return filepath.Join(directory, filepath.FromSlash(rest)), nil
}

// conversationsStore opens the history the first time a step needs it: the
// SQLite store and the memory of incognito, switched by the incognito fake
// the security core reads too.
func (scenario *exportWorld) conversationsStore(ctx context.Context) (*history.History, error) {
	if scenario.history != nil {
		return scenario.history, nil
	}
	store, err := openStore(ctx, filepath.Join(scenario.root, "kleia.db"))
	if err != nil {
		return nil, err
	}
	scenario.store = store
	scenario.history, err = history.New(history.Deps{
		Persisted: store, Memory: memstore.New(), Mode: auditIncognito(),
		Now: func() time.Time { return exportReference },
	})
	return scenario.history, err
}

// createConversation opens a conversation in the mode in effect, titled,
// with one exchange.
func (scenario *exportWorld) createConversation(ctx context.Context, title string) (ports.ConversationID, error) {
	conversations, err := scenario.conversationsStore(ctx)
	if err != nil {
		return "", err
	}
	id, err := conversations.Open(ctx)
	if err != nil {
		return "", err
	}
	conversation, err := conversations.Load(ctx, id)
	if err != nil {
		return "", err
	}
	conversation.Title = title
	conversation.Messages = []ports.Message{
		{Role: ports.RoleUser, Parts: []ports.Part{ports.TextPart{Text: "Plan three days in Lisbon."}}, At: exportReference},
		{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TextPart{Text: "Day one: Alfama."}}, At: exportReference},
	}
	if err := conversations.Save(ctx, conversation); err != nil {
		return "", err
	}
	scenario.conversations[title] = id
	return id, nil
}

// services wraps the files tools by the core of the scenario, then builds
// the chat service, as cmd/assistant wires them.
func (scenario *exportWorld) services(ctx context.Context) error {
	if scenario.chat != nil {
		return nil
	}
	conversations, err := scenario.conversationsStore(ctx)
	if err != nil {
		return err
	}
	// The module's defaults, under the user's rules (registerFiles).
	world.defaults = append(world.defaults, files.Defaults()...)
	if err := world.build(); err != nil {
		return err
	}
	deps := files.Deps{Settings: func() ports.Settings { return scenario.settings }, Protected: scenario.app.Protected()}
	for _, handler := range files.Handlers(deps) {
		wrapped, err := world.core.Wrap(handler)
		if err != nil {
			return err
		}
		if err := world.registry.Register(wrapped); err != nil {
			return err
		}
	}
	create, ok := world.registry.Lookup(files.CreateName)
	if !ok {
		return errors.New("files.create is not registered")
	}
	settings := func() ports.Settings { return scenario.settings }
	scenario.chat = wails.NewChatService(nil, conversations, nil, scenario.app.Protected(), settings,
		wails.WithSaveDialog(&scenario.dialog), wails.WithExportWriter(create))
	return nil
}

// export is the user's click on Export: the interface hands the title and
// the Markdown it rendered.
func (scenario *exportWorld) export(ctx context.Context, id ports.ConversationID, title string) error {
	if err := scenario.services(ctx); err != nil {
		return err
	}
	scenario.err = scenario.chat.Export(ctx, string(id), title, scenario.markdown)
	scenario.exported = true
	return nil
}

func (scenario *exportWorld) exportResult() error {
	if !scenario.exported {
		return errors.New("nothing was exported in the scenario")
	}
	return nil
}

// fileHolds checks the content of a file the scenario names.
func (scenario *exportWorld) fileHolds(path, want string) error {
	full, err := scenario.place(path)
	if err != nil {
		return err
	}
	content, err := os.ReadFile(full)
	if err != nil {
		return err
	}
	if string(content) != want {
		return fmt.Errorf("%s holds %q, expected %q", path, content, want)
	}
	return nil
}

func initConversationExport(sc *godog.ScenarioContext) {
	// The world is made by the first step of a scenario that uses it.
	var running *exportWorld
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if running != nil {
			running.close()
			running = nil
		}
		return ctx, nil
	})
	with := func(do func(*exportWorld) error) error {
		if running == nil {
			created, err := newExportWorld()
			if err != nil {
				return err
			}
			running = created
		}
		return do(running)
	}

	initConversationExportGiven(sc, with)
	initConversationExportWhen(sc, with)
	initConversationExportThen(sc, with)
}

type exportStep func(do func(*exportWorld) error) error

func initConversationExportGiven(sc *godog.ScenarioContext, with exportStep) {
	step(sc, `^the user allowed the folders "([^"]+)" and "([^"]+)"$`, func(first, second string) error {
		return with(func(scenario *exportWorld) error {
			for _, name := range []string{first, second} {
				folder, ok := scenario.places[name]
				if !ok {
					return fmt.Errorf("unknown folder %q", name)
				}
				scenario.settings.AllowedFolders = append(scenario.settings.AllowedFolders, folder)
			}
			return nil
		})
	})
	step(sc, `^a conversation titled "([^"]+)"$`, func(ctx context.Context, title string) error {
		return with(func(scenario *exportWorld) error {
			_, err := scenario.createConversation(ctx, title)
			return err
		})
	})
	step(sc, `^an incognito conversation titled "([^"]+)"$`, func(ctx context.Context, title string) error {
		return with(func(scenario *exportWorld) error {
			id, err := scenario.createConversation(ctx, title)
			if err != nil {
				return err
			}
			if !scenario.history.IsIncognito(id) {
				return fmt.Errorf("%q is not held as an incognito conversation", title)
			}
			return nil
		})
	})
	step(sc, `^the interface renders a conversation as:$`, func(markdown *godog.DocString) error {
		return with(func(scenario *exportWorld) error {
			scenario.markdown = markdown.Content + "\n"
			return nil
		})
	})
	step(sc, `^the user will save the export as "([^"]+)"$`, func(path string) error {
		return with(func(scenario *exportWorld) error {
			full, err := scenario.place(path)
			scenario.dialog.path = full
			return err
		})
	})
	step(sc, `^the user will save the export as "([^"]+)" in Kleia's data folder$`, func(name string) error {
		return with(func(scenario *exportWorld) error {
			scenario.dialog.path = filepath.Join(scenario.app.Data, name)
			return nil
		})
	})
	step(sc, `^the user will cancel the export dialog$`, func() error {
		return with(func(scenario *exportWorld) error {
			scenario.dialog.path = ""
			return nil
		})
	})
	step(sc, `^"([^"]+)" already holds "([^"]+)" with "([^"]*)"$`, func(folder, name, content string) error {
		return with(func(scenario *exportWorld) error {
			full, err := scenario.place(folder + "/" + name)
			if err != nil {
				return err
			}
			return os.WriteFile(full, []byte(content), 0o600)
		})
	})
	step(sc, `^the user exported "([^"]+)"$`, func(ctx context.Context, title string) error {
		return with(func(scenario *exportWorld) error {
			if err := scenario.export(ctx, scenario.conversations[title], title); err != nil {
				return err
			}
			return scenario.err
		})
	})
}

func initConversationExportWhen(sc *godog.ScenarioContext, with exportStep) {
	step(sc, `^the user exports "([^"]+)"$`, func(ctx context.Context, title string) error {
		return with(func(scenario *exportWorld) error {
			id, ok := scenario.conversations[title]
			if !ok {
				return fmt.Errorf("no conversation titled %q", title)
			}
			return scenario.export(ctx, id, title)
		})
	})
	step(sc, `^the user exports a conversation that no longer exists$`, func(ctx context.Context) error {
		return with(func(scenario *exportWorld) error {
			return scenario.export(ctx, "deleted-conversation", "Deleted")
		})
	})
	// The model's own call, through the agent loop and the same core: it
	// makes the call with the arguments the export would have.
	step(sc, `^the model of "([^"]+)" overwrites "([^"]+)" with "([^"]*)"$`, func(ctx context.Context, title, path, content string) error {
		return with(func(scenario *exportWorld) error {
			if err := scenario.services(ctx); err != nil {
				return err
			}
			full, err := scenario.place(path)
			if err != nil {
				return err
			}
			arguments, err := json.Marshal(map[string]any{"path": full, "content": content, "overwrite": true})
			if err != nil {
				return err
			}
			model := llmtest.New(llmtest.Calls("", llmtest.Call("call-1", files.CreateName, string(arguments))), llmtest.Text("Done."))
			loop, err := agent.New(model, world.registry, agent.Config{})
			if err != nil {
				return err
			}
			conversation, err := scenario.history.Load(ctx, scenario.conversations[title])
			if err != nil {
				return err
			}
			return loop.Send(ctx, &conversation, "Update the file of the trip")
		})
	})
}

func initConversationExportThen(sc *godog.ScenarioContext, with exportStep) {
	step(sc, `^the export succeeds$`, func() error {
		return with(func(scenario *exportWorld) error {
			if err := scenario.exportResult(); err != nil {
				return err
			}
			if scenario.err != nil {
				return fmt.Errorf("the export failed: %w", scenario.err)
			}
			return nil
		})
	})
	step(sc, `^the export fails with the code "([^"]+)"$`, func(code string) error {
		return with(func(scenario *exportWorld) error {
			if err := scenario.exportResult(); err != nil {
				return err
			}
			failure, ok := errcode.As(scenario.err)
			if !ok || string(failure.Code) != code {
				return fmt.Errorf("the export ended with %w, expected the code %s", scenario.err, code)
			}
			return nil
		})
	})
	step(sc, `^the export fails with the code "([^"]+)" and the parameters:$`, func(code string, table *godog.Table) error {
		return with(func(scenario *exportWorld) error {
			if err := scenario.exportResult(); err != nil {
				return err
			}
			return coded(scenario.err, code, table)
		})
	})
	step(sc, `^the file "([^"]+)" holds the Markdown the interface rendered$`, func(path string) error {
		return with(func(scenario *exportWorld) error { return scenario.fileHolds(path, scenario.markdown) })
	})
	step(sc, `^no file was written$`, func() error {
		return with(func(scenario *exportWorld) error {
			if scenario.dialog.path != "" {
				if _, err := os.Stat(scenario.dialog.path); !errors.Is(err, os.ErrNotExist) {
					return fmt.Errorf("%s was written (%w)", scenario.dialog.path, err)
				}
			}
			for _, folder := range scenario.folders() {
				entries, err := os.ReadDir(folder)
				if err != nil {
					return err
				}
				if len(entries) != 0 {
					return fmt.Errorf("%s holds %d entries", folder, len(entries))
				}
			}
			return nil
		})
	})
	step(sc, `^the export dialog opened in "([^"]+)", proposing "([^"]+)"$`, func(folder, name string) error {
		return with(func(scenario *exportWorld) error {
			want := []exportDialogOpening{{directory: scenario.places[folder], name: name}}
			if fmt.Sprint(scenario.dialog.openings) != fmt.Sprint(want) {
				return fmt.Errorf("the dialog opened %+v, expected %+v (export: %w)", scenario.dialog.openings, want, scenario.err)
			}
			return nil
		})
	})
	step(sc, `^the export dialog was not opened$`, func() error {
		return with(func(scenario *exportWorld) error {
			if len(scenario.dialog.openings) != 0 {
				return fmt.Errorf("the dialog opened %+v", scenario.dialog.openings)
			}
			return nil
		})
	})
}
