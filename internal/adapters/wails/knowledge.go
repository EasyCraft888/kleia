package wails

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// Events of the semantic search (E16).
const (
	// KnowledgeProgressEvent carries the indexer's progress
	// (knowledge.Progress) at every change.
	KnowledgeProgressEvent = "knowledge:progress"
)

// KnowledgeDeps are what the semantic search section needs.
type KnowledgeDeps struct {
	Store SettingsStore
	// Applied is called with the saved settings: the indexer starts a pass.
	Applied func(ports.Settings)
	// Indexed lists the indexed sources (the index's Sources).
	Indexed func(ctx context.Context) ([]ports.KnowledgeSource, error)
	// Progress is the indexer's current state.
	Progress func() knowledge.Progress
	// Pick opens the native picker of files and folders; nil when there is
	// no window (tests).
	Pick func() ([]string, error)
	// Probe sends one text to a provider's model and returns the size of
	// its vectors (embedder.Probe): the "Test" of the section.
	Probe func(ctx context.Context, provider ports.ProviderConfig, model string) (int, error)
	// Now dates the consent to a remote embedder or store; nil is
	// time.Now.
	Now func() time.Time
	// Secrets is the keychain the vector store's key is written to.
	Secrets SecretStore
	// CheckStore tests a vector store, reading only (the Check of a Qdrant
	// index opened on it): the "Test the connection" of the section.
	CheckStore func(ctx context.Context, store ports.KnowledgeStore) error
	// Folders lists the folders of an email account, its failures coded
	// (email.Feed.Folders); nil when there is no email module (tests).
	Folders func(ctx context.Context, account string) ([]string, error)
	// Contacts reads the contacts accounts, their groups and their
	// contacts, for the contact sources and the email rules naming a
	// contact or a group (ADR 0081); nil when there is no contacts module
	// (tests).
	Contacts *contacts.Directory
}

// KnowledgeService is the "Semantic search" section of the settings: the
// sources the user indexes, the embedder, the progress. Every change is
// saved to the configuration file and starts an indexing pass.
type KnowledgeService struct {
	dependencies KnowledgeDeps
}

// NewKnowledgeService creates the service.
func NewKnowledgeService(dependencies KnowledgeDeps) *KnowledgeService {
	if dependencies.Applied == nil {
		dependencies.Applied = func(ports.Settings) {}
	}
	if dependencies.Now == nil {
		dependencies.Now = time.Now
	}
	return &KnowledgeService{dependencies: dependencies}
}

// KnowledgeSourceView is a source of the settings and its state.
type KnowledgeSourceView struct {
	// Path is the file or folder; empty for a kind with no reference.
	Path string `json:"path"`
	// Kind: folder, file, or missing (the path no longer exists); for a
	// kind with no reference, the kind itself (note, conversation, memory).
	Kind string `json:"kind"`
	// Files and Chunks are what the index holds of the source: files, or
	// items of the kind (notes, memories).
	Files  int `json:"files"`
	Chunks int `json:"chunks"`
	// Excluded are the files and folders inside it the scope leaves out.
	Excluded []string `json:"excluded"`
}

// KnowledgeEmbedderView is the chosen embedder; an empty provider is none
// (embedding.not_configured).
type KnowledgeEmbedderView struct {
	Provider   string `json:"provider"`
	Model      string `json:"model"`
	Dimensions int    `json:"dimensions"`
}

// KnowledgeEmbedderTestView is what the test of an embedder found: the size
// of the model's vectors.
type KnowledgeEmbedderTestView struct {
	Dimensions int `json:"dimensions"`
}

// KnowledgeProviderView is a provider that can embed: an OpenAI-compatible
// provider of the settings. Remote: the indexed content leaves the machine.
type KnowledgeProviderView struct {
	ID     string `json:"id"`
	Remote bool   `json:"remote"`
	// URL is the Kleia toolkit's address, for the toolkit's offer only: its
	// index uses it (E45-5).
	URL string `json:"url,omitempty"`
}

