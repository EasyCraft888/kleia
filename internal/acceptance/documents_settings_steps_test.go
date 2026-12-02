package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

// Document analysis settings steps (E38-9, E47-10): the Wails
// DocumentsService, as the interface reaches it, on a real configuration
// file (documents_settings_seam_test.go builds it); on the send world, the
// attachments read through the gate rebuilt from the saved settings, over
// a fake of the Kleia toolkit's module. The clock is the scenario's, the
// application log the one the embedder choice steps capture.

type documentsSettingsWorld struct {
	dir   string
	store *yamlconfig.Store
	// types are the document types the fake toolkit reads.
	types []string
	now   time.Time

	service documentsSettings
	// applied are called with every saved settings (the gate rebuilt).
	applied  []func(ports.Settings) error
	applyErr error

	view documentsView
}

var dsv *documentsSettingsWorld

// remoteToolkitURL is the address of a toolkit on another computer.
const remoteToolkitURL = "http://toolkit.team.example:8765"

func (w *documentsSettingsWorld) settings() (documentsSettings, error) {
	if w.store == nil {
		return nil, errors.New("no configuration file: the Background declares it")
	}
	if w.service != nil {
		return w.service, nil
	}
	svc, err := newDocumentsSettings(documentsSettingsDeps{
		Store: w.store,
		Types: slices.Clone(w.types),
		Applied: func(s ports.Settings) {
			for _, f := range w.applied {
				if err := f(s); err != nil {
					w.applyErr = err
				}
			}
		},
		Now: func() time.Time { return w.now },
	})
	if err != nil {
		return nil, err
	}
	w.service = svc
	return svc, nil
}

// choose saves who reads documents, as the section does: when the user
// confirmed the dialog "Documents leave this computer" (consenting), the
// consent is recorded first, and only then the choice is saved.
func (w *documentsSettingsWorld) choose(ctx context.Context, id string, consenting bool) error {
	svc, err := w.settings()
	if err != nil {
		return err
	}
	w.applyErr = nil
	if consenting {
		if err := svc.Consent(ctx); err != nil {
			return fmt.Errorf("consenting to the toolkit: %w", err)
		}
	}
	if err := svc.SetProvider(ctx, id); err != nil {
		return fmt.Errorf("saving the reader of documents: %w", err)
	}
	return w.applyErr
}

// toolkitModule is the fake of the toolkit's module for the settings s:
// it reads the types of the scenario, and is remote when the toolkit's
// address leaves this computer.
func (w *documentsSettingsWorld) toolkitModule(s ports.Settings) *fakeDocModule {
	return &fakeDocModule{id: ports.KleiaToolkit, remote: toolkitLeaves(s), types: slices.Clone(w.types)}
}

func documentsWorld() (*documentsSettingsWorld, error) {
	if dsv == nil {
		return nil, errors.New("no document analysis: the Background declares it")
	}
	return dsv, nil
}

// readerID is the provider id of a reader in the scenarios' words.
func readerID(who string) string {
	if who == "no one" {
		return ""
	}
	return ports.KleiaToolkit
}

func consentOn(s ports.Settings, module, at string) error {
	want, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return fmt.Errorf("date: %w", err)
	}
	consents := documentConsents(s)
	got, ok := consents[module]
	if !ok {
		return fmt.Errorf("no consent to %q: %v", module, consents)
	}
	if !got.Equal(want) {
		return fmt.Errorf("consent to %q dated %v, want %v", module, got, want)
	}
	return nil
}

