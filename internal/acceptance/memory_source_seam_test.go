package acceptance_test

import (
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/modules/memory"
	"github.com/easycraft/kleia/internal/ports"
)

// E25-5 seam: the only place the steps reach what E25-5 creates — the
// memory feed of the knowledge module, the MemoryStore decorator and
// the memory module refusing a save during incognito (ADR 0066):
//
//	withMemorySource: d with the memory feed over memories (ref = the
//	  memory's id, text = its text, Meta.Date = CreatedAt, fingerprint =
//	  knowledge.Fingerprint(text)), registered as cmd/assistant registers
//	  it: only while a scope of settings() includes the memory (the feed
//	  lists nothing without a source of its kind in d.Scopes).
//	memoriesThroughKleia: the MemoryStore decorator cmd/assistant gives the
//	  memory module and the memory list of the settings — SaveMemory calls
//	  ix.Nudge(), DeleteMemory calls ix.Deleted then index.Forget({memory,
//	  id}) before it returns. It is the exported function cmd/assistant
//	  calls, not a copy of it.
//	memoryTools: memory.save and memory.search as cmd/assistant creates
//	  them; memory.save asks incognito.State() and, while it is active,
//	  stores nothing and fails with the code memory.incognito (an
//	  errcode.Error of the catalogue, translated in en and fr).
//
// Nothing else in the steps names these declarations.

// withMemorySource adds the memory feed to the indexer's dependencies.
func withMemorySource(d knowledge.Deps, memories ports.MemoryStore, settings func() ports.KnowledgeSettings) knowledge.Deps {
	d.Content = append(d.Content, knowledge.Memory(memories))
	if d.Scopes == nil {
		d.Scopes = func() []ports.KnowledgeScope { return settings().Scopes }
	}
	return d
}

// memoriesThroughKleia is the MemoryStore as Kleia writes to it: every
// save and deletion keeps the index in step.
func memoriesThroughKleia(store ports.MemoryStore, ix *knowledge.Indexer, index ports.KnowledgeIndex) ports.MemoryStore {
	return knowledge.IndexedMemories(store, ix, index)
}

// memoryTools are the tools of the memory module, aware of incognito.
func memoryTools(store ports.MemoryStore, now func() time.Time, incognito ports.Incognito) []command.Handler {
	return memory.New(store, now, incognito, nil, nil)
}