// KnowledgeScopeView is a named scope (ADR 0064) and its sources: files
// and folders, then the kinds with no reference (the notes, the
// conversations, the memory), its email sources (ADR 0068) and its
// contact sources (ADR 0081).
type KnowledgeScopeView struct {
	ID      string                     `json:"id"`
	Name    string                     `json:"name"`
	Default bool                       `json:"default"`
	Sources []KnowledgeSourceView      `json:"sources"`
	Emails  []KnowledgeEmailSourceView `json:"emails"`
	// Contacts are its contact sources (ADR 0081): the contacts of an
	// account, with their group rules, in the shape of an email source.
	Contacts []KnowledgeEmailSourceView `json:"contacts"`
}

// KnowledgeView is the section.
type KnowledgeView struct {
	Scopes    []KnowledgeScopeView    `json:"scopes"`
	Embedder  KnowledgeEmbedderView   `json:"embedder"`
	Providers []KnowledgeProviderView `json:"providers"`
	Progress  knowledge.Progress      `json:"progress"`
	Store     KnowledgeStoreStateView `json:"store"`
	// Toolkit is the Kleia toolkit, offered next to the providers (ADR
	// 0065); remote when the indexed content would leave the machine.
	Toolkit *KnowledgeProviderView `json:"toolkit"`
}

// Get returns the section.
func (service *KnowledgeService) Get(ctx context.Context) (KnowledgeView, error) {
	settings := service.dependencies.Store.Current()
	indexed, storeErr, err := service.indexed(ctx, settings.Knowledge.Store)
	if err != nil {
		return KnowledgeView{}, err
	}
	view := KnowledgeView{
		Scopes:    []KnowledgeScopeView{},
		Providers: []KnowledgeProviderView{},
		Embedder: KnowledgeEmbedderView{
			Provider: settings.Knowledge.Embedder.Provider, Model: settings.Knowledge.Embedder.Model,
			Dimensions: settings.Knowledge.Embedder.Dimensions,
		},
		Progress: service.dependencies.Progress(),
		Toolkit: &KnowledgeProviderView{
			ID: ports.KleiaToolkit, Remote: settings.Toolkit.LeavesMachine(), URL: settings.Toolkit.BaseURL(),
		},
	}
	if settings.Knowledge.Store.Provider == ports.KleiaToolkit {
		view.Store = toolkitStoreState(settings.Toolkit, settings.Knowledge.Store, view.Progress, storeErr)
	} else {
		view.Store = storeState(settings.Knowledge.Store, view.Progress, storeErr)
	}
	for _, knowledgeScope := range settings.Knowledge.Scopes {
		view.Scopes = append(view.Scopes, KnowledgeScopeView{
			ID: knowledgeScope.ID, Name: knowledgeScope.Name, Default: knowledgeScope.ID == settings.Knowledge.DefaultScope, Sources: sourceViews(knowledgeScope, indexed),
			Emails: emailViews(knowledgeScope), Contacts: accountSourceViews(knowledgeScope, ports.KnowledgeContact),
		})
	}
	for _, provider := range settings.Providers {
		if provider.Kind == "openai" && provider.BaseURL != "" {
			view.Providers = append(view.Providers, KnowledgeProviderView{ID: provider.ID, Remote: ports.LeavesMachine(provider.BaseURL, provider.Trusted)})
		}
	}
	return view, nil
}

// sourceViews are the sources of a scope with what the index holds of
// each: the indexed files a file source keeps, its exclusions left out;
// every indexed item of a kind with no reference.
func sourceViews(knowledgeScope ports.KnowledgeScope, indexed []ports.KnowledgeSource) []KnowledgeSourceView {
	out := []KnowledgeSourceView{}
	for _, source := range scope.Files(knowledgeScope) {
		view := KnowledgeSourceView{Path: source.Root, Kind: "missing", Excluded: append([]string{}, source.Exclude...)}
		if info, err := os.Stat(source.Root); err == nil {
			view.Kind = "file"
			if info.IsDir() {
				view.Kind = "folder"
			}
		}
		for _, entry := range indexed {
			if entry.Kind == ports.KnowledgeFile && source.Keeps(entry.Ref) {
				view.Files++
				view.Chunks += entry.Chunks
			}
		}
		out = append(out, view)
	}
	for _, source := range knowledgeScope.Sources {
		if !slices.Contains(offeredKinds, source.Kind) {
			continue
		}
		view := KnowledgeSourceView{Kind: source.Kind, Excluded: []string{}}
		for _, entry := range indexed {
			if entry.Kind == source.Kind {
				view.Files++
				view.Chunks += entry.Chunks
			}
		}
		out = append(out, view)
	}
	return out
}

