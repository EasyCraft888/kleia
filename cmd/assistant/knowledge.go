package main

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"time"

	"google.golang.org/grpc"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// knowledgeEngine is the semantic search (E16, ADR 0014): the index in
// knowledge.db (or the chosen store), the embedder the user chose (ADR
// 0057; none is embedding.not_configured, E38-17) and the background
// indexer of the user's sources.
type knowledgeEngine struct {
	local *sqlite.Knowledge // the local index, kept open whatever the store
	index *storeIndex       // the index of the chosen store
	// dial are added to a Qdrant store's connection options (tests reach
	// an in-memory server through them); nil in the application.
	dial    []grpc.DialOption
	indexer *knowledge.Indexer
	current func() (ports.Embedder, error)
	secrets ports.Secrets // the providers' and the store's keys
	// toolkit is the client of the Kleia toolkit's gateway (ADR 0084).
	toolkit *toolkitgrpc.Client
	// settings are the current settings: the active scope of a search.
	settings func() ports.Settings
	// contacts resolves the email rules naming a contact or a group, for
	// the indexer and the search (ADR 0081).
	contacts *knowledge.ContactRules

	mu   sync.Mutex
	last knowledgeInputs         // what the last pass was started from
	keys map[ports.SecretRef]int // how many times each secret was written
	// documents is what the failed documents last failed with (ADR 0066).
	documents documentInputs
}

// documentInputs is what a document that could not be indexed may read
// differently with: the routing table of the document analysis, the remote
// modules the user consented to, the toolkit's address and whether it is
// trusted (they make its module remote or not), the limits of an indexed
// document, and those of an attachment of the indexed mail.
type documentInputs struct {
	routes      map[ports.DocumentType][]string
	consented   []string
	toolkit     string
	trusted     bool
	maxBytes    int64
	maxText     int64
	attachments ports.KnowledgeAttachmentLimits
}

func documentInputsOf(s ports.Settings) documentInputs {
	in := documentInputs{
		routes: s.Documents.Table(), toolkit: s.Toolkit.BaseURL(), trusted: s.Toolkit.Trusted,
		maxBytes: s.Knowledge.MaxDocumentBytes, maxText: s.Knowledge.MaxExtractedTextBytes,
		attachments: s.Knowledge.EmailAttachments,
	}
	for id := range s.Documents.ConsentedAt {
		in.consented = append(in.consented, id)
	}
	slices.Sort(in.consented)
	return in
}

// rememberDocuments keeps what the documents read with and tells whether
// it changed.
func (k *knowledgeEngine) rememberDocuments(s ports.Settings) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	in := documentInputsOf(s)
	changed := !reflect.DeepEqual(in, k.documents)
	k.documents = in
	return changed
}

// knowledgeInputs is what a pass depends on in the settings: the sources,
// the email sources and the email accounts they read (ADR 0068), the
// contact sources and the contacts accounts (ADR 0081), the
// embedder, the provider the embedder runs on (its address, the Kleia
// toolkit's URL for the toolkit), how many times that provider's key was
// written to the keychain (a new key keeps the same reference in the
// settings), the vector store, and whether a scope includes the notes, the
// conversations, the memory.
type knowledgeInputs struct {
	sources       []scope.FileSource
	notes         bool
	conversations bool
	memory        bool
	mail          []ports.KnowledgeScopeSource
	accounts      ports.ModuleConfig
	people        []ports.KnowledgeScopeSource
	peopleAccts   ports.ModuleConfig
	embedder      ports.KnowledgeEmbedder
	provider      *ports.ProviderConfig
	// toolkit is the Kleia toolkit's identity when the embedder names it
	// (its address, trust and key binding): a new one re-applies it.
	toolkit *ports.ToolkitSettings
	key     int
	store   storeInputs
}

func (in knowledgeInputs) equal(o knowledgeInputs) bool {
	// The consent date is not an input: the same choice embeds the same.
	return reflect.DeepEqual(in.sources, o.sources) && in.notes == o.notes && in.conversations == o.conversations &&
		in.memory == o.memory && reflect.DeepEqual(in.mail, o.mail) && reflect.DeepEqual(in.accounts, o.accounts) &&
		reflect.DeepEqual(in.people, o.people) && reflect.DeepEqual(in.peopleAccts, o.peopleAccts) &&
		in.embedder.CapabilityChoice == o.embedder.CapabilityChoice &&
		in.embedder.Dimensions == o.embedder.Dimensions && in.key == o.key &&
		reflect.DeepEqual(in.provider, o.provider) && reflect.DeepEqual(in.toolkit, o.toolkit) && in.store == o.store
}

