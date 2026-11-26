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

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// Setup wizard steps (E38-15): the setup service that tells whether the
// wizard opens and records that the user went through it, next to the
// services of the settings sections the wizard saves its choices with, on
// one real configuration file. "Kleia starts" builds the services again
// from the file, as a new launch does.

type setupWorld struct {
	dir  string
	path string
	now  time.Time

	store         *yamlconfig.Store
	setup         *wails.SetupService
	transcription *wails.TranscriptionService
	knowledge     *wails.KnowledgeService
	documents     *wails.DocumentsService

	status wails.SetupView
}

var swz *setupWorld

func initSetup(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		swz = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if swz != nil {
			_ = os.RemoveAll(swz.dir)
		}
		return ctx, nil
	})
	world := func() (*setupWorld, error) {
		if swz == nil {
			return nil, errors.New("no setup: the Background declares it")
		}
		return swz, nil
	}
	edit := func(change func(*ports.Settings)) error {
		w, err := world()
		if err != nil {
			return err
		}
		s := w.store.Current()
		change(&s)
		return w.store.Save(s)
	}

	step(sc, `^the setup over a configuration file, the clock reading "([^"]+)"$`, newSetupWorld)
	step(sc, `^a local model provider "([^"]+)" with the model "([^"]+)"$`, func(id, model string) error {
		return edit(func(s *ports.Settings) {
			s.Providers = append(s.Providers, ports.ProviderConfig{
				ID: id, Kind: "openai", BaseURL: "http://127.0.0.1:1234/v1", Local: true, Models: []string{model},
			})
		})
	})
	step(sc, `^every capability uses the Kleia toolkit(?: but (\w+))?$`, func(but string) error {
		return edit(func(s *ports.Settings) {
			if but != string(ports.CapabilityTranscription) {
				s.Transcription.CapabilityChoice = ports.CapabilityChoice{Provider: ports.KleiaToolkit}
			}
			if but != string(ports.CapabilityDocumentAnalysis) {
				s.Documents.Routes = map[ports.DocumentType][]string{ports.DocumentPDF: {ports.KleiaToolkit}}
			}
			if but != string(ports.CapabilityEmbedding) {
				s.Knowledge.Embedder = ports.KnowledgeEmbedder{
					CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit}, Dimensions: 8,
				}
			}
		})
	})
	starts := func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		if err := w.open(ctx); err != nil {
			return err
		}
		w.status = w.setup.Status()
		return nil
	}
	step(sc, `^Kleia starts$`, starts)
	step(sc, `^Kleia starts again on the same configuration file$`, starts)
	step(sc, `^the setup wizard (opens|does not open)$`, func(opens string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.status.Needed != (opens == "opens") {
			return fmt.Errorf("the setup says %+v", w.status)
		}
		return nil
	})
	step(sc, `^the setup lacks (?:"([^"]+)"|nothing)$`, func(list string) error {
		w, err := world()
		if err != nil {
			return err
		}
		want := []string{}
		if list != "" {
			want = strings.Split(list, ", ")
		}
		if !slices.Equal(w.status.Missing, want) {
			return fmt.Errorf("the setup lacks %v, want %v", w.status.Missing, want)
		}
		return nil
	})
	step(sc, `^the setup is marked completed$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if !w.status.Completed {
			return fmt.Errorf("the setup says %+v", w.status)
		}
		return nil
	})
	step(sc, `^the user finishes the setup wizard$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.setup.Complete()
	})
	step(sc, `^the configuration file records the setup completed at "([^"]+)"$`, func(at string) error {
		w, err := world()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(w.path)
		if err != nil {
			return fmt.Errorf("configuration file: %w", err)
		}
		if !strings.Contains(string(data), "setup:\n    completed_at: \""+at+"\"") {
			return fmt.Errorf("the file does not record the setup completed at %s:\n%s", at, data)
		}
		return nil
	})
	step(sc, `^the application log records the setup completed, still lacking "([^"]+)"$`, func(list string) error {
		if choiceLogs == nil {
			return errors.New("the application log is not captured")
		}
		records, err := choiceLogs.records()
		if err != nil {
			return err
		}
		var found []map[string]any
		for _, r := range records {
			if r["msg"] == "setup wizard completed" {
				found = append(found, r)
			}
		}
		if len(found) != 1 || fmt.Sprint(found[0]["missing"]) != "["+strings.ReplaceAll(list, ", ", " ")+"]" {
			return fmt.Errorf("setup completions logged: %v", found)
		}
		return nil
	})
	step(sc, `^the wizard saves the Kleia toolkit for transcription, document analysis and embedding$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if err := w.transcription.SetProvider(wails.TranscriptionChoiceView{Provider: ports.KleiaToolkit}); err != nil {
			return fmt.Errorf("transcription: %w", err)
		}
		routes := map[string][]string{}
		for _, t := range ports.DocumentTypes() {
			routes[string(t)] = []string{ports.KleiaToolkit}
		}
		if err := w.documents.SetRoutes(routes); err != nil {
			return fmt.Errorf("documents: %w", err)
		}
		if err := w.knowledge.SetEmbedder(wails.KnowledgeEmbedderView{Provider: ports.KleiaToolkit, Dimensions: 8}); err != nil {
			return fmt.Errorf("embedder: %w", err)
		}
		return nil
	})
	step(sc, `^the configuration file holds the Kleia toolkit for transcription, every document type and embedding, with no consent$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		s, err := yamlconfig.New(w.path).Load(ctx)
		if err != nil {
			return fmt.Errorf("configuration file: %w", err)
		}
		if s.Transcription.CapabilityChoice != (ports.CapabilityChoice{Provider: ports.KleiaToolkit}) || !s.Transcription.ConsentedAt.IsZero() {
			return fmt.Errorf("transcription %+v", s.Transcription)
		}
		if e := s.Knowledge.Embedder; e.CapabilityChoice != (ports.CapabilityChoice{Provider: ports.KleiaToolkit}) || !e.ConsentedAt.IsZero() {
			return fmt.Errorf("embedder %+v", e)
		}
		for _, t := range ports.DocumentTypes() {
			if !slices.Equal(s.Documents.Routes[t], []string{ports.KleiaToolkit}) {
				return fmt.Errorf("documents %+v", s.Documents)
			}
		}
		if len(s.Documents.ConsentedAt) != 0 {
			return fmt.Errorf("documents consented %+v", s.Documents.ConsentedAt)
		}
		return nil
	})
	step(sc, `^the application log records one provider change to "([^"]+)" for "([^"]+)" and "([^"]+)"$`, func(to, first, second string) error {
		if choiceLogs == nil {
			return errors.New("the application log is not captured")
		}
		records, err := choiceLogs.records()
		if err != nil {
			return err
		}
		for _, capability := range []string{first, second} {
			n := 0
			for _, r := range records {
				if r["msg"] == "provider choice changed" && r["capability"] == capability && r["to"] == to {
					n++
				}
			}
			if n != 1 {
				return fmt.Errorf("%d changes of %s to %s logged: %v", n, capability, to, records)
			}
		}
		return nil
	})
	step(sc, `^the configuration file holds no vector store: the index stays local$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if s := w.store.Current().Knowledge.Store; s != (ports.KnowledgeStore{}) {
			return fmt.Errorf("vector store %+v", s)
		}
		return nil
	})
}

func newSetupWorld(ctx context.Context, at string) error {
	now, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return fmt.Errorf("clock: %w", err)
	}
	dir, err := os.MkdirTemp("", "kleia-setup-")
	if err != nil {
		return fmt.Errorf("temporary folder: %w", err)
	}
	w := &setupWorld{dir: dir, path: filepath.Join(dir, "config.yaml"), now: now}
	swz = w
	return w.open(ctx)
}

// open builds the services over the configuration file, as a launch does.
func (w *setupWorld) open(ctx context.Context) error {
	w.store = yamlconfig.New(w.path)
	if _, err := w.store.Load(ctx); err != nil {
		return err
	}
	clock := func() time.Time { return w.now }
	w.setup = wails.NewSetupService(wails.SetupDeps{Store: w.store, Now: clock})
	w.transcription = wails.NewTranscriptionService(wails.TranscriptionDeps{Store: w.store, Now: clock})
	w.knowledge = wails.NewKnowledgeService(wails.KnowledgeDeps{
		Store:    w.store,
		Now:      clock,
		Indexed:  func(context.Context) ([]ports.KnowledgeSource, error) { return nil, nil },
		Progress: func() knowledge.Progress { return knowledge.Progress{State: knowledge.Idle} },
	})
	w.documents = wails.NewDocumentsService(wails.DocumentsDeps{
		Store: w.store,
		Now:   clock,
		Modules: func() []wails.DocumentModule {
			return []wails.DocumentModule{
				{ID: ports.KleiaToolkit, Remote: w.store.Current().Toolkit.LeavesMachine(), State: wails.DocumentModuleReady},
			}
		},
	})
	return nil
}