// offeredKinds are the kinds with no reference a scope can include: the
// others come with their modules (ADR 0066).
var offeredKinds = []string{ports.KnowledgeNote, ports.KnowledgeConversation, ports.KnowledgeMemory}

// Choose opens the native picker and returns the files and folders the user
// picked; nothing when they cancel.
func (service *KnowledgeService) Choose() ([]string, error) {
	if service.dependencies.Pick == nil {
		return []string{}, nil
	}
	paths, err := service.dependencies.Pick()
	if err != nil {
		return nil, fail(err)
	}
	if paths == nil {
		paths = []string{}
	}
	return paths, nil
}

// CreateScope adds an empty scope named name, with an id of its own, and
// returns it.
func (service *KnowledgeService) CreateScope(name string) (KnowledgeScopeView, error) {
	settings := service.dependencies.Store.Current()
	id, err := newScopeID(settings.Knowledge)
	if err != nil {
		return KnowledgeScopeView{}, fail(err)
	}
	knowledgeScope := ports.KnowledgeScope{ID: id, Name: strings.TrimSpace(name)}
	settings.Knowledge.Scopes = append(settings.Knowledge.Scopes, knowledgeScope)
	if err := service.save(settings); err != nil {
		return KnowledgeScopeView{}, err
	}
	return KnowledgeScopeView{ID: knowledgeScope.ID, Name: knowledgeScope.Name, Sources: []KnowledgeSourceView{}, Emails: []KnowledgeEmailSourceView{},
		Contacts: []KnowledgeEmailSourceView{},
	}, nil
}

// RenameScope renames the scope id; its sources do not change.
func (service *KnowledgeService) RenameScope(id, name string) error {
	return service.editScope(id, func(knowledgeScope *ports.KnowledgeScope) error {
		knowledgeScope.Name = strings.TrimSpace(name)
		return nil
	})
}

// DeleteScope deletes the scope id, never the default one
// (knowledge.default_scope_locked). The next pass, which the save starts at
// once, forgets the sources no other scope uses.
func (service *KnowledgeService) DeleteScope(id string) error {
	settings := service.dependencies.Store.Current()
	if id == settings.Knowledge.DefaultScope {
		return fail(errcode.New(errcode.KnowledgeDefaultScopeLocked))
	}
	if _, ok := scope.Find(settings.Knowledge, id); !ok {
		return fail(errcode.New(errcode.KnowledgeScopeNotFound, "id", id))
	}
	settings.Knowledge.Scopes = slices.DeleteFunc(slices.Clone(settings.Knowledge.Scopes), func(knowledgeScope ports.KnowledgeScope) bool { return knowledgeScope.ID == id })
	return service.save(settings)
}

// AddScopeSources adds absolute files or folders to the scope id, once
// each, as file sources.
func (service *KnowledgeService) AddScopeSources(id string, paths []string) error {
	return service.editScope(id, func(knowledgeScope *ports.KnowledgeScope) error {
		for _, path := range paths {
			if strings.TrimSpace(path) == "" || !filepath.IsAbs(path) {
				return errcode.New(errcode.KnowledgeInvalidSource, "path", path)
			}
			path = filepath.Clean(path)
			if !slices.ContainsFunc(knowledgeScope.Sources, func(source ports.KnowledgeScopeSource) bool {
				return source.Kind == ports.KnowledgeFile && source.Ref == path
			}) {
				knowledgeScope.Sources = append(knowledgeScope.Sources, ports.KnowledgeScopeSource{Kind: ports.KnowledgeFile, Ref: path})
			}
		}
		return nil
	})
}