func initDocumentsSettings(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		dsv = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if dsv != nil && dsv.dir != "" {
			_ = os.RemoveAll(dsv.dir)
		}
		return ctx, nil
	})

	step(sc, `^Kleia's document analysis reads "([^"]+)" documents with the Kleia toolkit$`, func(types string) {
		dsv = &documentsSettingsWorld{now: time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC), types: strings.Split(types, ", ")}
	})
	step(sc, `^the user's configuration file has no document analysis settings$`, func(ctx context.Context) error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		if w.dir, err = os.MkdirTemp("", "kleia-documents-settings-"); err != nil {
			return fmt.Errorf("temporary folder: %w", err)
		}
		w.store = yamlconfig.New(filepath.Join(w.dir, "config.yaml"))
		if _, err := w.store.Load(ctx); err != nil {
			return err
		}
		return w.store.Save(w.store.Current())
	})
	step(sc, `^the Kleia toolkit of the settings is on another computer$`, func() error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		if w.store == nil {
			return errors.New("no configuration file: the Background declares it")
		}
		s := w.store.Current()
		s.Toolkit = ports.ToolkitSettings{URL: remoteToolkitURL}
		return w.store.Save(s)
	})
	step(sc, `^the date is "([^"]+)"$`, func(at string) error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		if w.now, err = time.Parse(time.RFC3339, at); err != nil {
			return fmt.Errorf("date: %w", err)
		}
		return nil
	})

	step(sc, `^the user opens the document analysis settings$`, func(ctx context.Context) error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		svc, err := w.settings()
		if err != nil {
			return err
		}
		w.view, err = svc.View(ctx)
		return err
	})
	step(sc, `^the user (?:chooses|chose) (the Kleia toolkit|no one) to read documents in the settings(, consenting)?$`, func(ctx context.Context, who, consenting string) error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		return w.choose(ctx, readerID(who), consenting != "")
	})

	step(sc, `^the section shows (the Kleia toolkit|no one) as the reader of documents$`, func(who string) error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		if w.view.Provider != readerID(who) {
			return fmt.Errorf("the section shows the reader %q, want %q", w.view.Provider, readerID(who))
		}
		return nil
	})
	step(sc, `^the section shows the toolkit reads "([^"]+)" documents, (staying on|leaving) this computer$`, func(types, where string) error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		if got := strings.Join(w.view.Types, ", "); got != types {
			return fmt.Errorf("the section lists the types %q, want %q", got, types)
		}
		if want := where == "leaving"; w.view.Remote != want {
			return fmt.Errorf("the section shows the documents leaving this computer: %t, want %t", w.view.Remote, want)
		}
		return nil
	})
	step(sc, `^the section shows the toolkit as (consented|waiting for the user's consent)$`, func(ctx context.Context, state string) error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		svc, err := w.settings()
		if err != nil {
			return err
		}
		v, err := svc.View(ctx)
		if err != nil {
			return err
		}
		if want := state == "consented"; v.Consented != want || !v.Remote {
			return fmt.Errorf("the section shows %+v, want a toolkit on another computer, consented: %t", v, want)
		}
		return nil
	})

	reload := func(ctx context.Context) (ports.Settings, error) {
		w, err := documentsWorld()
		if err != nil {
			return ports.Settings{}, err
		}
		s, err := yamlconfig.New(filepath.Join(w.dir, "config.yaml")).Load(ctx)
		if err != nil {
			return ports.Settings{}, fmt.Errorf("loading the file: %w", err)
		}
		return s, nil
	}
	loaded := func() (ports.Settings, error) {
		if cfg == nil || cfg.store == nil {
			return ports.Settings{}, errors.New("no configuration was loaded")
		}
		if cfg.loadErr != nil {
			return ports.Settings{}, fmt.Errorf("loading failed: %w", cfg.loadErr)
		}
		return cfg.loaded, nil
	}
	// from reads the settings of the saved file, or of the configuration
	// the configuration steps loaded.
	from := func(ctx context.Context, where string) (ports.Settings, error) {
		if where == "loaded configuration" {
			return loaded()
		}
		return reload(ctx)
	}
	step(sc, `^the (configuration file|loaded configuration) names (?:"([^"]+)"|(no one)) as the reader of documents$`, func(ctx context.Context, where, id, _ string) error {
		s, err := from(ctx, where)
		if err != nil {
			return err
		}
		if got := documentReader(s); got != id {
			return fmt.Errorf("the %s names the reader %q, want %q", where, got, id)
		}
		return nil
	})
	step(sc, `^the (configuration file|loaded configuration) records the consent to the module "([^"]+)" on "([^"]+)"$`, func(ctx context.Context, where, id, at string) error {
		s, err := from(ctx, where)
		if err != nil {
			return err
		}
		return consentOn(s, id, at)
	})
	step(sc, `^the configuration file records no consent to the module "([^"]+)"$`, func(ctx context.Context, id string) error {
		s, err := reload(ctx)
		if err != nil {
			return err
		}
		if at, given := documentConsents(s)[id]; given {
			return fmt.Errorf("the file records a consent to %q on %v", id, at)
		}
		return nil
	})

	step(sc, `^the application log records (\d+) document analysis changes?(?:, from "([^"]*)" to "([^"]*)")?$`, func(n int, from, to string) error {
		if choiceLogs == nil {
			return errors.New("the application log is not captured")
		}
		records, err := choiceLogs.records()
		if err != nil {
			return err
		}
		var changes []map[string]any
		for _, r := range records {
			if r["msg"] == "provider choice changed" && r["capability"] == "document_analysis" {
				changes = append(changes, r)
			}
		}
		if len(changes) != n {
			return fmt.Errorf("%d document analysis changes logged, want %d: %v", len(changes), n, records)
		}
		for _, r := range changes {
			// Provider ids only: nothing but the capability and the two ids.
			for k := range r {
				if !slices.Contains([]string{"time", "level", "msg", "capability", "from", "to"}, k) {
					return fmt.Errorf("the log line %v holds %q, want the provider ids only", r, k)
				}
			}
			// A change is never from no one to no one: both empty, the
			// step named no reader.
			if (from != "" || to != "") && (r["from"] != from || r["to"] != to) {
				return fmt.Errorf("logged from %v to %v, want from %q to %q", r["from"], r["to"], from, to)
			}
		}
		return nil
	})
}

func init() {
	laterSendSteps = append(laterSendSteps, documentsSettingsSendSteps)
}

// documentsSettingsSendSteps are the steps of the attachments read through
// the gate of the saved settings, on the send world.
func documentsSettingsSendSteps(sc *godog.ScenarioContext, world func() *sendWorld) {
	step(sc, `^Kleia reads attached documents through the document analysis of its settings$`, func() error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		if w.store == nil {
			return errors.New("no configuration file: the Background declares it")
		}
		use := func(s ports.Settings) error {
			r, err := documentGate(s.Documents, w.toolkitModule(s))
			if err != nil {
				return fmt.Errorf("building the gate: %w", err)
			}
			useDocumentRouter(world(), r)
			return nil
		}
		w.applied = append(w.applied, use)
		return use(w.store.Current())
	})
}
