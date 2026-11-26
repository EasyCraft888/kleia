package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Document analysis settings steps (E38-9): the Wails DocumentsService, as
// the interface reaches it, on a real configuration file, over the fake
// modules of the scenarios (documents_settings_seam_test.go builds it); on
// the send world, the attachments read through the router rebuilt from the
// saved settings. The clock is the scenario's, the application log the one
// the embedder choice steps capture.

type documentsSettingsWorld struct {
	dir   string
	store *yamlconfig.Store
	specs []documentsModuleSpec
	now   time.Time

	service documentsSettings
	// applied are called with every saved settings (the router rebuilt).
	applied  []func(ports.Settings) error
	applyErr error

	view documentsView

	// The router of a loaded configuration (E38-18) and the ids it left out.
	router  ports.TextExtractor
	dropped []string
}

// sampleMediaTypes are a media type of each document type.
var sampleMediaTypes = map[string]string{
	"pdf":    "application/pdf",
	"image":  "image/png",
	"office": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	"other":  "text/plain",
}

var dsv *documentsSettingsWorld

// documentTypes are the document types, in the order the section lists
// them.
var documentTypes = []string{"pdf", "image", "office", "other"}

// moduleStates are the states of a module, by the scenarios' words.
var moduleStates = map[string]string{
	"ready":            "ready",
	"not configured":   "not_configured",
	"needs an account": "needs_account",
}

func (w *documentsSettingsWorld) settings() (documentsSettings, error) {
	if w.store == nil {
		return nil, errors.New("no configuration file: the Background declares it")
	}
	if w.service != nil {
		return w.service, nil
	}
	svc, err := newDocumentsSettings(documentsSettingsDeps{
		Store:   w.store,
		Modules: slices.Clone(w.specs),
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

// table is the table the section shows, every type present.
func (w *documentsSettingsWorld) table(ctx context.Context) (map[string][]string, error) {
	svc, err := w.settings()
	if err != nil {
		return nil, err
	}
	v, err := svc.View(ctx)
	if err != nil {
		return nil, fmt.Errorf("the section: %w", err)
	}
	out := make(map[string][]string, len(documentTypes))
	for _, t := range documentTypes {
		out[t] = []string{}
	}
	for _, t := range v.Types {
		out[t.Type] = slices.Clone(t.Modules)
	}
	return out, nil
}

// setRoutes saves the table, as the section does on a change.
func (w *documentsSettingsWorld) setRoutes(ctx context.Context, routes map[string][]string) error {
	svc, err := w.settings()
	if err != nil {
		return err
	}
	w.applyErr = nil
	if err := svc.SetRoutes(ctx, routes); err != nil {
		return fmt.Errorf("saving the table: %w", err)
	}
	return w.applyErr
}

// consentToNew gives the consent the dialog asks for to each remote module
// of list the section shows as never consented to.
func (w *documentsSettingsWorld) consentToNew(ctx context.Context, list []string) error {
	svc, err := w.settings()
	if err != nil {
		return err
	}
	v, err := svc.View(ctx)
	if err != nil {
		return fmt.Errorf("the section: %w", err)
	}
	for _, m := range v.Modules {
		if m.Remote && !m.Consented && slices.Contains(list, m.ID) {
			if err := svc.Consent(ctx, m.ID); err != nil {
				return fmt.Errorf("consenting to %q: %w", m.ID, err)
			}
		}
	}
	return nil
}

// sceneModules are the modules of the registry, as fakes that read every
// type.
func (w *documentsSettingsWorld) sceneModules() []sceneModule {
	out := make([]sceneModule, 0, len(w.specs))
	for _, s := range w.specs {
		out = append(out, &fakeDocModule{id: s.ID})
	}
	return out
}

func documentsWorld() (*documentsSettingsWorld, error) {
	if dsv == nil {
		return nil, errors.New("no document analysis modules: the Background declares them")
	}
	return dsv, nil
}

// ids are the module ids of a step: "a" then "b".
func ids(a, b string) []string {
	out := []string{a}
	if b != "" {
		out = append(out, b)
	}
	return out
}

// effective is the table of a type in the effective table of s.
func effective(s ports.Settings, kind string) ([]string, error) {
	routes, err := documentRoutes(s)
	if err != nil {
		return nil, err
	}
	return routes[kind], nil
}

func consentOn(s ports.Settings, module, at string) error {
	want, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return fmt.Errorf("date: %w", err)
	}
	consents, err := documentConsents(s)
	if err != nil {
		return err
	}
	got, ok := consents[module]
	if !ok {
		return fmt.Errorf("no consent to %q: %v", module, consents)
	}
	if !got.Equal(want) {
		return fmt.Errorf("consent to %q dated %v, want %v", module, got, want)
	}
	return nil
}

// loggedTable is a table of the log line in the scenarios' words,
// "pdf=cloud_ocr,embedded office=embedded"; a type with no module is
// absent.
func loggedTable(words string) map[string][]string {
	out := map[string][]string{}
	for field := range strings.FieldsSeq(words) {
		kind, list, _ := strings.Cut(field, "=")
		if list != "" {
			out[kind] = strings.Split(list, ",")
		}
	}
	return out
}

// tableOf is the from or the to of a log line: an object, type → the ids
// of its modules; a type with no module may be absent.
func tableOf(v any) (map[string][]string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("log value: %w", err)
	}
	var t map[string][]string
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("log value %s is not a table type → module ids: %w", raw, err)
	}
	for k, list := range t {
		if len(list) == 0 {
			delete(t, k)
		}
	}
	return t, nil
}

