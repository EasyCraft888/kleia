package main

import (
	"context"
	"sync"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// The vector store of the semantic search (ADR 0086): the local SQLite
// index or the Kleia toolkit's (E45-5). The indexer and the
// knowledge.search tool hold a storeIndex, whose index is swapped when the
// user chooses another store: the new one starts empty and the pass the
// save starts fills it; the previous one is left as it is (switching back
// reindexes only what changed). The toolkit's index, when it fails, is
// never replaced by the local index.

// storeInputs is what the index depends on in the settings: the kind of
// the store and, for the Kleia toolkit's index, the toolkit's address and
// whether the consent its use needs is missing. The toolkit's key and
// trust are not inputs: the index reads them at each call. The local index
// is the zero value.
type storeInputs struct {
	kind, url      string
	consentMissing bool
}

// storeInputsOf is the store of s.
func storeInputsOf(s ports.Settings) storeInputs {
	if s.Knowledge.Store.Local() {
		return storeInputs{}
	}
	return storeInputs{
		kind: s.Knowledge.Store.Provider, url: s.Toolkit.BaseURL(),
		consentMissing: s.Knowledge.Store.ToolkitConsentMissing(s.Toolkit),
	}
}

// indexOf opens the index of the store of s; it sends no request. The
// Kleia toolkit's goes through its gateway, refused while the consent its
// use needs is missing (knowledge.store_consent_required), reading the
// toolkit's current settings at each call.
func (k *knowledgeEngine) indexOf(s ports.Settings) ports.KnowledgeIndex {
	if s.Knowledge.Store.Local() {
		return k.local
	}
	return k.toolkit.StoreIndex(s, func() ports.ToolkitSettings { return k.settings().Toolkit })
}

// checkStore is the connection test of the settings: the gateway's Check
// of this installation's index, at the Kleia toolkit's current address.
func (k *knowledgeEngine) checkStore(ctx context.Context) error {
	return k.toolkit.CheckIndex(ctx, k.settings().Toolkit) //nolint:wrapcheck // the code is the outcome, the service classifies it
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

// set swaps the index.
func (s *storeIndex) set(x ports.KnowledgeIndex) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.current = x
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
