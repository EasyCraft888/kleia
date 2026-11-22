package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/embedmodel"
	"github.com/easycraft/kleia/internal/adapters/llamaserver"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// knowledgeEngine is the semantic search (E16, ADR 0014): the index in
// knowledge.db, the local embedder (downloaded model, embedded
// llama-server) and the background indexer of the user's sources.
type knowledgeEngine struct {
	index   *sqlite.Knowledge
	local   *embedder.Local
	indexer *knowledge.Indexer
	current func() (ports.Embedder, error)
}

func newKnowledge(ctx context.Context, dirs appdirs.Dirs, settings func() ports.Settings, secrets ports.Secrets,
	emit func(string, any),
) (*knowledgeEngine, error) {
	index, err := sqlite.OpenKnowledge(ctx, dirs.Knowledge, nil)
	if err != nil {
		return nil, fmt.Errorf("knowledge index: %w", err)
	}
	// Kleia's own executable supervises the server (RunSupervisorIfAsked in
	// main); Windows uses a job object instead and ignores it.
	self, err := os.Executable()
	if err != nil {
		_ = index.Close()
		return nil, fmt.Errorf("executable: %w", err)
	}
	var local *embedder.Local
	// current is the embedder of the settings, for the indexer and the tool.
	current := func() (ports.Embedder, error) {
		s := settings()
		e := s.Knowledge.Embedder
		return embedder.Select(embedder.Choice{Provider: e.Provider, Model: e.Model, Dimensions: e.Dimensions},
			s.Providers, local, secrets, nil)
	}
	local = embedder.NewLocal(embedder.LocalOptions{
		Models: embedmodel.New(dirs.Models, nil),
		Runtime: func() (string, error) {
			return llamaserver.Install(llamaserver.Payload(), filepath.Join(dirs.Data, "runtime"))
		},
		Supervisor:  self,
		IdleTimeout: time.Duration(settings().Knowledge.IdleSeconds) * time.Second,
		Progress:    func(p embedmodel.Progress) { emit(wails.KnowledgeModelEvent, p) },
	})
	indexer := knowledge.New(knowledge.Deps{
		Index:     index,
		Embedder:  current,
		Sources:   func() []string { return settings().Knowledge.Sources },
		Protected: dirs.Protected(),
		Code:      embedder.Code,
		Changed:   func(p knowledge.Progress) { emit(wails.KnowledgeProgressEvent, p) },
	})
	return &knowledgeEngine{index: index, local: local, indexer: indexer, current: current}, nil
}

// search is the knowledge.search tool, on the same index and embedder.
func (k *knowledgeEngine) search() command.Handler {
	return knowledge.NewSearch(knowledge.SearchDeps{Index: k.index, Embedder: k.current})
}

// Close stops the local server and closes the index.
func (k *knowledgeEngine) Close() {
	_ = k.local.Close()
	_ = k.index.Close()
}
