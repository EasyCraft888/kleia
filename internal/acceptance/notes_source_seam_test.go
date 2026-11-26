package acceptance_test

import (
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// E25-3 seam: the only place the steps reach what E25-3 creates — the
// notes feed of the knowledge module, Indexer.Nudge and the NoteStore
// decorator (ADR 0066):
//
//	withNotesSource: d with the notes feed over notes (ref = the note's
//	  id, text = title + body, Meta.Date = Updated, fingerprint = SHA-256 of
//	  the indexed text), registered as cmd/assistant registers it: only
//	  while a scope of settings() includes the notes.
//	throughKleia: the NoteStore decorator cmd/assistant gives the notes
//	  module and the Notes view — Create and Update call ix.Nudge(), Delete
//	  calls index.Forget({note, id}) before it returns. It is the exported
//	  function cmd/assistant calls, not a copy of it (cmd/assistant is
//	  package main: the decorator lives in an importable package).
//
// Nothing else in the steps names these declarations.

// withNotesSource adds the notes feed to the indexer's dependencies.
func withNotesSource(d knowledge.Deps, notes ports.NoteStore, settings func() ports.KnowledgeSettings) knowledge.Deps {
	d.Content = append(d.Content, knowledge.Notes(notes))
	if d.Scopes == nil {
		d.Scopes = func() []ports.KnowledgeScope { return settings().Scopes }
	}
	return d
}

// throughKleia is the NoteStore as Kleia writes to it: every write keeps
// the index in step.
func throughKleia(notes ports.NoteStore, ix *knowledge.Indexer, index ports.KnowledgeIndex) ports.NoteStore {
	return knowledge.IndexedNotes(notes, ix, index)
}
