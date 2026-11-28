package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	pb "github.com/qdrant/go-client/qdrant"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/easycraft/kleia/internal/adapters/qdrant"
	"github.com/easycraft/kleia/internal/adapters/qdrant/qdranttest"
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
	down := qdranttest.Stub(nil)
	_ = down.Close()
	k := &knowledgeEngine{local: local, index: &storeIndex{current: local}, dial: down.DialOptions(), secrets: keychain{"provider/qdrant": "k"}}
	k.remember(ports.Settings{})
	if k.index.get() != ports.KnowledgeIndex(local) {
		t.Fatal("the local store does not use the local index")
	}

	remote := ports.KnowledgeStore{CapabilityChoice: ports.CapabilityChoice{Provider: ports.KnowledgeStoreQdrant},
		URL: qdranttest.URL, Collection: "kleia", APIKey: "provider/qdrant"}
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
	if err := first.Close(); err == nil {
		t.Fatal("the replaced index is left open")
	}
	second := k.index.get()

	if !k.remember(ports.Settings{}) || k.index.get() != ports.KnowledgeIndex(local) {
		t.Fatal("back to the local store: want the local index and a new pass")
	}
	if err := second.(*qdrant.Index).Close(); err == nil {
		t.Fatal("the replaced index is left open")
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

// keyRecorder is a stub Qdrant recording the api-key of every call; it
// reports version 1.12.0 and holds no collection.
type keyRecorder struct {
	*qdranttest.Server
	mu   sync.Mutex
	keys []string
}

func newKeyRecorder(t *testing.T) *keyRecorder {
	t.Helper()
	r := &keyRecorder{}
	r.Server = qdranttest.Stub(func(ctx context.Context, method string, _ proto.Message) (proto.Message, error) {
		r.mu.Lock()
		r.keys = append(r.keys, qdranttest.APIKey(ctx))
		r.mu.Unlock()
		if method == "/qdrant.Qdrant/HealthCheck" {
			return &pb.HealthCheckReply{Version: "1.12.0"}, nil
		}
		return nil, status.Error(codes.NotFound, "no collection")
	})
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func (r *keyRecorder) sent() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.keys...)
}

func TestCheckStoreUsesTheTypedKey(t *testing.T) {
	srv := newKeyRecorder(t)
	k := &knowledgeEngine{dial: srv.DialOptions(), secrets: keychain{}}
	store := ports.KnowledgeStore{CapabilityChoice: ports.CapabilityChoice{Provider: ports.KnowledgeStoreQdrant},
		URL: qdranttest.URL, Collection: "kleia", APIKey: "provider/qdrant"}
	if code := codeOf(k.checkStore(context.Background(), store)); code != errcode.SettingsProviderKeyMissing {
		t.Fatalf("no key anywhere: %s", code)
	}
	svc := wails.NewKnowledgeService(wails.KnowledgeDeps{Store: memSettings{}, CheckStore: k.checkStore})
	if err := svc.TestStore(context.Background(), wails.KnowledgeStoreView{Kind: "qdrant", URL: qdranttest.URL, APIKey: "typed"}); err != nil {
		t.Fatal(err)
	}
	if keys := srv.sent(); len(keys) != 2 || keys[0] != "typed" || keys[1] != "typed" {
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
	// An address saved before it was checked, with a path: the index
	// refuses it, and that is the store's failure, not the embedder's.
	k := &knowledgeEngine{}
	x := k.indexFor(ports.KnowledgeStore{CapabilityChoice: ports.CapabilityChoice{Provider: "qdrant"}, URL: "https://host/qdrant"})
	_, err := x.Sources(context.Background())
	if c, ok := knowledge.StoreFailure(err); !ok || c.Code != errcode.SettingsInvalidURL || knowledgeCode(err) != errcode.SettingsInvalidURL {
		t.Fatalf("address with a path: %v", err)
	}
}

// memSettings is a settings store of the default settings.
type memSettings struct{}

func (memSettings) Current() ports.Settings   { return ports.Settings{} }
func (memSettings) Save(ports.Settings) error { return nil }

// TestStoreKeyNeverReachesAnotherHost: a key saved for one address is not
// sent to another; the store fails as if it had no key.
func TestStoreKeyNeverReachesAnotherHost(t *testing.T) {
	srv := newKeyRecorder(t)
	k := &knowledgeEngine{index: &storeIndex{}, dial: srv.DialOptions(), secrets: keychain{"provider/qdrant": "secret"}}
	t.Cleanup(func() { closeIndex(k.index.get()) })
	store := ports.KnowledgeStore{CapabilityChoice: ports.CapabilityChoice{Provider: ports.KnowledgeStoreQdrant},
		URL: qdranttest.URL, Collection: "kleia", APIKey: "provider/qdrant", APIKeyFor: "https://other.example:6334"}
	k.remember(withStore(store))
	_, err := k.index.Sources(context.Background())
	if keys := srv.sent(); codeOf(err) != errcode.SettingsProviderKeyMissing || knowledgeCode(err) != errcode.SettingsProviderKeyMissing || len(keys) != 0 {
		t.Fatalf("error %v, keys sent %v", err, keys)
	}
	if code := codeOf(k.checkStore(context.Background(), store)); code != errcode.SettingsProviderKeyMissing || len(srv.sent()) != 0 {
		t.Fatalf("check: %s, keys sent %v", code, srv.sent())
	}
	store.APIKeyFor = qdranttest.URL
	k.remember(withStore(store))
	if _, err := k.index.Sources(context.Background()); err != nil || len(srv.sent()) != 1 || srv.sent()[0] != "secret" {
		t.Fatalf("the key of this address: %v, keys sent %v", err, srv.sent())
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
	k := &knowledgeEngine{index: index, indexer: indexer, secrets: keychain{}}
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