// AddScopeKind adds every item of a kind with no reference to the scope
// id, once: the notes, the conversations, the memory
// (knowledge.unknown_kind for a kind not offered).
// Whether the user agreed to send them to a remote embedder or store is
// asked before, by the section.
func (service *KnowledgeService) AddScopeKind(id, kind string) error {
	if !slices.Contains(offeredKinds, kind) {
		return fail(errcode.New(errcode.KnowledgeUnknownKind, "kind", kind))
	}
	return service.editScope(id, func(knowledgeScope *ports.KnowledgeScope) error {
		if !slices.ContainsFunc(knowledgeScope.Sources, func(source ports.KnowledgeScopeSource) bool { return source.Kind == kind }) {
			knowledgeScope.Sources = append(knowledgeScope.Sources, ports.KnowledgeScopeSource{Kind: kind})
		}
		return nil
	})
}

// AddEmailSource adds an email source to the scope id (ADR 0068): the mail
// of an account the settings declare (knowledge.unknown_account
// otherwise), with its rules. The same source twice is added once
// (scope.SameSource: no rules and an empty list of rules are the same).
func (service *KnowledgeService) AddEmailSource(id string, source ports.KnowledgeScopeSource) error {
	return service.addSource(ports.KnowledgeEmail, id, source)
}

// RemoveScopeKind removes a kind with no reference from the scope id; the
// next pass forgets its items unless another scope includes the kind.
func (service *KnowledgeService) RemoveScopeKind(id, kind string) error {
	return service.editScope(id, func(knowledgeScope *ports.KnowledgeScope) error {
		knowledgeScope.Sources = slices.DeleteFunc(slices.Clone(knowledgeScope.Sources), func(source ports.KnowledgeScopeSource) bool {
			return source.Kind == kind && source.Ref == ""
		})
		return nil
	})
}

// RemoveScopeSource removes the file source path from the scope id; the
// next pass, which the save starts at once, forgets its files unless
// another scope keeps them.
func (service *KnowledgeService) RemoveScopeSource(id, path string) error {
	return service.editScope(id, func(knowledgeScope *ports.KnowledgeScope) error {
		knowledgeScope.Sources = slices.DeleteFunc(slices.Clone(knowledgeScope.Sources), func(source ports.KnowledgeScopeSource) bool {
			return source.Kind == ports.KnowledgeFile && source.Ref == path
		})
		return nil
	})
}

// ExcludePaths leaves files or folders inside the file source of the
// scope id out of it (knowledge.invalid_rule_value for a path outside the
// source); the next pass forgets them unless another scope keeps them.
func (service *KnowledgeService) ExcludePaths(id, source string, paths []string) error {
	return service.editSource(id, source, func(source *ports.KnowledgeScopeSource) {
		for _, path := range paths {
			rule := ports.KnowledgeRule{Dimension: ports.RulePath, Value: filepath.Clean(path)}
			if !slices.Contains(source.Exclude, rule) {
				source.Exclude = append(source.Exclude, rule)
			}
		}
	})
}

// IncludePath takes back into the file source of the scope id a path it
// excluded.
func (service *KnowledgeService) IncludePath(id, source, path string) error {
	return service.editSource(id, source, func(source *ports.KnowledgeScopeSource) {
		source.Exclude = slices.DeleteFunc(slices.Clone(source.Exclude), func(rule ports.KnowledgeRule) bool {
			return rule.Dimension == ports.RulePath && rule.Value == path
		})
	})
}

// editSource applies edit to the file source of the scope id
// (knowledge.invalid_source when the scope has none at that path).
func (service *KnowledgeService) editSource(id, source string, edit func(*ports.KnowledgeScopeSource)) error {
	return service.editScope(id, func(knowledgeScope *ports.KnowledgeScope) error {
		i := slices.IndexFunc(knowledgeScope.Sources, func(candidate ports.KnowledgeScopeSource) bool {
			return candidate.Kind == ports.KnowledgeFile && candidate.Ref == source
		})
		if i < 0 {
			return errcode.New(errcode.KnowledgeInvalidSource, "path", source)
		}
		edit(&knowledgeScope.Sources[i])
		return nil
	})
}

