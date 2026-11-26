package knowledge

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/easycraft/kleia/internal/ports"
)

// Notes is the feed of Kleia's notes (E25-3, ADR 0066, 0068): a note is
// one item, its id the reference, its title and body the text, dated by
// its last update.
func Notes(store ports.NoteStore) ports.KnowledgeFeed {
	n := notes{store: store}
	return own{kind: ports.KnowledgeNote, list: n.list, read: n.read}
}

type notes struct {
	store ports.NoteStore
}

func (n notes) list(ctx context.Context) ([]ports.KnowledgeItem, error) {
	all, err := n.store.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("knowledge: notes: %w", err)
	}
	out := make([]ports.KnowledgeItem, 0, len(all))
	for _, note := range all {
		out = append(out, ports.KnowledgeItem{Ref: note.ID, Fingerprint: Fingerprint(noteText(note))})
	}
	return out, nil
}

func (n notes) read(ctx context.Context, ref string) ([]ports.KnowledgeSection, error) {
	note, err := n.store.Get(ctx, ref)
	if err != nil {
		return nil, fmt.Errorf("knowledge: note %s: %w", ref, err)
	}
	return []ports.KnowledgeSection{{Text: noteText(note), Meta: ports.KnowledgeMeta{Date: note.Updated}}}, nil
}

// noteText is what the index holds of a note: its title, then its body.
func noteText(n ports.Note) string {
	return n.Title + "\n\n" + n.Body
}

// IndexedNotes is store as Kleia writes to it, keeping the index in step
// (ADR 0066): a note created or updated asks ix for a pass (Nudge, which
// never cancels the running one), a note deleted leaves index before Delete
// returns. A note edited by hand is seen by the periodic pass.
func IndexedNotes(store ports.NoteStore, ix *Indexer, index ports.KnowledgeIndex) ports.NoteStore {
	return indexedNotes{NoteStore: store, ix: ix, index: index}
}

type indexedNotes struct {
	ports.NoteStore
	ix    *Indexer
	index ports.KnowledgeIndex
}

func (s indexedNotes) Create(ctx context.Context, title, body string) (ports.Note, error) {
	n, err := s.NoteStore.Create(ctx, title, body)
	if err == nil {
		s.ix.Nudge()
	}
	return n, err //nolint:wrapcheck // a pass-through: the caller wraps
}

func (s indexedNotes) Update(ctx context.Context, id string, change ports.NoteUpdate) (ports.Note, error) {
	n, err := s.NoteStore.Update(ctx, id, change)
	if err == nil {
		s.ix.Nudge()
	}
	return n, err //nolint:wrapcheck // a pass-through: the caller wraps
}

// Delete forgets the note's chunks once it is deleted. Forgetting failing
// does not fail the deletion: the next pass, which no longer lists the
// note, forgets it.
func (s indexedNotes) Delete(ctx context.Context, id string) (ports.Note, error) {
	n, err := s.NoteStore.Delete(ctx, id)
	if err != nil {
		return n, err //nolint:wrapcheck // a pass-through: the caller wraps
	}
	ref := ports.KnowledgeRef{Kind: ports.KnowledgeNote, Ref: id}
	s.ix.Deleted(ref)
	if err := s.index.Forget(ctx, ref); err != nil {
		slog.Warn("knowledge: forget a deleted note", "id", id, "err", err)
	}
	return n, nil
}
