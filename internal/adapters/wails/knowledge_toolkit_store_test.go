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
	svc, store := newStoreService(t, wails.KnowledgeDeps{Secrets: memSecrets{}, Now: func() time.Time { return now }})
	s := store.Current()
	s.Knowledge.Store = ports.KnowledgeStore{
		CapabilityChoice: ports.CapabilityChoice{Provider: ports.KnowledgeStoreQdrant}, URL: "http://qdrant.lan:6334",
		APIKey: "provider/qdrant", APIKeyFor: "http://qdrant.lan:6334", Collection: "mine",
	}
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	// On this computer: no consent.
	if err := svc.SetStore(wails.KnowledgeStoreView{Kind: ports.KleiaToolkit, URL: "http://ignored", Collection: "x", Trusted: true}); err != nil {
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
	s = store.Current()
	s.Toolkit = ports.ToolkitSettings{URL: "https://toolkit.example.com"}
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetStore(wails.KnowledgeStoreView{Kind: ports.KleiaToolkit}); err != nil {
		t.Fatal(err)
	}
	if at := store.Current().Knowledge.Store.ConsentedAt; !at.Equal(now) {
		t.Fatalf("consent %v", at)
	}
	now = now.Add(time.Hour)
	if err := svc.SetStore(wails.KnowledgeStoreView{Kind: ports.KleiaToolkit}); err != nil {
		t.Fatal(err)
	}
	if at := store.Current().Knowledge.Store.ConsentedAt; !at.Equal(now.Add(-time.Hour)) {
		t.Errorf("the consent was not kept: %v", at)
	}
}

func TestTheToolkitStoreIsTestedByTheGateway(t *testing.T) {
	var tested []ports.KnowledgeStore
	svc, store := newStoreService(t, wails.KnowledgeDeps{CheckStore: func(_ context.Context, s ports.KnowledgeStore) error {
		tested = append(tested, s)
		return errcode.New(errcode.KnowledgeStoreNotHosted, "id", ports.KleiaToolkit)
	}})
	// A Qdrant key saved for another address does not stop the toolkit's
	// test: the toolkit has no store key.
	s := store.Current()
	s.Knowledge.Store.APIKey, s.Knowledge.Store.APIKeyFor = "provider/qdrant", "http://elsewhere:6334"
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	err := svc.TestStore(context.Background(), wails.KnowledgeStoreView{Kind: ports.KleiaToolkit, APIKey: "typed"})
	wantStoreCode(t, err, errcode.KnowledgeStoreNotHosted)
	if len(tested) != 1 || tested[0].Provider != ports.KleiaToolkit || tested[0].URL != "" {
		t.Errorf("tested %+v", tested)
	}
}

func TestTheSectionShowsTheToolkitStore(t *testing.T) {
	progress := knowledge.Progress{State: knowledge.Failed, Error: errcode.KnowledgeStoreNotHosted}
	svc, store := newStoreService(t, wails.KnowledgeDeps{Progress: func() knowledge.Progress { return progress }})
	s := store.Current()
	s.Toolkit = ports.ToolkitSettings{URL: "https://toolkit.example.com"}
	consent := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.Knowledge.Store = ports.KnowledgeStore{
		CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit}, ConsentedAt: consent,
		APIKey: "provider/qdrant", APIKeyFor: "http://elsewhere:6334",
	}
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	v, err := svc.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := wails.KnowledgeStoreStateView{
		Kind: ports.KleiaToolkit, URL: "https://toolkit.example.com", Remote: true, ConsentedAt: consent,
		Error: string(errcode.KnowledgeStoreNotHosted),
	}
	if v.Store != want {
		t.Errorf("store %+v, want %+v", v.Store, want)
	}
	// A failure of the listing comes first; an embedder's is not the store's.
	progress = knowledge.Progress{State: knowledge.Failed, Error: errcode.KnowledgeEmbedderUnavailable}
	if v, _ := svc.Get(context.Background()); v.Store.Error != "" {
		t.Errorf("the embedder's failure shown with the store: %+v", v.Store)
	}
}

func TestANewToolkitAddressMovesTheStoresConsent(t *testing.T) {
	svc, store, _ := newToolkitService(t, func(s *ports.Settings) {
		usingTheToolkit(s)
		s.Knowledge.Store = ports.KnowledgeStore{
			CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit}, ConsentedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
	})
	if v := svc.View(); !slices.Equal(v.Capabilities, []string{"transcription", "document_analysis", "embedding", "vector_store"}) {
		t.Fatalf("capabilities %v", v.Capabilities)
	}
	if err := svc.Set(wails.ToolkitChoiceView{URL: "https://new.example.com", Consent: true}); err != nil {
		t.Fatal(err)
	}
	if at := store.Current().Knowledge.Store.ConsentedAt; !at.Equal(time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("consent %v", at)
	}
	if err := svc.Set(wails.ToolkitChoiceView{URL: ""}); err != nil {
		t.Fatal(err)
	}
	if at := store.Current().Knowledge.Store.ConsentedAt; !at.IsZero() {
		t.Errorf("consent kept on loopback: %v", at)
	}
}
