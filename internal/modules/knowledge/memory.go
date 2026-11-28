package knowledge

import (
	"context"
	"fmt"
	"slices"

	"github.com/easycraft/kleia/internal/ports"
)

// Memory is the feed of Kleia's memory (E25-5, ADR 0066, 0068): a memory
// is one item, its id the reference, its text the one section, dated by
// when it was saved, with its project (ADR 0082). A memory's text is never
// edited: its fingerprint tells a memory saved again under the same id,
// or moved to another project.
func Memory(store ports.MemoryStore) ports.KnowledgeFeed {
	m := memories{store: store}
	return own{kind: ports.KnowledgeMemory, list: m.list, read: m.read}
}

type memories struct {
	store ports.MemoryStore
}

func (m memories) list(ctx context.Context) ([]ports.KnowledgeItem, error) {
	all, err := m.store.ListMemories(ctx, ports.AnyProject)
	if err != nil {
		return nil, fmt.Errorf("knowledge: memories: %w", err)
	}
	out := make([]ports.KnowledgeItem, 0, len(all))
	for _, mem := range all {
		out = append(out, ports.KnowledgeItem{Ref: string(mem.ID), Fingerprint: withProject(Fingerprint(mem.Text), mem.Project)})
	}
	return out, nil
}

// read finds the memory in the list: the store has no lookup by id, and
// the memories are short and few.
func (m memories) read(ctx context.Context, ref string) ([]ports.KnowledgeSection, error) {
	all, err := m.store.ListMemories(ctx, ports.AnyProject)
	if err != nil {
		return nil, fmt.Errorf("knowledge: memory %s: %w", ref, err)
	}
	for _, mem := range all {
		if string(mem.ID) == ref {
			return []ports.KnowledgeSection{{Text: mem.Text, Meta: ports.KnowledgeMeta{Date: mem.CreatedAt, Project: string(mem.Project)}}}, nil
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

// MoveMemory takes the memory out of the index at once, then asks ix for a
// pass, which indexes it again with its new project (ADR 0082): until
// then, which an unavailable embedder may put off indefinitely, the search
// of its old project must not find it. The same memory already in the new
// project, which the move deletes, leaves the index too.
func (s indexedMemories) MoveMemory(ctx context.Context, id ports.MemoryID, project ports.ProjectID) error {
	dups, err := s.duplicates(ctx, id, project)
	if err != nil {
		return err
	}
	if err := s.MemoryStore.MoveMemory(ctx, id, project); err != nil {
		return err //nolint:wrapcheck // a pass-through: the caller wraps
	}
	for _, ref := range append(dups, id) {
		forget(ctx, s.ix, s.index, ports.KnowledgeRef{Kind: ports.KnowledgeMemory, Ref: string(ref)})
	}
	s.ix.Nudge()
	return nil
}

// duplicates are the memories of project holding the text of the memory
// id, which moving it there deletes.
func (s indexedMemories) duplicates(ctx context.Context, id ports.MemoryID, project ports.ProjectID) ([]ports.MemoryID, error) {
	all, err := s.ListMemories(ctx, ports.AnyProject)
	if err != nil {
		return nil, fmt.Errorf("knowledge: move memory %s: %w", id, err)
	}
	i := slices.IndexFunc(all, func(m ports.Memory) bool { return m.ID == id })
	if i < 0 {
		return nil, nil // the store tells the memory is not found
	}
	var out []ports.MemoryID
	for _, m := range all {
		if m.ID != id && m.Project == project && m.Text == all[i].Text {
			out = append(out, m.ID)
		}
	}
	return out, nil
}

// DeleteMemory forgets the memory's chunks once it is deleted. Forgetting
// failing does not fail the deletion: the next pass, which no longer lists
// the memory, forgets it.
func (s indexedMemories) DeleteMemory(ctx context.Context, id ports.MemoryID) error {
	if err := s.MemoryStore.DeleteMemory(ctx, id); err != nil {
		return err //nolint:wrapcheck // a pass-through: the caller wraps
	}
	forget(ctx, s.ix, s.index, ports.KnowledgeRef{Kind: ports.KnowledgeMemory, Ref: string(id)})
	return nil
}
