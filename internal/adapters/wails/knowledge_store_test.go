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

func newStoreService(t *testing.T, dependencies wails.KnowledgeDeps) (*wails.KnowledgeService, *yamlconfig.Store) {
	t.Helper()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	dependencies.Store = store
	if dependencies.Indexed == nil {
		dependencies.Indexed = func(context.Context) ([]ports.KnowledgeSource, error) { return nil, nil }
	}
	if dependencies.Progress == nil {
		dependencies.Progress = func() knowledge.Progress { return knowledge.Progress{State: knowledge.Idle} }
	}
	return wails.NewKnowledgeService(dependencies), store
}

func wantStoreCode(t *testing.T, err error, code errcode.Code) {
	t.Helper()
	if coded, ok := errcode.As(err); !ok || coded.Code != code {
		t.Fatalf("error %v, want %s", err, code)
	}
}

// toolkitStore is the form choosing the Kleia toolkit's index.
var toolkitStore = wails.KnowledgeStoreView{Kind: ports.KleiaToolkit}

func TestKnowledgeStoreChoice(t *testing.T) {
	service, store := newStoreService(t, wails.KnowledgeDeps{})
	// A Qdrant server of the user's is no longer a store (ADR 0086).
	for _, kind := range []string{"milvus", "qdrant"} {
		wantStoreCode(t, service.SetStore(wails.KnowledgeStoreView{Kind: kind}), errcode.SettingsUnknownProvider)
	}
	if !store.Current().Knowledge.Store.Local() {
		t.Fatal("an unknown store was saved")
	}
	if err := service.SetStore(toolkitStore); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Knowledge.Store; got.Provider != ports.KleiaToolkit || !got.ConsentedAt.IsZero() {
		t.Fatalf("store %+v", got)
	}
	if err := service.SetStore(wails.KnowledgeStoreView{}); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Knowledge.Store; !got.Local() {
		t.Fatalf("local store %+v", got)
	}
}

// Get lists a remote store's sources within a bound: a server that does
// not answer shows its code with the store, and the section stays usable.
func TestKnowledgeGetIsBoundedOnARemoteStore(t *testing.T) {
	listing := func(ctx context.Context) ([]ports.KnowledgeSource, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	service, _ := newStoreService(t, wails.KnowledgeDeps{Indexed: listing})
	if err := service.SetStore(toolkitStore); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	view, err := service.Get(context.Background())
	if err != nil || view.Store.Error != string(errcode.KnowledgeStoreUnreachable) || time.Since(start) > 10*time.Second {
		t.Fatalf("view %+v, %v after %s", view.Store, err, time.Since(start))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := service.Get(ctx); err == nil {
		t.Fatal("a cancelled call answered")
	}
	failing, _ := newStoreService(t, wails.KnowledgeDeps{Indexed: func(context.Context) ([]ports.KnowledgeSource, error) {
		return nil, errcode.Wrap(errcode.KnowledgeStoreUnauthorized, ports.ErrKnowledgeStoreUnauthorized)
	}})
	_ = failing.SetStore(toolkitStore)
	if view, _ := failing.Get(context.Background()); view.Store.Error != string(errcode.KnowledgeStoreUnauthorized) {
		t.Fatalf("view %+v", view.Store)
	}
	other, _ := newStoreService(t, wails.KnowledgeDeps{Indexed: func(context.Context) ([]ports.KnowledgeSource, error) {
		return nil, errors.New("odd")
	}})
	_ = other.SetStore(toolkitStore)
	if view, _ := other.Get(context.Background()); view.Store.Error != string(errcode.KnowledgeStoreUnreachable) {
		t.Fatalf("view %+v", view.Store)
	}
}

func TestKnowledgeTestStore(t *testing.T) {
	var checked int
	service, store := newStoreService(t, wails.KnowledgeDeps{CheckStore: func(context.Context) error {
		checked++
		return errcode.New(errcode.KnowledgeStoreUnauthorized)
	}})
	if err := service.TestStore(context.Background(), wails.KnowledgeStoreView{}); err != nil || checked != 0 {
		t.Fatalf("the local index is not tested: %v", err)
	}
	wantStoreCode(t, service.TestStore(context.Background(), wails.KnowledgeStoreView{Kind: "qdrant"}), errcode.SettingsUnknownProvider)
	wantStoreCode(t, service.TestStore(context.Background(), toolkitStore), errcode.KnowledgeStoreUnauthorized)
	if checked != 1 {
		t.Fatalf("checked %d times", checked)
	}
	if !store.Current().Knowledge.Store.Local() {
		t.Fatal("a test saved the store")
	}
	untested, _ := newStoreService(t, wails.KnowledgeDeps{})
	wantStoreCode(t, untested.TestStore(context.Background(), toolkitStore), errcode.KnowledgeStoreUnreachable)
}

func TestKnowledgeStoreStateShowsTheStoreError(t *testing.T) {
	progress := knowledge.Progress{State: knowledge.Failed, Error: errcode.KnowledgeStoreUnreachable}
	indexErr := errors.New("down")
	service, _ := newStoreService(t, wails.KnowledgeDeps{
		Indexed:  func(context.Context) ([]ports.KnowledgeSource, error) { return nil, indexErr },
		Progress: func() knowledge.Progress { return progress },
	})
	if _, err := service.Get(context.Background()); err == nil {
		t.Fatal("a failure of the local index is hidden")
	}
	indexErr = nil
	if view, err := service.Get(context.Background()); err != nil || view.Store != (wails.KnowledgeStoreStateView{}) {
		t.Fatalf("view %+v, %v: the local index shows no store failure", view.Store, err)
	}
	if err := service.SetStore(toolkitStore); err != nil {
		t.Fatal(err)
	}
	view, err := service.Get(context.Background())
	if err != nil || view.Store.Kind != ports.KleiaToolkit || view.Store.Remote || view.Store.Error != "knowledge.store_unreachable" || !view.Store.ConsentedAt.IsZero() {
		t.Fatalf("view %+v, %v: a failing remote store keeps the section usable and shows its error", view.Store, err)
	}
	progress.Error = errcode.SettingsKeychainUnavailable
	if view, _ := service.Get(context.Background()); view.Store.Error != string(errcode.SettingsKeychainUnavailable) {
		t.Fatalf("a key that cannot be read is not shown with the store: %+v", view.Store)
	}
	progress.Error = errcode.KnowledgeEmbedderUnavailable
	if view, _ := service.Get(context.Background()); view.Store.Error != "" {
		t.Fatalf("an embedder failure shown with the store: %+v", view.Store)
	}
}