// inputsOf is what s gives the indexer. Called with k.mu held.
func (k *knowledgeEngine) inputsOf(s ports.Settings) knowledgeInputs {
	in := knowledgeInputs{
		sources: scope.FileSources(s.Knowledge), notes: scope.Includes(s.Knowledge, ports.KnowledgeNote),
		conversations: scope.Includes(s.Knowledge, ports.KnowledgeConversation),
		memory:        scope.Includes(s.Knowledge, ports.KnowledgeMemory),
		accounts:      s.Modules[email.ID], peopleAccts: s.Modules[contacts.ID],
		embedder: s.Knowledge.Embedder, store: k.storeInputsOf(s.Knowledge.Store),
	}
	if s.Knowledge.Store.Provider == ports.KleiaToolkit {
		in.store = toolkitStoreInputs(s)
	}
	for _, sc := range s.Knowledge.Scopes {
		for _, src := range sc.Sources {
			switch src.Kind {
			case ports.KnowledgeEmail:
				in.mail = append(in.mail, src)
			case ports.KnowledgeContact:
				in.people = append(in.people, src)
			}
		}
	}
	// The provider of the choice, or the Kleia toolkit's identity: a new
	// toolkit address or key re-applies the embedder.
	switch e := s.Knowledge.Embedder; {
	case !e.Chosen():
	case e.Provider == ports.KleiaToolkit:
		t := s.Toolkit
		in.toolkit = &t
		// The toolkit's key (E45-2): a new or cleared key retries.
		in.key = k.keys[t.APIKey]
	default:
		if p, ok := ports.ResolveProvider(s, e.Provider); ok {
			in.provider = &p
			in.key = k.keys[p.APIKey]
		}
	}
	return in
}

