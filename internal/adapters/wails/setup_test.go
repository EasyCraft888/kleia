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
	s := store.Current()
	if change != nil {
		change(&s)
	}
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 26, 9, 0, 0, 500, time.UTC)
	return wails.NewSetupService(wails.SetupDeps{Store: store, Now: func() time.Time { return now }}), store
}

func everythingSet(s *ports.Settings) {
	s.Providers = []ports.ProviderConfig{{ID: "lmstudio", Kind: "openai", BaseURL: "http://127.0.0.1:1234/v1", Local: true, Models: []string{"qwen"}}}
	s.Transcription.CapabilityChoice = ports.CapabilityChoice{Provider: ports.KleiaToolkit}
	s.Knowledge.Embedder = ports.KnowledgeEmbedder{CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit}, Dimensions: 8}
	s.Documents.Routes = map[ports.DocumentType][]string{ports.DocumentPDF: {ports.KleiaToolkit}}
}

func TestSetupNeededOnAnEmptyConfiguration(t *testing.T) {
	svc, _ := newSetupService(t, nil)
	v := svc.Status()
	if !v.Needed || v.Completed || !slices.Equal(v.Missing, []string{"llm", "transcription", "document_analysis", "embedding"}) {
		t.Fatalf("status %+v", v)
	}
}

func TestSetupNotNeededOnceEverythingIsSet(t *testing.T) {
	svc, _ := newSetupService(t, everythingSet)
	if v := svc.Status(); v.Needed || len(v.Missing) != 0 {
		t.Fatalf("status %+v", v)
	}
}

func TestSetupCompletedNeverOpensAgain(t *testing.T) {
	svc, store := newSetupService(t, nil)
	if err := svc.Complete(); err != nil {
		t.Fatal(err)
	}
	if at := store.Current().Setup.CompletedAt; !at.Equal(time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("completed at %v", at)
	}
	if v := svc.Status(); v.Needed || !v.Completed || len(v.Missing) != 4 {
		t.Fatalf("status %+v", v)
	}
}

type failingStore struct{ ports.Settings }

func (f failingStore) Current() ports.Settings { return f.Settings }
func (failingStore) Save(ports.Settings) error { return errors.New("disk full") }

func TestSetupCompleteFailureCarriesItsCode(t *testing.T) {
	svc := wails.NewSetupService(wails.SetupDeps{Store: failingStore{}})
	err := svc.Complete()
	var coded *errcode.Error
	if !errors.As(err, &coded) || coded.Code != errcode.SettingsInvalid {
		t.Fatalf("error %v", err)
	}
}