func sameTable(a, b map[string][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if !slices.Equal(v, b[k]) {
			return false
		}
	}
	return true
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

	step(sc, `^Kleia's document analysis modules are:$`, func(table *godog.Table) error {
		w := &documentsSettingsWorld{now: time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)}
		for _, row := range table.Rows[1:] {
			state, ok := moduleStates[row.Cells[2].Value]
			if !ok {
				return fmt.Errorf("no module state %q", row.Cells[2].Value)
			}
			w.specs = append(w.specs, documentsModuleSpec{
				ID: row.Cells[0].Value, Remote: row.Cells[1].Value == "remote", State: state,
			})
		}
		dsv = w
		return nil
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
	step(sc, `^the user (?:sends|sent) (pdf|image|office|other) documents to "([^"]+)"(?: then "([^"]+)")? in the settings$`, func(ctx context.Context, kind, a, b string) error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		routes, err := w.table(ctx)
		if err != nil {
			return err
		}
		routes[kind] = ids(a, b)
		// As the section does: a remote module never consented to is added
		// once the user confirms the dialog, which records the consent
		// (Consent), and only then the table is saved.
		if err := w.consentToNew(ctx, routes[kind]); err != nil {
			return err
		}
		return w.setRoutes(ctx, routes)
	})
	step(sc, `^the user removed the module "([^"]+)" from (pdf|image|office|other) documents in the settings$`, func(ctx context.Context, id, kind string) error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		routes, err := w.table(ctx)
		if err != nil {
			return err
		}
		if !slices.Contains(routes[kind], id) {
			return fmt.Errorf("the %s documents do not go to %q: %v", kind, id, routes[kind])
		}
		routes[kind] = slices.DeleteFunc(routes[kind], func(m string) bool { return m == id })
		return w.setRoutes(ctx, routes)
	})
	step(sc, `^the user resets the document analysis settings to their defaults$`, func(ctx context.Context) error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		svc, err := w.settings()
		if err != nil {
			return err
		}
		return svc.Reset(ctx)
	})

	step(sc, `^the section lists the modules of each type:$`, func(table *godog.Table) error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		var want, got []string
		for _, row := range table.Rows[1:] {
			want = append(want, row.Cells[0].Value+": "+row.Cells[1].Value)
		}
		for _, t := range w.view.Types {
			got = append(got, t.Type+": "+strings.Join(t.Modules, ", "))
		}
		if !slices.Equal(got, want) {
			return fmt.Errorf("the section lists %q, want %q", got, want)
		}
		return nil
	})
	step(sc, `^the section shows the modules:$`, func(table *godog.Table) error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		var want []documentsModuleView
		for _, row := range table.Rows[1:] {
			want = append(want, documentsModuleView{
				ID: row.Cells[0].Value, Remote: row.Cells[1].Value == "yes",
				State: moduleStates[row.Cells[2].Value], Consented: row.Cells[3].Value == "yes",
			})
		}
		got := slices.Clone(w.view.Modules)
		sort.SliceStable(got, func(i, j int) bool {
			return slices.IndexFunc(want, func(m documentsModuleView) bool { return m.ID == got[i].ID }) <
				slices.IndexFunc(want, func(m documentsModuleView) bool { return m.ID == got[j].ID })
		})
		if !slices.Equal(got, want) {
			return fmt.Errorf("the section shows the modules %+v, want %+v", w.view.Modules, want)
		}
		return nil
	})
	step(sc, `^the section shows the module "([^"]+)" as consented$`, func(ctx context.Context, id string) error {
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
		for _, m := range v.Modules {
			if m.ID == id {
				if !m.Consented {
					return fmt.Errorf("the module %q is shown without consent: %+v", id, m)
				}
				return nil
			}
		}
		return fmt.Errorf("the section shows no module %q: %+v", id, v.Modules)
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
	step(sc, `^the configuration file sends (pdf|image|office|other) documents to "([^"]+)"(?: then "([^"]+)")?$`, func(ctx context.Context, kind, a, b string) error {
		s, err := reload(ctx)
		if err != nil {
			return err
		}
		got, err := effective(s, kind)
		if err != nil {
			return err
		}
		if want := ids(a, b); !slices.Equal(got, want) {
			return fmt.Errorf("the file sends %s documents to %v, want %v", kind, got, want)
		}
		return nil
	})
	step(sc, `^the configuration file records the consent to the module "([^"]+)" on "([^"]+)"$`, func(ctx context.Context, id, at string) error {
		s, err := reload(ctx)
		if err != nil {
			return err
		}
		return consentOn(s, id, at)
	})

	loaded := func() (ports.Settings, error) {
		if cfg == nil || cfg.store == nil {
			return ports.Settings{}, errors.New("no configuration was loaded")
		}
		if cfg.loadErr != nil {
			return ports.Settings{}, fmt.Errorf("loading failed: %w", cfg.loadErr)
		}
		return cfg.loaded, nil
	}
	step(sc, `^the loaded configuration sends (pdf|image|office|other) documents to "([^"]+)"(?: then "([^"]+)")?$`, func(kind, a, b string) error {
		s, err := loaded()
		if err != nil {
			return err
		}
		got, err := effective(s, kind)
		if err != nil {
			return err
		}
		if want := ids(a, b); !slices.Equal(got, want) {
			return fmt.Errorf("the configuration sends %s documents to %v, want %v", kind, got, want)
		}
		return nil
	})
	step(sc, `^the loaded configuration records the consent to the module "([^"]+)" on "([^"]+)"$`, func(id, at string) error {
		s, err := loaded()
		if err != nil {
			return err
		}
		return consentOn(s, id, at)
	})

	step(sc, `^the configuration file sends (pdf|image|office|other) documents to no module$`, func(ctx context.Context, kind string) error {
		s, err := reload(ctx)
		if err != nil {
			return err
		}
		got, err := effective(s, kind)
		if err != nil {
			return err
		}
		if len(got) != 0 {
			return fmt.Errorf("the file sends %s documents to %v, want no module", kind, got)
		}
		return nil
	})

	// E38-18: a table naming a module this build lacks still loads.
	step(sc, `^Kleia builds its document analysis router from the loaded configuration$`, func() error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		s, err := loaded()
		if err != nil {
			return err
		}
		w.router, w.dropped, err = documentRouterDropping(s, w.sceneModules())
		return err
	})
	step(sc, `^the router leaves out "([^"]+)" and "([^"]+)"$`, func(a, b string) error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		if want := []string{a, b}; !slices.Equal(w.dropped, want) {
			return fmt.Errorf("the router left out %v, want %v", w.dropped, want)
		}
		return nil
	})
	step(sc, `^the router reads (pdf|image|office|other) documents with the module "([^"]+)"$`, func(ctx context.Context, kind, id string) error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		if w.router == nil {
			return errors.New("no router was built")
		}
		got, err := w.router.Extract(ctx, []byte("a document of the scenarios"), sampleMediaTypes[kind])
		if err != nil {
			return fmt.Errorf("the read failed: %w", err)
		}
		if module := producedBy(got); module != id {
			return fmt.Errorf("the text was produced by the module %q, want %q", module, id)
		}
		return nil
	})
	step(sc, `^the router answers (pdf|image|office|other) documents with the code "([^"]+)" and the type "([^"]+)"$`, func(ctx context.Context, kind, code, typ string) error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		if w.router == nil {
			return errors.New("no router was built")
		}
		got, err := w.router.Extract(ctx, []byte("a document of the scenarios"), sampleMediaTypes[kind])
		if err == nil {
			return fmt.Errorf("the read gave %+v, want %s", got, code)
		}
		c, ok := errcode.As(err)
		if !ok || string(c.Code) != code || len(c.Params) != 1 || c.Params["type"] != typ {
			return fmt.Errorf("the read failed with %w, want %s {type: %s}", err, code, typ)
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
			// Module ids only: nothing but the capability and the two tables.
			for k := range r {
				if !slices.Contains([]string{"time", "level", "msg", "capability", "from", "to"}, k) {
					return fmt.Errorf("the log line %v holds %q, want the module ids only", r, k)
				}
			}
			gotFrom, err := tableOf(r["from"])
			if err != nil {
				return err
			}
			gotTo, err := tableOf(r["to"])
			if err != nil {
				return err
			}
			if !sameTable(gotFrom, loggedTable(from)) || !sameTable(gotTo, loggedTable(to)) {
				return fmt.Errorf("logged from %v to %v, want from %q to %q", gotFrom, gotTo, from, to)
			}
		}
		return nil
	})
}

func init() {
	laterSendSteps = append(laterSendSteps, documentsSettingsSendSteps)
}

// documentsSettingsSendSteps are the steps of the attachments read through
// the router of the saved settings, on the send world.
func documentsSettingsSendSteps(sc *godog.ScenarioContext, world func() *sendWorld) {
	step(sc, `^Kleia reads attached documents through the routing table of its settings$`, func() error {
		w, err := documentsWorld()
		if err != nil {
			return err
		}
		if w.store == nil {
			return errors.New("no configuration file: the Background declares it")
		}
		modules := w.sceneModules()
		r, err := documentRouterFor(w.store.Current(), modules)
		if err != nil {
			return err
		}
		useDocumentRouter(world(), r)
		w.applied = append(w.applied, func(s ports.Settings) error {
			r, err := documentRouterFor(s, modules)
			if err != nil {
				return fmt.Errorf("rebuilding the router: %w", err)
			}
			useDocumentRouter(world(), r)
			return nil
		})
		return nil
	})
}