// settingsSaved starts a new pass when a save of the settings changed what
// the indexer depends on; any other save (a permission, a module, another
// provider) leaves the running pass alone.
//
// A change of the routing table of the document analysis, of a consent to
// one of its modules or of the limits of a document retries the documents
// that could not be indexed (Indexer.Retry): the router must be rebuilt
// first.
func (k *knowledgeEngine) settingsSaved(s ports.Settings) {
	retry := k.rememberDocuments(s)
	if k.remember(s) {
		k.indexer.Trigger()
	}
	if retry {
		k.indexer.Retry()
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
		closeIndex(k.index.set(k.indexOf(s)))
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

// notes are Kleia's notes, conversations its past conversations, memories
// its memory, each a feed of the indexer, a source while a scope includes
// it (ADR 0066, 0068); a conversation is indexed once quiet for one rescan
// interval.
// The documents of the indexed folders are read by documents, the router
// of document analysis (ADR 0066), within the limits of the settings.
// feeds are the sources of other modules: the mail (ADR 0068), the
// contacts (ADR 0081); people resolves the email rules naming a contact or
// a group.
func newKnowledge(ctx context.Context, dirs appdirs.Dirs, settings func() ports.Settings, secrets ports.Secrets,
	toolkit *toolkitgrpc.Client, notes ports.NoteStore, conversations ports.ConversationStore, memories ports.MemoryStore, documents ports.TextExtractor,
	emit func(string, any), people *knowledge.ContactRules, feeds ...ports.KnowledgeFeed,
) (*knowledgeEngine, error) {
	local, err := sqlite.OpenKnowledge(ctx, dirs.Knowledge, nil)
	if err != nil {
		return nil, fmt.Errorf("knowledge index: %w", err)
	}
	index := &storeIndex{current: local}
	// current is the embedder of the settings, for the indexer and the tool:
	// the Kleia toolkit's through its gateway.
	current := func() (ports.Embedder, error) {
		return embedder.Select(settings(), secrets, nil, toolkit.Embedder)
	}
	indexer := knowledge.New(knowledge.Deps{
		Index:     index,
		Embedder:  current,
		Sources:   func() []scope.FileSource { return scope.FileSources(settings().Knowledge) },
		Scopes:    func() []ports.KnowledgeScope { return settings().Knowledge.Scopes },
		Feeds:     feeds,
		Contacts:  people,
		Protected: dirs.Protected(),
		Code:      knowledgeCode,
		Changed:   func(p knowledge.Progress) { emit(wails.KnowledgeProgressEvent, p) },
		Content: []ports.KnowledgeFeed{
			knowledge.Notes(notes),
			knowledge.Conversations(conversations, knowledge.DefaultRescan, time.Now),
			knowledge.Memory(memories),
		},
		Extractor: documents,
		DocumentLimits: func() knowledge.DocumentLimits {
			k := settings().Knowledge
			return knowledge.DocumentLimits{MaxBytes: k.MaxDocumentBytes, MaxText: k.MaxExtractedTextBytes}
		},
		AttachmentLimits: func() ports.KnowledgeAttachmentLimits { return settings().Knowledge.EmailAttachments },
	})
	engine := &knowledgeEngine{
		local: local, index: index, indexer: indexer, current: current, secrets: secrets,
		toolkit: toolkit, settings: settings, contacts: people,
	}
	engine.remember(settings())
	engine.rememberDocuments(settings())
	return engine, nil
}

// service is the "Semantic search" section of the settings; keychain is
// where the store's key is written, folders lists an email account's
// folders, people reads the contacts accounts, groups and contacts.
func (k *knowledgeEngine) service(
	store wails.SettingsStore, keychain wails.SecretStore, pick func() ([]string, error),
	folders func(ctx context.Context, account string) ([]string, error), people *contacts.Directory,
) *wails.KnowledgeService {
	return wails.NewKnowledgeService(wails.KnowledgeDeps{
		Store:      store,
		Applied:    k.knowledgeSaved,
		Indexed:    k.index.Sources,
		Progress:   k.indexer.Progress,
		Pick:       pick,
		Probe:      k.probe,
		Now:        time.Now,
		Secrets:    keychain,
		CheckStore: k.checkStore,
		Folders:    folders,
		Contacts:   people,
	})
}

// probe is the "Test" of an embedder: the toolkit's gateway, at the
// toolkit's current settings, measures its model (Embeddings.Model) for
// the Kleia toolkit (p names it, nothing more), one embedding call to the
// provider otherwise.
func (k *knowledgeEngine) probe(ctx context.Context, p ports.ProviderConfig, model string) (int, error) {
	if p.ID == ports.KleiaToolkit {
		return k.toolkit.ProbeEmbeddings(ctx, k.settings().Toolkit, model) //nolint:wrapcheck // the service maps the codes
	}
	return embedder.Probe(ctx, embedder.ProbeOptions{Provider: p, Model: model, Secrets: k.secrets}) //nolint:wrapcheck // the service maps the codes
}

// notes is store as Kleia writes to it: every write keeps the index in
// step (ADR 0066).
func (k *knowledgeEngine) notes(store ports.NoteStore) ports.NoteStore {
	return knowledge.IndexedNotes(store, k.indexer, k.index)
}

// conversations is store as Kleia deletes from it: a deleted conversation
// leaves the index at once (ADR 0066).
func (k *knowledgeEngine) conversations(store ports.ConversationStore) ports.ConversationStore {
	return knowledge.IndexedConversations(store, k.indexer, k.index)
}

// memories is store as Kleia writes to it: every save and deletion keeps
// the index in step (ADR 0066).
func (k *knowledgeEngine) memories(store ports.MemoryStore) ports.MemoryStore {
	return knowledge.IndexedMemories(store, k.indexer, k.index)
}

// search is the knowledge.search tool, on the same index and embedder. It
// searches the scope of the conversation's project (E30-4), else the one
// the conversation chose in its settings (E26-8), else the default one.
func (k *knowledgeEngine) search(conversations ports.ConversationSettingsStore, projects ports.ConversationProjects) command.Handler {
	return knowledge.NewSearch(knowledge.SearchDeps{
		Index: k.index, Embedder: k.current,
		Scope:    knowledge.ConversationScope(func() ports.KnowledgeSettings { return k.settings().Knowledge }, conversations, projects),
		Contacts: k.contacts,
		Projects: projects,
	})
}

// Close closes the local index and the chosen store's.
func (k *knowledgeEngine) Close() {
	closeIndex(k.index.get())
	_ = k.local.Close()
}