// editScope applies edit to the scope id (knowledge.scope_not_found when
// there is none), checks the scopes and saves them.
func (service *KnowledgeService) editScope(id string, edit func(*ports.KnowledgeScope) error) error {
	settings := service.dependencies.Store.Current()
	i := slices.IndexFunc(settings.Knowledge.Scopes, func(knowledgeScope ports.KnowledgeScope) bool { return knowledgeScope.ID == id })
	if i < 0 {
		return fail(errcode.New(errcode.KnowledgeScopeNotFound, "id", id))
	}
	// A copy: the settings saved are compared with the edited ones.
	settings.Knowledge.Scopes = slices.Clone(settings.Knowledge.Scopes)
	settings.Knowledge.Scopes[i].Sources = slices.Clone(settings.Knowledge.Scopes[i].Sources)
	if err := edit(&settings.Knowledge.Scopes[i]); err != nil {
		return fail(err)
	}
	return service.save(settings)
}

// newScopeID is a random id no scope of knowledgeSettings has.
func newScopeID(knowledgeSettings ports.KnowledgeSettings) (string, error) {
	for {
		random := make([]byte, 6)
		if _, err := rand.Read(random); err != nil {
			return "", fmt.Errorf("scope id: %w", err)
		}
		id := hex.EncodeToString(random)
		if _, taken := scope.Find(knowledgeSettings, id); !taken {
			return id, nil
		}
	}
}

// SetEmbedder chooses the embedder: no provider is none (the semantic
// search is then embedding.not_configured); a
// provider needs an OpenAI-compatible provider of the settings, a model and
// its dimensions. The Kleia toolkit (ports.KleiaToolkit, ADR 0065) needs
// only the dimensions: an empty model is the toolkit's. The interface
// announces the full reindex before calling.
// Choosing a provider the content leaves the machine for
// (ports.LeavesMachine) stores the user's consent, dated; it is kept
// while the same provider and model are saved again. A change of provider
// writes one line to the application log. Nothing is sent to the provider.
func (service *KnowledgeService) SetEmbedder(view KnowledgeEmbedderView) error {
	settings := service.dependencies.Store.Current()
	previous := settings.Knowledge.Embedder
	choice := ports.KnowledgeEmbedder{}
	if view.Provider != "" {
		baseURL, trusted, err := endpointOf(settings, view.Provider)
		if err != nil {
			return err
		}
		var fields []errcode.FieldError
		if strings.TrimSpace(view.Model) == "" && view.Provider != ports.KleiaToolkit {
			fields = append(fields, errcode.FieldError{InstancePath: "/model", Keyword: "required"})
		}
		if view.Dimensions <= 0 {
			fields = append(fields, errcode.FieldError{InstancePath: "/dimensions", Keyword: "minimum", Params: map[string]string{"limit": "1"}})
		}
		if len(fields) > 0 {
			return fail(errcode.New(errcode.KnowledgeInvalidEmbedder).WithFields(fields))
		}
		choice = ports.KnowledgeEmbedder{
			CapabilityChoice: ports.CapabilityChoice{Provider: view.Provider, Model: strings.TrimSpace(view.Model)},
			Dimensions:       view.Dimensions,
		}
		if ports.LeavesMachine(baseURL, trusted) {
			choice.ConsentedAt = previous.ConsentedAt
			if previous.CapabilityChoice != choice.CapabilityChoice || choice.ConsentedAt.IsZero() {
				choice.ConsentedAt = service.dependencies.Now().UTC().Truncate(time.Second)
			}
		}
	}
	settings.Knowledge.Embedder = choice
	if err := service.save(settings); err != nil {
		return err
	}
	if previous.Provider != choice.Provider {
		slog.Info("provider choice changed", "capability", string(ports.CapabilityEmbedding),
			"from", embedderID(previous.CapabilityChoice), "to", embedderID(choice.CapabilityChoice))
	}
	return nil
}

// embedderID names an embedder choice in the application log: its
// provider, "none" when no embedder is chosen (E38-17: there is no local
// embedder any more).
func embedderID(choice ports.CapabilityChoice) string {
	if !choice.Chosen() {
		return "none"
	}
	return choice.Provider
}

