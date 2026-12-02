package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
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

// toolkitStoreSettings are settings choosing the Kleia toolkit's index, on
// this computer: no consent is needed.
func toolkitStoreSettings() ports.Settings {
	var settings ports.Settings
	settings.Knowledge.Store = ports.KnowledgeStore{CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit}}
	return settings
}

// unreachableToolkit is a client of a toolkit that cannot be dialled.
func unreachableToolkit(t *testing.T) *toolkitgrpc.Client {
	t.Helper()
	client := toolkitgrpc.New(toolkitgrpc.Options{
		Installation: "6f1c2b3a-4d5e-4f60-8a7b-9c0d1e2f3a4b",
		Dialer:       func(context.Context, string) (net.Conn, error) { return nil, errors.New("down") },
	})
	t.Cleanup(func() { _ = client.Close() })
	return client
}

// TestStoreSwapsTheIndex: choosing another store swaps the index of the
// indexer and of knowledge.search before the pass the save starts; the
// previous store is left untouched; the toolkit's index, when it fails, is
// never replaced by the local index.
func TestStoreSwapsTheIndex(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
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
	settings := ports.Settings{}
	k := &knowledgeEngine{
		local: local, index: &storeIndex{current: local}, toolkit: unreachableToolkit(t),
		settings: func() ports.Settings { return settings },
	}
	k.remember(settings)
	if k.index.get() != ports.KnowledgeIndex(local) {
		t.Fatal("the local store does not use the local index")
	}

	settings = toolkitStoreSettings()
	if !k.remember(settings) {
		t.Fatal("another store: want a new pass")
	}
	first, ok := k.index.get().(*toolkitgrpc.Index)
	if !ok {
		t.Fatalf("the toolkit's store uses %T", k.index.get())
	}
	search := knowledge.NewSearch(knowledge.SearchDeps{Index: k.index, Embedder: func() (ports.Embedder, error) { return emb, nil }})
	if _, err := search.Run(ctx, json.RawMessage(`{"query":"budget"}`)); err == nil || err.Error() != string(errcode.KnowledgeStoreUnreachable) {
		t.Fatalf("search on an unreachable store: %v, want knowledge.store_unreachable and no local result", err)
	}
	for _, call := range []error{
		func() error { _, err := k.index.SetModel(ctx, emb.Model()); return err }(),
		func() error { _, err := k.index.Model(ctx); return err }(),
		k.index.Upsert(ctx, src, nil),
		func() error { _, err := k.index.Sources(ctx); return err }(),
		k.index.Forget(ctx, src.KnowledgeRef),
	} {
		if call == nil {
			t.Fatal("a store that cannot be reached answered")
		}
	}

	// The toolkit's trust is read at each call: it is no input of the index.
	settings.Toolkit.Trusted = true
	if k.remember(settings) || k.index.get() != ports.KnowledgeIndex(first) {
		t.Fatal("trusted is no input of the index")
	}

	settings = ports.Settings{}
	if !k.remember(settings) || k.index.get() != ports.KnowledgeIndex(local) {
		t.Fatal("back to the local store: want the local index and a new pass")
	}
	if got, err := local.Sources(ctx); err != nil || len(got) != 1 || got[0].Ref != src.Ref {
		t.Fatalf("the local index changed while away: %+v, %v", got, err)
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

// unavailableIndex is an index every call of which fails with err.
type unavailableIndex struct{ err error }

func (u unavailableIndex) SetModel(context.Context, ports.EmbeddingModel) (bool, error) {
	return false, u.err
}

func (u unavailableIndex) Model(context.Context) (ports.EmbeddingModel, error) {
	return ports.EmbeddingModel{}, u.err
}

func (u unavailableIndex) Upsert(context.Context, ports.KnowledgeSource, []ports.KnowledgeChunk) error {
	return u.err
}

func (u unavailableIndex) Search(context.Context, ports.KnowledgeQuery) ([]ports.KnowledgeHit, error) {
	return nil, u.err
}

func (u unavailableIndex) Forget(context.Context, ports.KnowledgeRef) error { return u.err }

func (u unavailableIndex) Sources(context.Context) ([]ports.KnowledgeSource, error) {
	return nil, u.err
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
	k := &knowledgeEngine{index: index, indexer: indexer, toolkit: unreachableToolkit(t)}
	done := make(chan error, 1)
	go func() { done <- indexer.Run(context.Background()) }()
	<-old.listing
	k.remember(toolkitStoreSettings())
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("pass ended with %v, want cancelled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the pass of the old store was not cancelled")
	}
	if _, ok := index.get().(*toolkitgrpc.Index); !ok {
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
