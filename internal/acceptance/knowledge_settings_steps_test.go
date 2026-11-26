package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// Semantic search settings steps (E16-8): the Wails KnowledgeService, as
// the interface reaches it, on a real configuration file.

type knowledgeSettingsWorld struct {
	dir     string
	store   *yamlconfig.Store
	service *wails.KnowledgeService
	passes  int
	err     error
	e38     *embedderChoiceWorld
	view    wails.KnowledgeView // what the section showed when opened (E38-3)
	e38s    *storeChoiceWorld
	// problems are what reading a configuration file found (E23-3).
	problems []string
	deps     wails.KnowledgeDeps // what the service was built with (E38-14 rebuilds it)
}

var ksv *knowledgeSettingsWorld

func initKnowledgeSettings(sc *godog.ScenarioContext) {
	initEmbedderChoice(sc)
	initStoreChoice(sc)
	initToolkitEmbedder(sc)
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		ksv = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if ksv != nil {
			_ = os.RemoveAll(ksv.dir)
		}
		return ctx, nil
	})
	world := func() (*knowledgeSettingsWorld, error) {
		if ksv == nil {
			return nil, errors.New("no settings: the Background declares them")
		}
		return ksv, nil
	}
	// reload reads the configuration file again, as Kleia does at start.
	reload := func(ctx context.Context, w *knowledgeSettingsWorld) (ports.Settings, error) {
		s := yamlconfig.New(filepath.Join(w.dir, "config.yaml"))
		got, err := s.Load(ctx)
		if err != nil {
			return ports.Settings{}, fmt.Errorf("loading the file: %w", err)
		}
		return got, nil
	}
	path := func(w *knowledgeSettingsWorld, name string) string { return filepath.Join(w.dir, name) }

	step(sc, `^the settings declare the providers "([^"]+)" \(remote\) and "([^"]+)" \(local\)$`, func(ctx context.Context, remote, local string) error {
		dir, err := os.MkdirTemp("", "kleia-knowledge-settings-")
		if err != nil {
			return fmt.Errorf("temporary folder: %w", err)
		}
		w := &knowledgeSettingsWorld{dir: dir, store: yamlconfig.New(filepath.Join(dir, "config.yaml"))}
		ksv = w
		if _, err := w.store.Load(ctx); err != nil {
			return err
		}
		s := w.store.Current()
		s.Providers = []ports.ProviderConfig{
			{ID: remote, Kind: "openai", BaseURL: "https://api.openai.com/v1", APIKey: "provider/" + ports.SecretRef(remote)},
			{ID: local, Kind: "openai", BaseURL: "http://localhost:1234/v1"},
		}
		if err := w.store.Save(s); err != nil {
			return err
		}
		deps := wails.KnowledgeDeps{
			Store:    w.store,
			Applied:  func(ports.Settings) { w.passes++ },
			Indexed:  func(context.Context) ([]ports.KnowledgeSource, error) { return nil, nil },
			Progress: func() knowledge.Progress { return knowledge.Progress{State: knowledge.Idle} },
			Model:    func() wails.KnowledgeModelView { return wails.KnowledgeModelView{} },
		}
		w.e38 = newEmbedderChoiceWorld(&deps)
		w.e38s = newStoreChoiceWorld(&deps)
		w.service = wails.NewKnowledgeService(deps)
		w.deps = deps
		return nil
	})
	step(sc, `^the user adds the folder "([^"]+)" and the file "([^"]+)" to the sources$`, func(folder, file string) error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.service.AddScopeSources(scope.DefaultID, []string{path(w, folder), path(w, file)})
	})
	step(sc, `^the user removes the source "([^"]+)" in the settings$`, func(name string) error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.service.RemoveScopeSource(scope.DefaultID, path(w, name))
	})
	step(sc, `^the user (?:chooses|chose) the model "([^"]+)" of "([^"]+)", with (\d+) dimensions$`, func(model, provider string, dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.service.SetEmbedder(wails.KnowledgeEmbedderView{Provider: provider, Model: model, Dimensions: dims})
	})
	step(sc, `^the user makes the wrong choice (.+)$`, func(choice string) error {
		w, err := world()
		if err != nil {
			return err
		}
		switch choice {
		case "a relative source path":
			w.err = w.service.AddScopeSources(scope.DefaultID, []string{"Notes"})
		case "a provider model without dimensions":
			w.err = w.service.SetEmbedder(wails.KnowledgeEmbedderView{Provider: "openai", Model: "text-embedding-3-small"})
		case "an unknown provider":
			w.err = w.service.SetEmbedder(wails.KnowledgeEmbedderView{Provider: "gone", Model: "m", Dimensions: 4})
		case "a Qdrant store at an ftp address":
			_, w.err = knowledgeCall(w.service, "SetStore", storeView("ftp://qdrant.example.com", "kleia", false))
		default:
			return fmt.Errorf("unknown choice %q", choice)
		}
		return nil
	})

	step(sc, `^the configuration file lists the sources "([^"]+)"(?: and "([^"]+)")?$`, func(ctx context.Context, a, b string) error {
		w, err := world()
		if err != nil {
			return err
		}
		s, err := reload(ctx, w)
		if err != nil {
			return err
		}
		want := []string{path(w, a)}
		if b != "" {
			want = append(want, path(w, b))
		}
		var got []string
		for _, src := range scope.Active(s.Knowledge).Sources {
			got = append(got, src.Ref)
		}
		if !slices.Equal(got, want) {
			return fmt.Errorf("sources %v, want %v", got, want)
		}
		return nil
	})
	step(sc, `^(?:an|no) indexing pass was asked(?: (\d+) times?)?$`, func(n string) error {
		w, err := world()
		if err != nil {
			return err
		}
		want := "0"
		if n != "" {
			want = n
		}
		if fmt.Sprint(w.passes) != want {
			return fmt.Errorf("%d passes asked, want %s", w.passes, want)
		}
		return nil
	})
	step(sc, `^the section offers the provider "([^"]+)" as remote and "([^"]+)" as local$`, func(ctx context.Context, remote, local string) error {
		w, err := world()
		if err != nil {
			return err
		}
		v, err := w.service.Get(ctx)
		if err != nil {
			return err
		}
		want := []wails.KnowledgeProviderView{{ID: remote, Remote: true}, {ID: local}}
		if !slices.Equal(v.Providers, want) {
			return fmt.Errorf("providers %+v", v.Providers)
		}
		return nil
	})
	step(sc, `^the configuration file chooses the local embedder$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		s, err := reload(ctx, w)
		if err != nil {
			return err
		}
		if !s.Knowledge.Embedder.Local() {
			return fmt.Errorf("embedder %+v", s.Knowledge.Embedder)
		}
		return nil
	})
	step(sc, `^the configuration file chooses the model "([^"]+)" of "([^"]+)", with (\d+) dimensions$`, func(ctx context.Context, model, provider string, dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		s, err := reload(ctx, w)
		if err != nil {
			return err
		}
		// Field by field: the consent the choice of a remote provider stores
		// (E38-10) is the embedder choice steps'.
		if e := s.Knowledge.Embedder; e.Provider != provider || e.Model != model || e.Dimensions != dims {
			return fmt.Errorf("embedder %+v", s.Knowledge.Embedder)
		}
		return nil
	})
	// E38-3: the consent rule shared by every capability. Trusted is set by
	// name, so that the steps compile before ports.ProviderConfig has it.
	step(sc, `^the settings also declare the provider "([^"]+)" at "([^"]+)", marked (local|trusted)$`, func(id, address, mark string) error {
		w, err := world()
		if err != nil {
			return err
		}
		p := ports.ProviderConfig{ID: id, Kind: "openai", BaseURL: address, Local: mark == "local"}
		if mark == "trusted" {
			f := reflect.ValueOf(&p).Elem().FieldByName("Trusted")
			if !f.IsValid() || f.Kind() != reflect.Bool {
				return errors.New("ports.ProviderConfig has no Trusted bool: a provider cannot be marked trusted")
			}
			f.SetBool(true)
		}
		s := w.store.Current()
		s.Providers = append(s.Providers, p)
		return w.store.Save(s)
	})
	step(sc, `^the user opens the semantic search section$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.view, err = w.service.Get(ctx)
		return err
	})
	step(sc, `^the semantic search offers the providers:$`, func(table *godog.Table) error {
		w, err := world()
		if err != nil {
			return err
		}
		var want []wails.KnowledgeProviderView
		for _, row := range table.Rows[1:] {
			want = append(want, wails.KnowledgeProviderView{ID: row.Cells[0].Value, Remote: row.Cells[1].Value == "yes"})
		}
		if !slices.Equal(w.view.Providers, want) {
			return fmt.Errorf("the section offers %+v, want %+v (remote: the content leaves the computer)", w.view.Providers, want)
		}
		return nil
	})
	step(sc, `^the change is refused with the code "([^"]+)"$`, func(code string) error {
		w, err := world()
		if err != nil {
			return err
		}
		c, ok := errcode.As(w.err)
		if !ok || string(c.Code) != code {
			return fmt.Errorf("error %w, want the code %s", w.err, code)
		}
		return nil
	})
}