// TestEmbedder sends one probe text to the model of the form and returns
// the size of its vectors; it saves nothing. An empty model of the Kleia
// toolkit is the toolkit's. A size given that differs is
// knowledge.embedder_dimensions_mismatch {expected, actual}.
func (service *KnowledgeService) TestEmbedder(ctx context.Context, choice KnowledgeEmbedderView) (KnowledgeEmbedderTestView, error) {
	// The toolkit's probe needs its id alone: the composition root reads
	// the toolkit's settings (Probe).
	provider := ports.ProviderConfig{ID: ports.KleiaToolkit}
	if choice.Provider != ports.KleiaToolkit {
		resolved, err := openAIProvider(service.dependencies.Store.Current(), choice.Provider)
		if err != nil {
			return KnowledgeEmbedderTestView{}, err
		}
		provider = resolved
	}
	model := embedder.ModelOf(ports.CapabilityChoice{Provider: choice.Provider, Model: strings.TrimSpace(choice.Model)})
	if model == "" {
		return KnowledgeEmbedderTestView{}, fail(errcode.New(errcode.KnowledgeInvalidEmbedder).WithFields(
			[]errcode.FieldError{{InstancePath: "/model", Keyword: "required"}}))
	}
	if service.dependencies.Probe == nil {
		return KnowledgeEmbedderTestView{}, fail(errcode.New(errcode.KnowledgeEmbedderUnavailable))
	}
	dimensions, err := service.dependencies.Probe(ctx, provider, model)
	if err != nil {
		return KnowledgeEmbedderTestView{}, fail(err)
	}
	if choice.Dimensions > 0 && dimensions != choice.Dimensions {
		return KnowledgeEmbedderTestView{}, fail(errcode.New(errcode.KnowledgeEmbedderDimensionsMismatch,
			"expected", strconv.Itoa(choice.Dimensions), "actual", strconv.Itoa(dimensions)))
	}
	return KnowledgeEmbedderTestView{Dimensions: dimensions}, nil
}

// endpointOf is where a choice of the embedding or the transcription
// capability sends the content, for its consent: the Kleia toolkit's
// address and trust (ADR 0084: the toolkit is no provider), or those of
// the OpenAI-compatible provider it names (openAIProvider).
func endpointOf(settings ports.Settings, id string) (baseURL string, trusted bool, err error) {
	if id == ports.KleiaToolkit {
		return settings.Toolkit.BaseURL(), settings.Toolkit.Trusted, nil
	}
	provider, err := openAIProvider(settings, id)
	return provider.BaseURL, provider.Trusted, err
}

// openAIProvider is the provider of the settings a choice of the
// embedding or the transcription capability names
// (ports.ResolveProvider), if it speaks the OpenAI APIs;
// settings.unknown_provider otherwise, the Kleia toolkit included.
func openAIProvider(settings ports.Settings, id string) (ports.ProviderConfig, error) {
	provider, ok := ports.ResolveProvider(settings, id)
	if id == "" || !ok || provider.Kind != "openai" {
		return ports.ProviderConfig{}, fail(errcode.New(errcode.SettingsUnknownProvider, "id", id))
	}
	return provider, nil
}

// choiceID names a choice in the application log: its provider, "local"
// for the local SQLite index or this computer's transcription runtime.
func choiceID(choice ports.CapabilityChoice) string {
	if !choice.Chosen() {
		return "local"
	}
	return choice.Provider
}

// save checks and saves the settings, then starts a pass. The email
// sources the save adds or changes must name an account of the settings;
// those it leaves as they are may name a removed one (ADR 0068).
func (service *KnowledgeService) save(settings ports.Settings) error {
	if err := scope.Validate(settings.Knowledge); err != nil {
		return fail(err)
	}
	accounts := slices.Collect(maps.Keys(settings.Modules[email.ID].Accounts))
	if err := scope.ValidateAccounts(service.dependencies.Store.Current().Knowledge, settings.Knowledge, accounts); err != nil {
		return fail(err)
	}
	if err := service.dependencies.Store.Save(settings); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	service.dependencies.Applied(settings)
	return nil
}
