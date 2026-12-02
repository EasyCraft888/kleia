package wails_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func newSetupService(t *testing.T, change func(*ports.Settings)) (*wails.SetupService, *yamlconfig.Store) {
	t.Helper()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	settings := store.Current()
	if change != nil {
		change(&settings)
	}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 26, 9, 0, 0, 500, time.UTC)
	return wails.NewSetupService(wails.SetupDeps{Store: store, Now: func() time.Time { return now }}), store
}

func everythingSet(settings *ports.Settings) {
	settings.Providers = []ports.ProviderConfig{{ID: "lmstudio", Kind: "openai", BaseURL: "http://127.0.0.1:1234/v1", Local: true, Models: []string{"qwen"}}}
	settings.Transcription.CapabilityChoice = ports.CapabilityChoice{Provider: ports.KleiaToolkit}
	settings.Knowledge.Embedder = ports.KnowledgeEmbedder{CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit}, Dimensions: 8}
	settings.Documents.Routes = map[ports.DocumentType][]string{ports.DocumentPDF: {ports.KleiaToolkit}}
}

func TestSetupNeededOnAnEmptyConfiguration(t *testing.T) {
	service, _ := newSetupService(t, nil)
	view := service.Status()
	if !view.Needed || view.Completed || !slices.Equal(view.Missing, []string{"llm", "transcription", "document_analysis", "embedding"}) {
		t.Fatalf("status %+v", view)
	}
}

func TestSetupNotNeededOnceEverythingIsSet(t *testing.T) {
	service, _ := newSetupService(t, everythingSet)
	if view := service.Status(); view.Needed || len(view.Missing) != 0 {
		t.Fatalf("status %+v", view)
	}
}

func TestSetupCompletedNeverOpensAgain(t *testing.T) {
	service, store := newSetupService(t, nil)
	if err := service.Complete(); err != nil {
		t.Fatal(err)
	}
	if at := store.Current().Setup.CompletedAt; !at.Equal(time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("completed at %v", at)
	}
	if view := service.Status(); view.Needed || !view.Completed || len(view.Missing) != 4 {
		t.Fatalf("status %+v", view)
	}
}

type failingStore struct{ ports.Settings }

func (fake failingStore) Current() ports.Settings { return fake.Settings }
func (failingStore) Save(ports.Settings) error    { return errors.New("disk full") }

func TestSetupCompleteFailureCarriesItsCode(t *testing.T) {
	service := wails.NewSetupService(wails.SetupDeps{Store: failingStore{}})
	err := service.Complete()
	var coded *errcode.Error
	if !errors.As(err, &coded) || coded.Code != errcode.SettingsInvalid {
		t.Fatalf("error %v", err)
	}
}
