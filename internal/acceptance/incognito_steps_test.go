package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/incognito"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the incognito contract (E15-1, ADR 0005 amended): the three
// switches in the settings, their defaults, and the in-memory incognito state
// of the domain, on the real yamlconfig store over a temporary config file.

type incognitoWorld struct {
	tmp      string
	dirs     appdirs.Dirs
	store    *yamlconfig.Store
	mode     ports.Incognito
	journal  *commandtest.Journal
	loaded   ports.Settings
	snapshot map[string]string
}

var inc *incognitoWorld

func initIncognito(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		inc = &incognitoWorld{journal: &commandtest.Journal{Log: &commandtest.Log{}}}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if inc != nil && inc.tmp != "" {
			_ = os.RemoveAll(inc.tmp)
		}
		return ctx, nil
	})

	step(sc, `^the user's settings file contains:$`, func(doc *godog.DocString) error {
		return inc.write(doc.Content)
	})
	step(sc, `^the app starts$`, func(ctx context.Context) error { return inc.start(ctx) })
	step(sc, `^the app started with the settings:$`, func(ctx context.Context, doc *godog.DocString) error {
		if err := inc.write(doc.Content); err != nil {
			return err
		}
		return inc.start(ctx)
	})
	step(sc, `^the app restarts$`, func(ctx context.Context) error { return inc.start(ctx) })

	step(sc, `^the Audit log, History and Logs switches are all enabled in the settings$`, func() error {
		return inc.expectSettings(true, true, true)
	})
	step(sc, `^the History switch is disabled in the settings$`, func() error {
		return inc.expectSettings(true, false, true)
	})
	step(sc, `^the Audit log and Logs switches are enabled in the settings$`, func() error {
		if s := inc.loaded.Incognito; !s.AuditLog || !s.Logs {
			return fmt.Errorf("incognito settings %+v, expected Audit log and Logs enabled", s)
		}
		return nil
	})

	turnOn := func(ctx context.Context) error { return inc.mode.Activate(ctx) }
	step(sc, `^the user turned incognito on$`, turnOn)
	step(sc, `^the user turns incognito on$`, turnOn)
	step(sc, `^the user turned incognito off$`, func(ctx context.Context) error { return inc.mode.Deactivate(ctx) })
	step(sc, `^the user turns incognito on and then off$`, func(ctx context.Context) error {
		if err := inc.mode.Activate(ctx); err != nil {
			return err
		}
		return inc.mode.Deactivate(ctx)
	})
	logsOff := func() error {
		s := inc.store.Current()
		s.Incognito.Logs = false
		return inc.store.Save(s)
	}
	step(sc, `^the user turned the Logs switch off in the settings$`, logsOff)
	step(sc, `^the user turns the Logs switch off in the settings$`, logsOff)

	step(sc, `^incognito is off$`, func() error {
		if st := inc.mode.State(); st.Active {
			return fmt.Errorf("incognito is on after a restart: %+v", st)
		}
		return nil
	})
	step(sc, `^incognito is on with the Audit log and History switches in effect and the Logs switch not in effect$`, func() error {
		st := inc.mode.State()
		want := ports.IncognitoSettings{AuditLog: true, History: true, Logs: false}
		if !st.Active || st.Switches != want {
			return fmt.Errorf("incognito state %+v, expected active with %+v", st, want)
		}
		return nil
	})

	step(sc, `^incognito is on with the Audit log, History and Logs switches all in effect$`, func() error {
		st := inc.mode.State()
		want := ports.IncognitoSettings{AuditLog: true, History: true, Logs: true}
		if !st.Active || st.Switches != want {
			return fmt.Errorf("incognito state %+v, expected active with %+v", st, want)
		}
		return nil
	})

	step(sc, `^the journal is empty$`, func() error { return inc.expectJournalEmpty() })
	step(sc, `^the journal is still empty$`, func() error { return inc.expectJournalEmpty() })
	step(sc, `^a snapshot of everything the app stored$`, func() error {
		snap, err := inc.files()
		inc.snapshot = snap
		return err
	})
	step(sc, `^nothing the app stored has changed, the settings file included$`, func() error {
		now, err := inc.files()
		if err != nil {
			return err
		}
		if !maps.Equal(now, inc.snapshot) {
			return errors.New("the files the app stored changed while incognito was turned on and off")
		}
		return nil
	})
}

func (w *incognitoWorld) ensureDirs() error {
	if w.tmp != "" {
		return nil
	}
	tmp, err := os.MkdirTemp("", "kleia-incognito-*")
	if err != nil {
		return fmt.Errorf("temporary folder: %w", err)
	}
	w.tmp = tmp
	w.dirs = appdirs.In(filepath.Join(tmp, appdirs.Name))
	return os.MkdirAll(w.dirs.Config, 0o700)
}

func (w *incognitoWorld) write(content string) error {
	if err := w.ensureDirs(); err != nil {
		return err
	}
	return os.WriteFile(w.dirs.ConfigFile(), []byte(content), 0o600)
}

// start loads the settings, approving a file nobody approved yet as the user
// does on a first start, and builds a fresh incognito state: incognito is
// never carried over a restart.
func (w *incognitoWorld) start(ctx context.Context) error {
	w.store = yamlconfig.New(w.dirs.ConfigFile())
	if _, err := w.store.Load(ctx); err != nil {
		return fmt.Errorf("loading the settings: %w", err)
	}
	if _, pending := w.store.Pending(); pending {
		if _, err := w.store.Approve(); err != nil {
			return fmt.Errorf("approving the settings: %w", err)
		}
	}
	w.loaded = w.store.Current()
	w.mode = incognito.New(w.store.Current)
	return nil
}

func (w *incognitoWorld) expectSettings(audit, history, logs bool) error {
	got := w.loaded.Incognito
	want := ports.IncognitoSettings{AuditLog: audit, History: history, Logs: logs}
	if got != want {
		return fmt.Errorf("incognito settings %+v, expected %+v", got, want)
	}
	return nil
}

func (w *incognitoWorld) expectJournalEmpty() error {
	if n := len(w.journal.Entries()); n != 0 {
		return fmt.Errorf("%d journal entries, expected none", n)
	}
	return nil
}

// files reads every file under the app's folders.
func (w *incognitoWorld) files() (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(w.tmp, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		out[path] = string(data)
		return err
	})
	return out, err
}
