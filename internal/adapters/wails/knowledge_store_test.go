package wails_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

func newStoreService(t *testing.T, deps wails.KnowledgeDeps) (*wails.KnowledgeService, *yamlconfig.Store) {
	t.Helper()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	deps.Store = store
	if deps.Indexed == nil {
		deps.Indexed = func(context.Context) ([]ports.KnowledgeSource, error) { return nil, nil }
	}
	if deps.Progress == nil {
		deps.Progress = func() knowledge.Progress { return knowledge.Progress{State: knowledge.Idle} }
	}
	return wails.NewKnowledgeService(deps), store
}

func wantStoreCode(t *testing.T, err error, code errcode.Code) {
	t.Helper()
	if c, ok := errcode.As(err); !ok || c.Code != code {
		t.Fatalf("error %v, want %s", err, code)
	}
}

func TestKnowledgeStoreChoice(t *testing.T) {
	keys := memSecrets{}
	svc, store := newStoreService(t, wails.KnowledgeDeps{Secrets: keys})
	wantStoreCode(t, svc.SetStore(wails.KnowledgeStoreView{Kind: "milvus", URL: "http://x"}), errcode.SettingsUnknownProvider)
	wantStoreCode(t, svc.SetStore(wails.KnowledgeStoreView{Kind: "qdrant"}), errcode.SettingsInvalidURL)
	// The index dials host:port: an address with a path or a query is
	// refused at save, not saved then failing at the first pass.
	for _, u := range []string{"https://host/qdrant", "http://host:6334/?api=1"} {
		wantStoreCode(t, svc.SetStore(wails.KnowledgeStoreView{Kind: "qdrant", URL: u}), errcode.SettingsInvalidURL)
	}
	if !store.Current().Knowledge.Store.Local() {
		t.Fatal("an address with a path was saved")
	}
	if err := svc.SetStoreKey(context.Background(), "  qd-key "); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetStore(wails.KnowledgeStoreView{Kind: "qdrant", URL: "http://localhost:6333/", Collection: "  "}); err != nil {
		t.Fatal(err)
	}
	got := store.Current().Knowledge.Store
	if got.Provider != "qdrant" || got.URL != "http://localhost:6333" || got.Collection != "kleia" || got.APIKey != "provider/qdrant" ||
		!got.ConsentedAt.IsZero() || keys["provider/qdrant"] != "qd-key" {
		t.Fatalf("store %+v, keys %v", got, keys)
	}
	// Back to the local index: the key reference stays for a later switch.
	if err := svc.SetStore(wails.KnowledgeStoreView{}); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Knowledge.Store; !got.Local() || got.APIKey != "provider/qdrant" || got.URL != "" {
		t.Fatalf("local store %+v", got)
	}
}

func TestKnowledgeStoreKeyNeedsAKeychain(t *testing.T) {
	svc, _ := newStoreService(t, wails.KnowledgeDeps{})
	wantStoreCode(t, svc.SetStoreKey(context.Background(), "k"), errcode.SettingsKeychainUnavailable)
}

