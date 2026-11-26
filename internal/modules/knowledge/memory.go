package knowledge

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/easycraft/kleia/internal/ports"
)

// Memory is the feed of Kleia's memory (E25-5, ADR 0066, 0068): a memory
// is one item, its id the reference, its text the one section, dated by
// when it was saved. A memory is never edited: its fingerprint only tells
// a memory saved again under the same id.
func Memory(store ports.MemoryStore) ports.KnowledgeFeed {
	m := memories{store: store}
	return own{kind: ports.KnowledgeMemory, list: m.list, read: m.read}
}

type memories struct {
	store ports.MemoryStore
}

func (m memories) list(ctx context.Context) ([]ports.KnowledgeItem, error) {
	all, err := m.store.ListMemories(ctx)
	if err != nil {
		return nil, fmt.Errorf("knowledge: memories: %w", err)
	}
	out := make([]ports.KnowledgeItem, 0, len(all))
	for _, mem := range all {
		out = append(out, ports.KnowledgeItem{Ref: string(mem.ID), Fingerprint: Fingerprint(mem.Text)})
	}
	return out, nil
}

// read finds the memory in the list: the store has no lookup by id, and
// the memories are short and few.
func (m memories) read(ctx context.Context, ref string) ([]ports.KnowledgeSection, error) {
	all, err := m.store.ListMemories(ctx)
	if err != nil {
		return nil, fmt.Errorf("knowledge: memory %s: %w", ref, err)
	}
	for _, mem := range all {
		if string(mem.ID) == ref {
			return []ports.KnowledgeSection{{Text: mem.Text, Meta: ports.KnowledgeMeta{Date: mem.CreatedAt}}}, nil
		}
	}
	return nil, fmt.Errorf("knowledge: memory %s: %w", ref, ports.ErrMemoryNotFound)
}

// IndexedMemories is store as Kleia writes to it, keeping the index in
// step (ADR 0066): a memory saved asks ix for a pass (Nudge, which never
// cancels the running one), a memory deleted leaves index before
// DeleteMemory returns.
func IndexedMemories(store ports.MemoryStore, ix *Indexer, index ports.KnowledgeIndex) ports.MemoryStore {
	return indexedMemories{MemoryStore: store, ix: ix, index: index}
}

type indexedMemories struct {
	ports.MemoryStore
	ix    *Indexer
	index ports.KnowledgeIndex
}

func (s indexedMemories) SaveMemory(ctx context.Context, m ports.Memory) (ports.MemoryID, error) {
	id, err := s.MemoryStore.SaveMemory(ctx, m)
	if err == nil {
		s.ix.Nudge()
	}
	return id, err //nolint:wrapcheck // a pass-through: the caller wraps
}

// DeleteMemory forgets the memory's chunks once it is deleted. Forgetting
// failing does not fail the deletion: the next pass, which no longer lists
// the memory, forgets it.
func (s indexedMemories) DeleteMemory(ctx context.Context, id ports.MemoryID) error {
	if err := s.MemoryStore.DeleteMemory(ctx, id); err != nil {
		return err //nolint:wrapcheck // a pass-through: the caller wraps
	}
	ref := ports.KnowledgeRef{Kind: ports.KnowledgeMemory, Ref: string(id)}
	s.ix.Deleted(ref)
	if err := s.index.Forget(ctx, ref); err != nil {
		slog.Warn("knowledge: forget a deleted memory", "id", id, "err", err)
	}
	return nil
}
