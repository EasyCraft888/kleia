package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/qdrant"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

type keychain map[ports.SecretRef]string

func (k keychain) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	v, ok := k[ref]
	if !ok {
		return "", ports.ErrSecretNotFound
	}
	return v, nil
}

func codeOf(err error) errcode.Code {
	if c, ok := errcode.As(err); ok {
		return c.Code
	}
	return ""
}

func withStore(s ports.KnowledgeStore) ports.Settings {
	return ports.Settings{Knowledge: ports.KnowledgeSettings{Store: s}}
}

// TestStoreSwapsTheIndex: choosing another store swaps the index of the
// indexer and of knowledge.search before the pass the save starts; the
// previous store is left untouched; a remote store that fails is never
// replaced by the local index.
func TestStoreSwapsTheIndex(t *testing.T) {
	ctx := context.Background()
	local, err := sqlite.OpenKnowledge(ctx, filepath.Join(t.TempDir(), "knowledge.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = local.Close() })
	emb := embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 8})
	if _, err := local.SetModel(ctx, emb.Model()); err != nil {
		t.Fatal(err)
	}
	vectors, _ := emb.Embed(ctx, ports.EmbedDocument, []string{"budget"})
	src := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeFile, Ref: "/notes/budget.md"}, Fingerprint: "f"}
	if err := local.Upsert(ctx, src, []ports.KnowledgeChunk{{Text: "budget", Vector: vectors[0]}}); err != nil {
		t.Fatal(err)
	}
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	k := &knowledgeEngine{local: local, index: &storeIndex{current: local}, client: qdrantClient(), secrets: keychain{"provider/qdrant": "k"}}
	k.remember(ports.Settings{})
	if k.index.get() != ports.KnowledgeIndex(local) {
		t.Fatal("the local store does not use the local index")
	}

	remote := ports.KnowledgeStore{CapabilityChoice: ports.CapabilityChoice{Provider: ports.KnowledgeStoreQdrant},
		URL: down.URL, Collection: "kleia", APIKey: "provider/qdrant"}
	if !k.remember(withStore(remote)) {
		t.Fatal("another store: want a new pass")
	}
	first, ok := k.index.get().(*qdrant.Index)
	if !ok {
		t.Fatalf("the Qdrant store uses %T", k.index.get())
	}
	search := knowledge.NewSearch(knowledge.SearchDeps{Index: k.index, Embedder: func() (ports.Embedder, error) { return emb, nil }})
	if _, err := search.Run(ctx, json.RawMessage(`{"query":"budget"}`)); err == nil || err.Error() != string(errcode.KnowledgeStoreUnreachable) {
		t.Fatalf("search on an unreachable store: %v, want knowledge.store_unreachable and no local result", err)
	}

	trusted := remote
	trusted.Trusted = true
	if k.remember(withStore(trusted)) || k.index.get() != ports.KnowledgeIndex(first) {
		t.Fatal("trusted is no input of the index")
	}
	k.written("provider/qdrant")
	if !k.remember(withStore(trusted)) || k.index.get() == ports.KnowledgeIndex(first) {
		t.Fatal("a new key of the store: want a new index and a new pass")
	}

	if !k.remember(ports.Settings{}) || k.index.get() != ports.KnowledgeIndex(local) {
		t.Fatal("back to the local store: want the local index and a new pass")
	}
	if got, err := local.Sources(ctx); err != nil || len(got) != 1 || got[0].Ref != src.Ref {
		t.Fatalf("the local index changed while away: %+v, %v", got, err)
	}

	broken := remote
	broken.APIKey = "not a reference"
	k.remember(withStore(broken))
	if _, err := k.index.Sources(ctx); err == nil {
		t.Fatal("a store that cannot be opened must fail, not fall back")
	}
	for _, call := range []error{
		func() error { _, err := k.index.SetModel(ctx, emb.Model()); return err }(),
		func() error { _, err := k.index.Model(ctx); return err }(),
		k.index.Upsert(ctx, src, nil),
		func() error { _, err := k.index.Search(ctx, ports.KnowledgeQuery{Text: "a"}); return err }(),
		k.index.Forget(ctx, src.KnowledgeRef),
	} {
		if call == nil {
			t.Fatal("a store that cannot be opened answered")
		}
	}
}

func TestQdrantClientTimeouts(t *testing.T) {
	c := qdrantClient()
	tr, ok := c.Transport.(*http.Transport)
	if c.Timeout != qdrantRequestTimeout || !ok || tr.TLSHandshakeTimeout != qdrantDialTimeout {
		t.Fatalf("client %+v", c)
	}
}

