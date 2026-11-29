package main

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/qdrant"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// The vector store of the semantic search (E38-12, ADR 0058): the local
// SQLite index or a Qdrant server. The indexer and the knowledge.search
// tool hold a storeIndex, whose index is swapped when the user chooses
// another store: the new one starts empty and the pass the save starts
// fills it; the previous one is left as it is (switching back reindexes
// only what changed). A remote store that fails is never replaced by the
// local index.

// storeInputs is what the index depends on in the settings: the kind, the
// address and the collection of the store, its key reference, and how many
// times that key was written. Trusted and the consent date do not count.
type storeInputs struct {
	kind, url, collection string
	apiKey                ports.SecretRef
	apiKeyFor             string
	key                   int
	// consentMissing: the Kleia toolkit's index may not be used yet.
	consentMissing bool
}

// toolkitStoreInputs is the Kleia toolkit's index of s (E45-5): the
// toolkit's address, and whether the consent its use needs is missing.
// Its key and trust are not: the index reads them at each call.
func toolkitStoreInputs(s ports.Settings) storeInputs {
	return storeInputs{
		kind: ports.KleiaToolkit, url: s.Toolkit.BaseURL(),
		consentMissing: s.Knowledge.Store.ToolkitConsentMissing(s.Toolkit),
	}
}

// indexOf opens the index of the store of s: the Kleia toolkit's through
// its gateway, refused while the consent its use needs is missing
// (knowledge.store_consent_required), reading the toolkit's current
// settings at each call; any other through indexFor.
func (k *knowledgeEngine) indexOf(s ports.Settings) ports.KnowledgeIndex {
	if s.Knowledge.Store.Provider != ports.KleiaToolkit {
		return k.indexFor(s.Knowledge.Store)
	}
	return k.toolkit.StoreIndex(s, func() ports.ToolkitSettings { return k.settings().Toolkit })
}

// storeInputsOf is the store of s; the local index has no other input.
// Called with k.mu held.
func (k *knowledgeEngine) storeInputsOf(s ports.KnowledgeStore) storeInputs {
	if s.Local() {
		return storeInputs{}
	}
	return storeInputs{
		kind: s.Provider, url: s.URL, collection: s.Collection, apiKey: s.APIKey, apiKeyFor: s.APIKeyFor, key: k.keys[s.APIKey],
	}
}

// indexFor opens the index of a store; it sends no request.
func (k *knowledgeEngine) indexFor(s ports.KnowledgeStore) ports.KnowledgeIndex {
	if s.Local() {
		return k.local
	}
	x, err := qdrant.New(qdrant.Options{
		URL: s.URL, APIKey: s.APIKey, Secrets: keyFor(s, k.secrets), Collection: s.Collection, DialOptions: k.dial,
	})
	if err != nil {
		slog.Warn("knowledge: vector store", "kind", s.Provider, "code", knowledgeCode(err))
		return unavailableIndex{err: err}
	}
	return x
}

// checkStore is the connection test of the settings: the read-only Check
// of a Qdrant index opened on store, with the key typed in the form if any;
// the gateway's Check of this installation's index for the Kleia toolkit.
func (k *knowledgeEngine) checkStore(ctx context.Context, store ports.KnowledgeStore) error {
	if store.Provider == ports.KleiaToolkit {
		return k.toolkit.CheckIndex(ctx, k.settings().Toolkit) //nolint:wrapcheck // the code is the outcome, the service classifies it
	}
	secrets := keyFor(store, k.secrets)
	if key, ok := wails.TypedStoreKey(ctx); ok {
		secrets = typedKey{ref: store.APIKey, key: key}
	}
	x, err := qdrant.New(qdrant.Options{
		URL: store.URL, APIKey: store.APIKey, Secrets: secrets, Collection: store.Collection, DialOptions: k.dial,
	})
	if err != nil {
		return fmt.Errorf("knowledge store: %w", err)
	}
	defer closeIndex(x)
	return x.Check(ctx) //nolint:wrapcheck // the code is the outcome, the service classifies it
}

// keyFor is the keychain of a store: none when the saved key was typed for
// another address, so that it never reaches this one (the store fails with
// settings.provider_key_missing until the key is typed again).
func keyFor(s ports.KnowledgeStore, secrets ports.Secrets) ports.Secrets {
	if s.APIKey != "" && !s.KeyFits(s.URL) {
		return typedKey{}
	}
	return secrets
}

// typedKey is the keychain of a connection test: the key typed in the
// form, under the store's reference.
type typedKey struct {
	ref ports.SecretRef
	key string
}

func (t typedKey) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if ref != t.ref {
		return "", fmt.Errorf("knowledge store: %s: %w", ref, ports.ErrSecretNotFound)
	}
	return t.key, nil
}

// knowledgeCode is the code of a failed pass: a failure of the store keeps
// its own code (a key that cannot be read included); any other is the
// embedder's.
func knowledgeCode(err error) errcode.Code {
	if c, ok := knowledge.StoreFailure(err); ok {
		return c.Code
	}
	return embedder.Code(err)
}

// storeIndex is the index of the chosen store, swapped by the engine.
type storeIndex struct {
	mu      sync.RWMutex
	current ports.KnowledgeIndex
}

var _ ports.KnowledgeIndex = (*storeIndex)(nil)

func (s *storeIndex) get() ports.KnowledgeIndex {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current
}

// set swaps the index and returns the one it replaces.
func (s *storeIndex) set(x ports.KnowledgeIndex) ports.KnowledgeIndex {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.current
	s.current = x
	return old
}

// closeIndex closes a Qdrant index, its connection to the server; the
// local index and an index that could not open have nothing to close.
func closeIndex(x ports.KnowledgeIndex) {
	if q, ok := x.(*qdrant.Index); ok {
		_ = q.Close()
	}
}

//nolint:wrapcheck // the methods below pass the chosen index's errors through: the callers wrap
func (s *storeIndex) SetModel(ctx context.Context, m ports.EmbeddingModel) (bool, error) {
	return s.get().SetModel(ctx, m)
}

//nolint:wrapcheck // a pass-through
func (s *storeIndex) Model(ctx context.Context) (ports.EmbeddingModel, error) {
	return s.get().Model(ctx)
}

//nolint:wrapcheck // a pass-through
func (s *storeIndex) Upsert(ctx context.Context, src ports.KnowledgeSource, chunks []ports.KnowledgeChunk) error {
	return s.get().Upsert(ctx, src, chunks)
}

//nolint:wrapcheck // a pass-through
func (s *storeIndex) Search(ctx context.Context, q ports.KnowledgeQuery) ([]ports.KnowledgeHit, error) {
	return s.get().Search(ctx, q)
}

//nolint:wrapcheck // a pass-through
func (s *storeIndex) Forget(ctx context.Context, ref ports.KnowledgeRef) error {
	return s.get().Forget(ctx, ref)
}

//nolint:wrapcheck // a pass-through
func (s *storeIndex) Sources(ctx context.Context) ([]ports.KnowledgeSource, error) {
	return s.get().Sources(ctx)
}

// unavailableIndex is a store that cannot be opened: every call fails with
// why, so that nothing goes to the local index instead.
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