// The key is sent to the address it was typed for only; an empty key
// deletes it.
func TestKnowledgeStoreKeyIsBoundToItsAddress(t *testing.T) {
	ctx := context.Background()
	keys := memSecrets{}
	var checked int
	svc, store := newStoreService(t, wails.KnowledgeDeps{Secrets: keys, CheckStore: func(context.Context, ports.KnowledgeStore) error {
		checked++
		return nil
	}})
	// A key typed before any address is bound to the first one.
	if err := svc.SetStoreKey(ctx, "k1"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetStore(wails.KnowledgeStoreView{Kind: "qdrant", URL: "https://a.example:6333"}); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Knowledge.Store; got.APIKeyFor != "https://a.example:6333" {
		t.Fatalf("store %+v", got)
	}
	// Another host: the saved key is not reused.
	if err := svc.SetStore(wails.KnowledgeStoreView{Kind: "qdrant", URL: "https://b.example"}); err != nil {
		t.Fatal(err)
	}
	if v, _ := svc.Get(ctx); v.Store.Error != string(errcode.SettingsProviderKeyMissing) {
		t.Fatalf("store state %+v, want the key missing", v.Store)
	}
	wantStoreCode(t, svc.TestStore(ctx, wails.KnowledgeStoreView{Kind: "qdrant", URL: "https://b.example"}), errcode.SettingsProviderKeyMissing)
	if checked != 0 {
		t.Fatal("the key of another address was tested")
	}
	if err := svc.TestStore(ctx, wails.KnowledgeStoreView{Kind: "qdrant", URL: "https://a.example:6333/"}); err != nil || checked != 1 {
		t.Fatalf("the key's own address: %v, %d", err, checked)
	}
	if err := svc.SetStoreKey(ctx, "k2"); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Knowledge.Store; got.APIKeyFor != "https://b.example" || keys["provider/qdrant"] != "k2" {
		t.Fatalf("store %+v, keys %v", got, keys)
	}
	if v, _ := svc.Get(ctx); v.Store.Error != "" {
		t.Fatalf("store state %+v", v.Store)
	}
	// Clearing the key deletes it: the store is reached without one.
	if err := svc.SetStoreKey(ctx, " "); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Knowledge.Store; got.APIKey != "" || got.APIKeyFor != "" || len(keys) != 0 {
		t.Fatalf("store %+v, keys %v", got, keys)
	}
	if err := svc.SetStoreKey(ctx, ""); err != nil {
		t.Fatalf("clearing no key: %v", err)
	}
}

// Get lists a remote store's sources within a bound: a server that does
// not answer shows its code with the store, and the section stays usable.
func TestKnowledgeGetIsBoundedOnARemoteStore(t *testing.T) {
	listing := func(ctx context.Context) ([]ports.KnowledgeSource, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	svc, _ := newStoreService(t, wails.KnowledgeDeps{Indexed: listing})
	if err := svc.SetStore(wails.KnowledgeStoreView{Kind: "qdrant", URL: "http://localhost:6333"}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	v, err := svc.Get(context.Background())
	if err != nil || v.Store.Error != string(errcode.KnowledgeStoreUnreachable) || time.Since(start) > 10*time.Second {
		t.Fatalf("view %+v, %v after %s", v.Store, err, time.Since(start))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := svc.Get(ctx); err == nil {
		t.Fatal("a cancelled call answered")
	}
	failing, _ := newStoreService(t, wails.KnowledgeDeps{Indexed: func(context.Context) ([]ports.KnowledgeSource, error) {
		return nil, errcode.Wrap(errcode.KnowledgeStoreUnauthorized, ports.ErrKnowledgeStoreUnauthorized)
	}})
	_ = failing.SetStore(wails.KnowledgeStoreView{Kind: "qdrant", URL: "http://localhost:6333"})
	if v, _ := failing.Get(context.Background()); v.Store.Error != string(errcode.KnowledgeStoreUnauthorized) {
		t.Fatalf("view %+v", v.Store)
	}
	other, _ := newStoreService(t, wails.KnowledgeDeps{Indexed: func(context.Context) ([]ports.KnowledgeSource, error) {
		return nil, errors.New("odd")
	}})
	_ = other.SetStore(wails.KnowledgeStoreView{Kind: "qdrant", URL: "http://localhost:6333"})
	if v, _ := other.Get(context.Background()); v.Store.Error != string(errcode.KnowledgeStoreUnreachable) {
		t.Fatalf("view %+v", v.Store)
	}
}

func TestKnowledgeTestStore(t *testing.T) {
	var checked []ports.KnowledgeStore
	var typed []string
	svc, store := newStoreService(t, wails.KnowledgeDeps{CheckStore: func(ctx context.Context, s ports.KnowledgeStore) error {
		checked = append(checked, s)
		key, _ := wails.TypedStoreKey(ctx)
		typed = append(typed, key)
		return errcode.New(errcode.KnowledgeStoreUnauthorized)
	}})
	if err := svc.TestStore(context.Background(), wails.KnowledgeStoreView{}); err != nil || len(checked) != 0 {
		t.Fatalf("the local index is not tested: %v", err)
	}
	wantStoreCode(t, svc.TestStore(context.Background(), wails.KnowledgeStoreView{Kind: "qdrant", URL: "ftp://x"}), errcode.SettingsInvalidURL)
	wantStoreCode(t, svc.TestStore(context.Background(), wails.KnowledgeStoreView{Kind: "qdrant", URL: "https://host/qdrant"}), errcode.SettingsInvalidURL)
	wantStoreCode(t, svc.TestStore(context.Background(), wails.KnowledgeStoreView{Kind: "qdrant", URL: "https://q.example", APIKey: "typed"}),
		errcode.KnowledgeStoreUnauthorized)
	wantStoreCode(t, svc.TestStore(context.Background(), wails.KnowledgeStoreView{Kind: "qdrant", URL: "https://q.example"}),
		errcode.KnowledgeStoreUnauthorized)
	if len(checked) != 2 || checked[0].APIKey != "provider/qdrant" || typed[0] != "typed" || checked[1].APIKey != "" || typed[1] != "" {
		t.Fatalf("checked %+v, typed %v", checked, typed)
	}
	if !store.Current().Knowledge.Store.Local() {
		t.Fatal("a test saved the store")
	}
	untested, _ := newStoreService(t, wails.KnowledgeDeps{})
	wantStoreCode(t, untested.TestStore(context.Background(), wails.KnowledgeStoreView{Kind: "qdrant", URL: "https://q.example"}),
		errcode.KnowledgeStoreUnreachable)
}

func TestKnowledgeStoreStateShowsTheStoreError(t *testing.T) {
	progress := knowledge.Progress{State: knowledge.Failed, Error: errcode.KnowledgeStoreUnreachable}
	indexErr := errors.New("down")
	svc, _ := newStoreService(t, wails.KnowledgeDeps{
		Indexed:  func(context.Context) ([]ports.KnowledgeSource, error) { return nil, indexErr },
		Progress: func() knowledge.Progress { return progress },
	})
	if _, err := svc.Get(context.Background()); err == nil {
		t.Fatal("a failure of the local index is hidden")
	}
	indexErr = nil
	if err := svc.SetStore(wails.KnowledgeStoreView{Kind: "qdrant", URL: "https://q.example", Trusted: true}); err != nil {
		t.Fatal(err)
	}
	v, err := svc.Get(context.Background())
	if err != nil || v.Store.Kind != "qdrant" || !v.Store.Trusted || v.Store.Error != "knowledge.store_unreachable" || !v.Store.ConsentedAt.IsZero() {
		t.Fatalf("view %+v, %v: a failing remote store keeps the section usable and shows its error", v.Store, err)
	}
	progress.Error = errcode.SettingsKeychainUnavailable
	if v, _ := svc.Get(context.Background()); v.Store.Error != string(errcode.SettingsKeychainUnavailable) {
		t.Fatalf("a key that cannot be read is not shown with the store: %+v", v.Store)
	}
	progress.Error = errcode.KnowledgeEmbedderUnavailable
	if v, _ := svc.Get(context.Background()); v.Store.Error != "" {
		t.Fatalf("an embedder failure shown with the store: %+v", v.Store)
	}
}
