package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/history"
	"github.com/easycraft/kleia/internal/domain/incognito"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/project"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// The world of the projects (E30, ADR 0082), shared by every ticket of the
// epic: the project service the frontend calls (wails.ProjectService) over
// the real project.Service, the history switch and the real SQLite
// database of a temporary folder, wired as the composition root wires
// them. The user's rules stand for config.Current().Permissions; the
// ceiling is their policy.
//
// A ticket of E30 adds its steps in its own file projects_<topic>_steps_test.go,
// registered from an init function with registerProjectSteps, and reaches
// the world through pw (built lazily by the first step that needs it,
// dropped after each scenario). It keeps any state of its own in that
// file, reset by an sc.Before of its own.
type projectsWorld struct {
	dir      string
	db       *sqlite.Store
	mem      *memstore.Store
	settings ports.Settings
	hist     *history.History
	projects *project.Service
	service  *wails.ProjectService
	// conversations is the conversation list the sidebar reads.
	conversations *wails.ConversationService
	// resolver is the lookup every reader of a project's settings makes.
	resolver *project.Resolver
	// conv is the conversation the scenario talks about.
	conv ports.ConversationID
	// err is the failure of the last user action the scenario checks.
	err error
	// report is what the last move dropped.
	report wails.MoveReportView
	// forgotten are the conversations whose session approvals were
	// forgotten.
	forgotten []ports.ConversationID
	events    []string
}

// projectTools are the registered tools of the scenarios.
var projectTools = []string{"files.read", "files.write", "email.read", "email.send"}

// projectsAt is the fixed time of the projects' scenarios.
var projectsAt = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)

var (
	pw           *projectsWorld
	projectSteps []func(*godog.ScenarioContext)
)

// registerProjectSteps adds the steps of a ticket of E30 to the projects'
// scenarios; called from an init function of its steps file.
func registerProjectSteps(init func(*godog.ScenarioContext)) {
	projectSteps = append(projectSteps, init)
}

func initProjects(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		pw = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if pw != nil {
			pw.close()
			pw = nil
		}
		return ctx, nil
	})
	for _, init := range projectSteps {
		init(sc)
	}
}

// projects returns the world of the scenario, built on first use.
func projects() (*projectsWorld, error) {
	if pw != nil {
		return pw, nil
	}
	dir, err := os.MkdirTemp("", "kleia-projects-")
	if err != nil {
		return nil, err
	}
	w := &projectsWorld{dir: dir}
	w.settings.Incognito = ports.IncognitoSettings{History: true}
	if err := w.start(); err != nil {
		w.close()
		return nil, err
	}
	pw = w
	return w, nil
}

// withProjects runs a step on the world of the scenario.
func withProjects(fn func(*projectsWorld) error) error {
	w, err := projects()
	if err != nil {
		return err
	}
	return fn(w)
}

// start opens kleia.db and builds the history and the projects, as at
// launch.
func (w *projectsWorld) start() error {
	db, err := openStore(context.Background(), filepath.Join(w.dir, "kleia.db"))
	if err != nil {
		return err
	}
	w.db, w.mem = db, memstore.New()
	w.hist, err = history.New(history.Deps{
		Persisted: db, Memory: w.mem,
		Mode: incognito.New(func() ports.Settings { return w.settings }),
		Defaults: func() ports.ConversationSettings {
			return ports.ConversationSettings{Permissions: slices.Clone(w.settings.Permissions)}
		},
		PersistedSettings: db, MemorySettings: w.mem,
		Now: func() time.Time { return projectsAt },
	})
	if err != nil {
		return err
	}
	w.projects, err = project.New(project.Deps{
		Store: db, Settings: w.hist, Open: w.hist.OpenIn,
		DeleteConversation: func(ctx context.Context, id ports.ConversationID) error {
			_, err := w.hist.Delete(ctx, id)
			return err
		},
		Forget:      func(id ports.ConversationID) { w.forgotten = append(w.forgotten, id) },
		Ceiling:     w.ceiling,
		Tools:       func() []string { return projectTools },
		IsIncognito: w.hist.IsIncognito,
		Incognito:   func() bool { st := w.hist.State(); return st.Active && st.Switches.History },
		Knowledge:   projectKnowledge,      // E30-4: projects_scope_steps_test.go
		Models:      projectModelSwitch(w), // E30-6: projects_instructions_steps_test.go
		Now:         func() time.Time { return projectsAt },
	})
	if err != nil {
		return err
	}
	notify := func(e string) { w.events = append(w.events, e) }
	w.service = wails.NewProjectService(w.projects, w.hist, notify)
	w.conversations = wails.NewConversationServiceWithOpener(w.hist, notify, w.hist.Open)
	w.resolver = project.NewResolver(w.hist.Settings(), db)
	return nil
}

// ceiling is the user's policy, as core.Policy gives it.
func (w *projectsWorld) ceiling() *policy.Policy {
	p, err := policy.New(w.settings.Permissions)
	if err != nil {
		panic(err) // the scenarios' rules are valid
	}
	return p
}

// reopen closes kleia.db and starts again, as a restart of Kleia.
func (w *projectsWorld) reopen() error {
	if err := w.db.Close(); err != nil {
		return err
	}
	return w.start()
}

func (w *projectsWorld) close() {
	if w.db != nil {
		_ = w.db.Close()
	}
	_ = os.RemoveAll(w.dir)
}

// projectID returns the id of the project of that name.
func (w *projectsWorld) projectID(name string) (string, error) {
	list, err := w.service.List(context.Background())
	if err != nil {
		return "", err
	}
	for _, p := range list {
		if p.Name == name {
			return p.ID, nil
		}
	}
	return "", fmt.Errorf("no project %q among %+v", name, list)
}

// refusedWith checks the last user action failed with the code.
func (w *projectsWorld) refusedWith(code string) error {
	coded, ok := errcode.As(w.err)
	if !ok || string(coded.Code) != code {
		return fmt.Errorf("error %w, want the code %s", w.err, code)
	}
	return nil
}

// ownSettings reads the conversation's own settings, as the core will.
func (w *projectsWorld) ownSettings() (ports.ConversationSettings, error) {
	set, found, err := w.hist.Settings().ConversationSettings(context.Background(), w.conv)
	if err == nil && !found {
		err = errors.New("the conversation has no settings of its own")
	}
	return set, err
}
