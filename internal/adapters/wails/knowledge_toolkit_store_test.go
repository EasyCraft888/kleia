package wails_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// The Kleia toolkit's index as the vector store (E45-5): no address,
// collection or key of its own, the toolkit's consent.

func TestTheToolkitStoreKeepsOnlyItsConsent(t *testing.T) {
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	service, store := newStoreService(t, wails.KnowledgeDeps{Secrets: memorySecrets{}, Now: func() time.Time { return now }})
	settings := store.Current()
	settings.Knowledge.Store = ports.KnowledgeStore{
		CapabilityChoice: ports.CapabilityChoice{Provider: ports.KnowledgeStoreQdrant}, URL: "http://qdrant.lan:6334",
		APIKey: "provider/qdrant", APIKeyFor: "http://qdrant.lan:6334", Collection: "mine",
	}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	// On this computer: no consent.
	if err := service.SetStore(wails.KnowledgeStoreView{Kind: ports.KleiaToolkit, URL: "http://ignored", Collection: "x", Trusted: true}); err != nil {
		t.Fatal(err)
	}
	got := store.Current().Knowledge.Store
	if got.Provider != ports.KleiaToolkit || got.URL != "" || got.Collection != "" || got.Trusted || !got.ConsentedAt.IsZero() {
		t.Fatalf("store %+v", got)
	}
	if got.APIKey != "provider/qdrant" || got.APIKeyFor != "http://qdrant.lan:6334" {
		t.Errorf("the Qdrant key moved: %+v", got)
	}
	// Off this computer: the consent is recorded, then kept while the
	// toolkit's index stays chosen.
	settings = store.Current()
	settings.Toolkit = ports.ToolkitSettings{URL: "https://toolkit.example.com"}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	if err := service.SetStore(wails.KnowledgeStoreView{Kind: ports.KleiaToolkit}); err != nil {
		t.Fatal(err)
	}
	if at := store.Current().Knowledge.Store.ConsentedAt; !at.Equal(now) {
		t.Fatalf("consent %v", at)
	}
	now = now.Add(time.Hour)
	if err := service.SetStore(wails.KnowledgeStoreView{Kind: ports.KleiaToolkit}); err != nil {
		t.Fatal(err)
	}
	if at := store.Current().Knowledge.Store.ConsentedAt; !at.Equal(now.Add(-time.Hour)) {
		t.Errorf("the consent was not kept: %v", at)
	}
}

func TestTheToolkitStoreIsTestedByTheGateway(t *testing.T) {
	var tested []ports.KnowledgeStore
	service, store := newStoreService(t, wails.KnowledgeDeps{CheckStore: func(_ context.Context, store ports.KnowledgeStore) error {
		tested = append(tested, store)
		return errcode.New(errcode.KnowledgeStoreNotHosted, "id", ports.KleiaToolkit)
	}})
	// A Qdrant key saved for another address does not stop the toolkit's
	// test: the toolkit has no store key.
	settings := store.Current()
	settings.Knowledge.Store.APIKey, settings.Knowledge.Store.APIKeyFor = "provider/qdrant", "http://elsewhere:6334"
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	err := service.TestStore(context.Background(), wails.KnowledgeStoreView{Kind: ports.KleiaToolkit, APIKey: "typed"})
	wantStoreCode(t, err, errcode.KnowledgeStoreNotHosted)
	if len(tested) != 1 || tested[0].Provider != ports.KleiaToolkit || tested[0].URL != "" {
		t.Errorf("tested %+v", tested)
	}
}

func TestTheSectionShowsTheToolkitStore(t *testing.T) {
	progress := knowledge.Progress{State: knowledge.Failed, Error: errcode.KnowledgeStoreNotHosted}
	service, store := newStoreService(t, wails.KnowledgeDeps{Progress: func() knowledge.Progress { return progress }})
	settings := store.Current()
	settings.Toolkit = ports.ToolkitSettings{URL: "https://toolkit.example.com"}
	consent := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	settings.Knowledge.Store = ports.KnowledgeStore{
		CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit}, ConsentedAt: consent,
		APIKey: "provider/qdrant", APIKeyFor: "http://elsewhere:6334",
	}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	view, err := service.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := wails.KnowledgeStoreStateView{
		Kind: ports.KleiaToolkit, URL: "https://toolkit.example.com", Remote: true, ConsentedAt: consent,
		Error: string(errcode.KnowledgeStoreNotHosted),
	}
	if view.Store != want {
		t.Errorf("store %+v, want %+v", view.Store, want)
	}
	// A failure of the listing comes first; an embedder's is not the store's.
	progress = knowledge.Progress{State: knowledge.Failed, Error: errcode.KnowledgeEmbedderUnavailable}
	if view, _ := service.Get(context.Background()); view.Store.Error != "" {
		t.Errorf("the embedder's failure shown with the store: %+v", view.Store)
	}
}

func TestANewToolkitAddressMovesTheStoresConsent(t *testing.T) {
	service, store, _ := newToolkitService(t, func(settings *ports.Settings) {
		usingTheToolkit(settings)
		settings.Knowledge.Store = ports.KnowledgeStore{
			CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit}, ConsentedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
	})
	if view := service.View(); !slices.Equal(view.Capabilities, []string{"transcription", "document_analysis", "embedding", "vector_store"}) {
		t.Fatalf("capabilities %v", view.Capabilities)
	}
	if err := service.Set(wails.ToolkitChoiceView{URL: "https://new.example.com", Consent: true}); err != nil {
		t.Fatal(err)
	}
	if at := store.Current().Knowledge.Store.ConsentedAt; !at.Equal(time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("consent %v", at)
	}
	if err := service.Set(wails.ToolkitChoiceView{URL: ""}); err != nil {
		t.Fatal(err)
	}
	if at := store.Current().Knowledge.Store.ConsentedAt; !at.IsZero() {
		t.Errorf("consent kept on loopback: %v", at)
	}
}