func TestCheckStoreUsesTheTypedKey(t *testing.T) {
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("api-key"))
		if r.URL.Path == "/" {
			_, _ = w.Write([]byte(`{"version":"1.12.0"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	k := &knowledgeEngine{client: srv.Client(), secrets: keychain{}}
	store := ports.KnowledgeStore{CapabilityChoice: ports.CapabilityChoice{Provider: ports.KnowledgeStoreQdrant},
		URL: srv.URL, Collection: "kleia", APIKey: "provider/qdrant"}
	if code := codeOf(k.checkStore(context.Background(), store)); code != errcode.SettingsProviderKeyMissing {
		t.Fatalf("no key anywhere: %s", code)
	}
	svc := wails.NewKnowledgeService(wails.KnowledgeDeps{Store: memSettings{}, CheckStore: k.checkStore})
	if err := svc.TestStore(context.Background(), wails.KnowledgeStoreView{Kind: "qdrant", URL: srv.URL, APIKey: "typed"}); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0] != "typed" || keys[1] != "typed" {
		t.Fatalf("keys sent %v", keys)
	}
	bad := store
	bad.URL = "ftp://x"
	if err := k.checkStore(context.Background(), bad); codeOf(err) != errcode.SettingsInvalidURL {
		t.Fatalf("invalid address: %v", err)
	}
}

func TestKnowledgeCodeKeepsTheStoreCodes(t *testing.T) {
	if got := knowledgeCode(errcode.New(errcode.KnowledgeStoreForeignCollection)); got != errcode.KnowledgeStoreForeignCollection {
		t.Fatalf("store code %s", got)
	}
	if got := knowledgeCode(errors.New("boom")); got != errcode.KnowledgeEmbedderUnavailable {
		t.Fatalf("other code %s", got)
	}
}

// memSettings is a settings store of the default settings.
type memSettings struct{}

func (memSettings) Current() ports.Settings   { return ports.Settings{} }
func (memSettings) Save(ports.Settings) error { return nil }

// TestStoreKeyNeverReachesAnotherHost: a key saved for one address is not
// sent to another; the store fails as if it had no key.
func TestStoreKeyNeverReachesAnotherHost(t *testing.T) {
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("api-key"))
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	k := &knowledgeEngine{index: &storeIndex{}, client: srv.Client(), secrets: keychain{"provider/qdrant": "secret"}}
	store := ports.KnowledgeStore{CapabilityChoice: ports.CapabilityChoice{Provider: ports.KnowledgeStoreQdrant},
		URL: srv.URL, Collection: "kleia", APIKey: "provider/qdrant", APIKeyFor: "https://other.example:6333"}
	k.remember(withStore(store))
	_, err := k.index.Sources(context.Background())
	if codeOf(err) != errcode.SettingsProviderKeyMissing || knowledgeCode(err) != errcode.SettingsProviderKeyMissing || len(keys) != 0 {
		t.Fatalf("error %v, keys sent %v", err, keys)
	}
	if code := codeOf(k.checkStore(context.Background(), store)); code != errcode.SettingsProviderKeyMissing || len(keys) != 0 {
		t.Fatalf("check: %s, keys sent %v", code, keys)
	}
	store.APIKeyFor = srv.URL
	k.remember(withStore(store))
	if _, err := k.index.Sources(context.Background()); err != nil || len(keys) != 1 || keys[0] != "secret" {
		t.Fatalf("the key of this address: %v, keys sent %v", err, keys)
	}
}

// blockingIndex is an index whose Sources waits for the pass to be
// cancelled.
type blockingIndex struct {
	unavailableIndex
	listing chan struct{}
}

func (b blockingIndex) SetModel(context.Context, ports.EmbeddingModel) (bool, error) {
	return false, nil
}

func (b blockingIndex) Sources(ctx context.Context) ([]ports.KnowledgeSource, error) {
	close(b.listing)
	<-ctx.Done()
	return nil, ctx.Err()
}

// TestStoreSwapCancelsTheRunningPass: the pass of the old store is
// cancelled before the index is swapped.
func TestStoreSwapCancelsTheRunningPass(t *testing.T) {
	old := blockingIndex{unavailableIndex: unavailableIndex{err: errors.New("unused")}, listing: make(chan struct{})}
	index := &storeIndex{current: old}
	emb := embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 8})
	indexer := knowledge.New(knowledge.Deps{
		Index: index, Embedder: func() (ports.Embedder, error) { return emb, nil }, Sources: func() []scope.FileSource { return nil },
	})
	k := &knowledgeEngine{index: index, indexer: indexer, client: qdrantClient(), secrets: keychain{}}
	done := make(chan error, 1)
	go func() { done <- indexer.Run(context.Background()) }()
	<-old.listing
	k.remember(withStore(ports.KnowledgeStore{CapabilityChoice: ports.CapabilityChoice{Provider: ports.KnowledgeStoreQdrant},
		URL: "http://127.0.0.1:1", Collection: "kleia"}))
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("pass ended with %v, want cancelled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the pass of the old store was not cancelled")
	}
	if _, ok := index.get().(*qdrant.Index); !ok {
		t.Fatalf("index %T after the swap", index.get())
	}
}

// TestMailChangesStartAPass: an email source, or an email account, that
// changes is an input of the indexer (ADR 0068); another module is not.
func TestMailChangesStartAPass(t *testing.T) {
	k := &knowledgeEngine{index: &storeIndex{}}
	k.remember(ports.Settings{})
	withMail := ports.Settings{Knowledge: ports.KnowledgeSettings{Scopes: []ports.KnowledgeScope{{ID: "d", Name: "D",
		Sources: []ports.KnowledgeScopeSource{{Kind: ports.KnowledgeEmail, Ref: "work"}}}}}}
	if !k.remember(withMail) {
		t.Error("a new email source starts no pass")
	}
	withMail.Modules = map[string]ports.ModuleConfig{email.ID: {Enabled: true, Accounts: map[string]ports.AccountConfig{"work": {Kind: email.KindIMAPSMTP}}}}
	if !k.remember(withMail) {
		t.Error("a new email account starts no pass")
	}
	withMail.Modules["notes"] = ports.ModuleConfig{Enabled: true}
	if k.remember(withMail) {
		t.Error("another module starts a pass")
	}
}
