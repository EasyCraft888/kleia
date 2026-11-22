package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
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
	models  *embedmodel.Downloader

	mu   sync.Mutex
	last knowledgeInputs // what the last pass was started from
}

// knowledgeInputs is what a pass depends on in the settings: the sources,
// the embedder, and the provider the embedder runs on (its address, its key).
type knowledgeInputs struct {
	knowledge ports.KnowledgeSettings
	provider  *ports.ProviderConfig
}

func inputsOf(s ports.Settings) knowledgeInputs {
	in := knowledgeInputs{knowledge: s.Knowledge}
	for i := range s.Providers {
		if p := s.Providers[i]; p.ID == s.Knowledge.Embedder.Provider {
			in.provider = &p
		}
	}
	return in
}

// settingsSaved starts a new pass when a save of the settings changed what
// the indexer depends on; any other save (a permission, a module) leaves the
// running pass and the model download alone.
func (k *knowledgeEngine) settingsSaved(s ports.Settings) {
	if k.remember(s) {
		k.indexer.Trigger()
	}
}

// knowledgeSaved starts a new pass after every action of the "Semantic
// search" section, changed or not: choosing the same engine again after a
// failure retries.
func (k *knowledgeEngine) knowledgeSaved(s ports.Settings) {
	k.remember(s)
	k.indexer.Trigger()
}

// remember keeps what s gives the indexer and tells whether it changed.
func (k *knowledgeEngine) remember(s ports.Settings) bool {
	in := inputsOf(s)
	k.mu.Lock()
	defer k.mu.Unlock()
	changed := !reflect.DeepEqual(in, k.last)
	k.last = in
	return changed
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
	models := embedmodel.New(dirs.Models, nil)
	local = embedder.NewLocal(embedder.LocalOptions{
		Models: models,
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
	return &knowledgeEngine{
		index: index, local: local, indexer: indexer, current: current, models: models,
		last: inputsOf(settings()),
	}, nil
}

// service is the "Semantic search" section of the settings.
func (k *knowledgeEngine) service(store wails.SettingsStore, pick func() ([]string, error)) *wails.KnowledgeService {
	_, runtimeErr := llamaserver.ReadManifest(llamaserver.Payload())
	return wails.NewKnowledgeService(wails.KnowledgeDeps{
		Store:    store,
		Applied:  k.knowledgeSaved,
		Indexed:  k.index.Sources,
		Progress: k.indexer.Progress,
		Model: func() wails.KnowledgeModelView {
			return wails.KnowledgeModelView{
				ID: embedmodel.Granite.ID, Size: embedmodel.Granite.Size,
				Present: k.models.Present(embedmodel.Granite), Runtime: runtimeErr == nil,
			}
		},
		Pick: pick,
	})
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
