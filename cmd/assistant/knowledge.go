package main

import (
	"context"
	"fmt"
	"net/http"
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
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// knowledgeEngine is the semantic search (E16, ADR 0014): the index in
// knowledge.db, the local embedder (downloaded model, embedded
// llama-server) and the background indexer of the user's sources.
type knowledgeEngine struct {
	local   *sqlite.Knowledge // the local index, kept open whatever the store
	index   *storeIndex       // the index of the chosen store
	client  *http.Client      // the client of a Qdrant store
	embed   *embedder.Local
	indexer *knowledge.Indexer
	current func() (ports.Embedder, error)
	models  *embedmodel.Downloader
	secrets ports.Secrets // the providers' and the store's keys
	// settings are the current settings: the active scope of a search.
	settings func() ports.Settings

	mu   sync.Mutex
	last knowledgeInputs         // what the last pass was started from
	keys map[ports.SecretRef]int // how many times each secret was written
}

// knowledgeInputs is what a pass depends on in the settings: the sources,
// the embedder, the provider the embedder runs on (its address, the Kleia
// toolkit's URL for the toolkit), how many times that provider's key was
// written to the keychain (a new key keeps the same reference in the
// settings), and the vector store.
type knowledgeInputs struct {
	sources  []scope.FileSource
	embedder ports.KnowledgeEmbedder
	provider *ports.ProviderConfig
	key      int
	store    storeInputs
}

func (in knowledgeInputs) equal(o knowledgeInputs) bool {
	// The consent date is not an input: the same choice embeds the same.
	return reflect.DeepEqual(in.sources, o.sources) && in.embedder.CapabilityChoice == o.embedder.CapabilityChoice &&
		in.embedder.Dimensions == o.embedder.Dimensions && in.key == o.key &&
		reflect.DeepEqual(in.provider, o.provider) && in.store == o.store
}

// inputsOf is what s gives the indexer. Called with k.mu held.
func (k *knowledgeEngine) inputsOf(s ports.Settings) knowledgeInputs {
	in := knowledgeInputs{sources: scope.FileSources(s.Knowledge), embedder: s.Knowledge.Embedder, store: k.storeInputsOf(s.Knowledge.Store)}
	// The provider of the choice, the Kleia toolkit's endpoint included: a
	// new toolkit URL re-applies the embedder.
	if p, ok := embedder.ProviderOf(s, s.Knowledge.Embedder.Provider); ok && !s.Knowledge.Embedder.Local() {
		in.provider = &p
		in.key = k.keys[p.APIKey]
	}
	return in
}

// settingsSaved starts a new pass when a save of the settings changed what
// the indexer depends on; any other save (a permission, a module, another
// provider) leaves the running pass and the model download alone.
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
// A change of the store cancels the running pass, then swaps the index
// before the pass it starts: no call of the old pass reaches the new store.
func (k *knowledgeEngine) remember(s ports.Settings) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	in := k.inputsOf(s)
	changed := !in.equal(k.last)
	if in.store != k.last.store && k.index != nil {
		if k.indexer != nil {
			k.indexer.Trigger()
		}
		k.index.set(k.indexFor(s.Knowledge.Store))
	}
	k.last = in
	return changed
}

// watchKeys counts the writes of the secrets that go through store, so that
// a new key for the embedder's provider starts a pass (the settings saved
// after it are unchanged).
func (k *knowledgeEngine) watchKeys(store wails.SecretStore) wails.SecretStore {
	return keyWatch{SecretStore: store, k: k}
}

type keyWatch struct {
	wails.SecretStore
	k *knowledgeEngine
}

func (w keyWatch) Set(ctx context.Context, ref ports.SecretRef, value string) error {
	err := w.SecretStore.Set(ctx, ref, value)
	w.k.written(ref)
	return err //nolint:wrapcheck // a pass-through: the caller wraps
}

func (w keyWatch) Delete(ctx context.Context, ref ports.SecretRef) error {
	err := w.SecretStore.Delete(ctx, ref)
	w.k.written(ref)
	return err //nolint:wrapcheck // a pass-through: the caller wraps
}

func (k *knowledgeEngine) written(ref ports.SecretRef) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.keys == nil {
		k.keys = map[ports.SecretRef]int{}
	}
	k.keys[ref]++
}

func newKnowledge(ctx context.Context, dirs appdirs.Dirs, settings func() ports.Settings, secrets ports.Secrets,
	emit func(string, any),
) (*knowledgeEngine, error) {
	local, err := sqlite.OpenKnowledge(ctx, dirs.Knowledge, nil)
	if err != nil {
		return nil, fmt.Errorf("knowledge index: %w", err)
	}
	index := &storeIndex{current: local}
	// Kleia's own executable supervises the server (RunSupervisorIfAsked in
	// main); Windows uses a job object instead and ignores it.
	self, err := os.Executable()
	if err != nil {
		_ = local.Close()
		return nil, fmt.Errorf("executable: %w", err)
	}
	var embed *embedder.Local
	// current is the embedder of the settings, for the indexer and the tool.
	current := func() (ports.Embedder, error) {
		s := settings()
		return embedder.Select(s, embed, secrets, nil)
	}
	models := embedmodel.New(dirs.Models, nil)
	embed = embedder.NewLocal(embedder.LocalOptions{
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
		Sources:   func() []scope.FileSource { return scope.FileSources(settings().Knowledge) },
		Protected: dirs.Protected(),
		Code:      knowledgeCode,
		Changed:   func(p knowledge.Progress) { emit(wails.KnowledgeProgressEvent, p) },
	})
	engine := &knowledgeEngine{
		local: local, index: index, client: qdrantClient(), embed: embed, indexer: indexer, current: current,
		models: models, secrets: secrets, settings: settings,
	}
	engine.remember(settings())
	return engine, nil
}

// service is the "Semantic search" section of the settings; keychain is
// where the store's key is written.
func (k *knowledgeEngine) service(store wails.SettingsStore, keychain wails.SecretStore, pick func() ([]string, error)) *wails.KnowledgeService {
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
		Probe: func(ctx context.Context, p ports.ProviderConfig, model string) (int, error) {
			return embedder.Probe(ctx, embedder.ProbeOptions{Provider: p, Model: model, Secrets: k.secrets})
		},
		Now:        time.Now,
		Secrets:    keychain,
		CheckStore: k.checkStore,
	})
}

// search is the knowledge.search tool, on the same index and embedder.
func (k *knowledgeEngine) search() command.Handler {
	return knowledge.NewSearch(knowledge.SearchDeps{
		Index: k.index, Embedder: k.current,
		Scope: func() ports.KnowledgeScope { return scope.Active(k.settings().Knowledge) },
	})
}

// Close stops the local server and closes the local index.
func (k *knowledgeEngine) Close() {
	_ = k.embed.Close()
	_ = k.local.Close()
}
