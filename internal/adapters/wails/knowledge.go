package wails

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// Events of the semantic search (E16).
const (
	// KnowledgeProgressEvent carries the indexer's progress
	// (knowledge.Progress) at every change.
	KnowledgeProgressEvent = "knowledge:progress"
	// KnowledgeModelEvent carries the download of the local model
	// (embedmodel.Progress: done and total bytes).
	KnowledgeModelEvent = "knowledge:model"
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
	// Model describes the local model.
	Model func() KnowledgeModelView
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
}

// KnowledgeService is the "Semantic search" section of the settings: the
// sources the user indexes, the embedder, the progress. Every change is
// saved to the configuration file and starts an indexing pass.
type KnowledgeService struct {
	deps KnowledgeDeps
}

// NewKnowledgeService creates the service.
func NewKnowledgeService(d KnowledgeDeps) *KnowledgeService {
	if d.Applied == nil {
		d.Applied = func(ports.Settings) {}
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	return &KnowledgeService{deps: d}
}

// KnowledgeSourceView is a source of the settings and its state.
type KnowledgeSourceView struct {
	Path string `json:"path"`
	// Kind: folder, file, or missing (the path no longer exists).
	Kind string `json:"kind"`
	// Files and Chunks are what the index holds of the source.
	Files  int `json:"files"`
	Chunks int `json:"chunks"`
	// Excluded are the files and folders inside it the scope leaves out.
	Excluded []string `json:"excluded"`
}

// KnowledgeEmbedderView is the chosen embedder; an empty provider is the
// local one.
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
}

// KnowledgeModelView is the local model: its size, whether it is
// downloaded, and whether this build embeds the local engine.
type KnowledgeModelView struct {
	ID      string `json:"id"`
	Size    int64  `json:"size"`
	Present bool   `json:"present"`
	Runtime bool   `json:"runtime"`
}

// KnowledgeScopeView is a named scope (ADR 0064) and its file sources.
type KnowledgeScopeView struct {
	ID      string                `json:"id"`
	Name    string                `json:"name"`
	Default bool                  `json:"default"`
	Sources []KnowledgeSourceView `json:"sources"`
}

// KnowledgeView is the section.
type KnowledgeView struct {
	Scopes    []KnowledgeScopeView    `json:"scopes"`
	Embedder  KnowledgeEmbedderView   `json:"embedder"`
	Providers []KnowledgeProviderView `json:"providers"`
	Progress  knowledge.Progress      `json:"progress"`
	Model     KnowledgeModelView      `json:"model"`
	Store     KnowledgeStoreStateView `json:"store"`
}

// Get returns the section.
func (s *KnowledgeService) Get(ctx context.Context) (KnowledgeView, error) {
	settings := s.deps.Store.Current()
	indexed, storeErr, err := s.indexed(ctx, settings.Knowledge.Store)
	if err != nil {
		return KnowledgeView{}, err
	}
	v := KnowledgeView{
		Scopes:    []KnowledgeScopeView{},
		Providers: []KnowledgeProviderView{},
		Embedder: KnowledgeEmbedderView{
			Provider: settings.Knowledge.Embedder.Provider, Model: settings.Knowledge.Embedder.Model,
			Dimensions: settings.Knowledge.Embedder.Dimensions,
		},
		Progress: s.deps.Progress(),
		Model:    s.deps.Model(),
	}
	v.Store = storeState(settings.Knowledge.Store, v.Progress, storeErr)
	for _, sc := range settings.Knowledge.Scopes {
		v.Scopes = append(v.Scopes, KnowledgeScopeView{
			ID: sc.ID, Name: sc.Name, Default: sc.ID == settings.Knowledge.DefaultScope, Sources: sourceViews(sc, indexed),
		})
	}
	for _, p := range settings.Providers {
		if p.Kind == "openai" && p.BaseURL != "" {
			v.Providers = append(v.Providers, KnowledgeProviderView{ID: p.ID, Remote: ports.LeavesMachine(p.BaseURL, p.Trusted)})
		}
	}
	return v, nil
}

// sourceViews are the file sources of a scope with what the index holds
// of each: the indexed files the source keeps, its exclusions left out.
func sourceViews(sc ports.KnowledgeScope, indexed []ports.KnowledgeSource) []KnowledgeSourceView {
	out := []KnowledgeSourceView{}
	for _, src := range scope.Files(sc) {
		view := KnowledgeSourceView{Path: src.Root, Kind: "missing", Excluded: append([]string{}, src.Exclude...)}
		if info, err := os.Stat(src.Root); err == nil {
			view.Kind = "file"
			if info.IsDir() {
				view.Kind = "folder"
			}
		}
		for _, i := range indexed {
			if i.Kind == ports.KnowledgeFile && src.Keeps(i.Ref) {
				view.Files++
				view.Chunks += i.Chunks
			}
		}
		out = append(out, view)
	}
	return out
}

// Choose opens the native picker and returns the files and folders the user
// picked; nothing when they cancel.
func (s *KnowledgeService) Choose() ([]string, error) {
	if s.deps.Pick == nil {
		return []string{}, nil
	}
	paths, err := s.deps.Pick()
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
func (s *KnowledgeService) CreateScope(name string) (KnowledgeScopeView, error) {
	settings := s.deps.Store.Current()
	id, err := newScopeID(settings.Knowledge)
	if err != nil {
		return KnowledgeScopeView{}, fail(err)
	}
	sc := ports.KnowledgeScope{ID: id, Name: strings.TrimSpace(name)}
	settings.Knowledge.Scopes = append(settings.Knowledge.Scopes, sc)
	if err := s.save(settings); err != nil {
		return KnowledgeScopeView{}, err
	}
	return KnowledgeScopeView{ID: sc.ID, Name: sc.Name, Sources: []KnowledgeSourceView{}}, nil
}

// RenameScope renames the scope id; its sources do not change.
func (s *KnowledgeService) RenameScope(id, name string) error {
	return s.editScope(id, func(sc *ports.KnowledgeScope) error {
		sc.Name = strings.TrimSpace(name)
		return nil
	})
}

// DeleteScope deletes the scope id, never the default one
// (knowledge.default_scope_locked). The next pass, which the save starts at
// once, forgets the sources no other scope uses.
func (s *KnowledgeService) DeleteScope(id string) error {
	settings := s.deps.Store.Current()
	if id == settings.Knowledge.DefaultScope {
		return fail(errcode.New(errcode.KnowledgeDefaultScopeLocked))
	}
	if _, ok := scope.Find(settings.Knowledge, id); !ok {
		return fail(errcode.New(errcode.KnowledgeScopeNotFound, "id", id))
	}
	settings.Knowledge.Scopes = slices.DeleteFunc(slices.Clone(settings.Knowledge.Scopes), func(sc ports.KnowledgeScope) bool { return sc.ID == id })
	return s.save(settings)
}

// AddScopeSources adds absolute files or folders to the scope id, once
// each, as file sources.
func (s *KnowledgeService) AddScopeSources(id string, paths []string) error {
	return s.editScope(id, func(sc *ports.KnowledgeScope) error {
		for _, p := range paths {
			if strings.TrimSpace(p) == "" || !filepath.IsAbs(p) {
				return errcode.New(errcode.KnowledgeInvalidSource, "path", p)
			}
			p = filepath.Clean(p)
			if !slices.ContainsFunc(sc.Sources, func(src ports.KnowledgeScopeSource) bool { return src.Kind == ports.KnowledgeFile && src.Ref == p }) {
				sc.Sources = append(sc.Sources, ports.KnowledgeScopeSource{Kind: ports.KnowledgeFile, Ref: p})
			}
		}
		return nil
	})
}

// RemoveScopeSource removes the file source path from the scope id; the
// next pass, which the save starts at once, forgets its files unless
// another scope keeps them.
func (s *KnowledgeService) RemoveScopeSource(id, path string) error {
	return s.editScope(id, func(sc *ports.KnowledgeScope) error {
		sc.Sources = slices.DeleteFunc(slices.Clone(sc.Sources), func(src ports.KnowledgeScopeSource) bool {
			return src.Kind == ports.KnowledgeFile && src.Ref == path
		})
		return nil
	})
}

// ExcludePaths leaves files or folders inside the file source of the
// scope id out of it (knowledge.invalid_rule_value for a path outside the
// source); the next pass forgets them unless another scope keeps them.
func (s *KnowledgeService) ExcludePaths(id, source string, paths []string) error {
	return s.editSource(id, source, func(src *ports.KnowledgeScopeSource) {
		for _, p := range paths {
			r := ports.KnowledgeRule{Dimension: ports.RulePath, Value: filepath.Clean(p)}
			if !slices.Contains(src.Exclude, r) {
				src.Exclude = append(src.Exclude, r)
			}
		}
	})
}

// IncludePath takes back into the file source of the scope id a path it
// excluded.
func (s *KnowledgeService) IncludePath(id, source, path string) error {
	return s.editSource(id, source, func(src *ports.KnowledgeScopeSource) {
		src.Exclude = slices.DeleteFunc(slices.Clone(src.Exclude), func(r ports.KnowledgeRule) bool {
			return r.Dimension == ports.RulePath && r.Value == path
		})
	})
}

// editSource applies edit to the file source of the scope id
// (knowledge.invalid_source when the scope has none at that path).
func (s *KnowledgeService) editSource(id, source string, edit func(*ports.KnowledgeScopeSource)) error {
	return s.editScope(id, func(sc *ports.KnowledgeScope) error {
		i := slices.IndexFunc(sc.Sources, func(src ports.KnowledgeScopeSource) bool {
			return src.Kind == ports.KnowledgeFile && src.Ref == source
		})
		if i < 0 {
			return errcode.New(errcode.KnowledgeInvalidSource, "path", source)
		}
		edit(&sc.Sources[i])
		return nil
	})
}

// editScope applies edit to the scope id (knowledge.scope_not_found when
// there is none), checks the scopes and saves them.
func (s *KnowledgeService) editScope(id string, edit func(*ports.KnowledgeScope) error) error {
	settings := s.deps.Store.Current()
	i := slices.IndexFunc(settings.Knowledge.Scopes, func(sc ports.KnowledgeScope) bool { return sc.ID == id })
	if i < 0 {
		return fail(errcode.New(errcode.KnowledgeScopeNotFound, "id", id))
	}
	if err := edit(&settings.Knowledge.Scopes[i]); err != nil {
		return fail(err)
	}
	return s.save(settings)
}

// newScopeID is a random id no scope of k has.
func newScopeID(k ports.KnowledgeSettings) (string, error) {
	for {
		b := make([]byte, 6)
		if _, err := rand.Read(b); err != nil {
			return "", fmt.Errorf("scope id: %w", err)
		}
		id := hex.EncodeToString(b)
		if _, taken := scope.Find(k, id); !taken {
			return id, nil
		}
	}
}

// SetEmbedder chooses the embedder: no provider is the local one; a
// provider needs an OpenAI-compatible provider of the settings, a model and
// its dimensions. The Kleia toolkit (ports.KleiaToolkit, ADR 0065) needs
// only the dimensions: an empty model is the toolkit's. The interface
// announces the full reindex before calling.
// Choosing a provider the content leaves the machine for
// (ports.LeavesMachine) stores the user's consent, dated; it is kept
// while the same provider and model are saved again. A change of provider
// writes one line to the application log. Nothing is sent to the provider.
func (s *KnowledgeService) SetEmbedder(e KnowledgeEmbedderView) error {
	settings := s.deps.Store.Current()
	previous := settings.Knowledge.Embedder
	choice := ports.KnowledgeEmbedder{}
	if e.Provider != "" {
		provider, err := embeddingProvider(settings, e.Provider)
		if err != nil {
			return err
		}
		var fields []errcode.FieldError
		if strings.TrimSpace(e.Model) == "" && e.Provider != ports.KleiaToolkit {
			fields = append(fields, errcode.FieldError{InstancePath: "/model", Keyword: "required"})
		}
		if e.Dimensions <= 0 {
			fields = append(fields, errcode.FieldError{InstancePath: "/dimensions", Keyword: "minimum", Params: map[string]string{"limit": "1"}})
		}
		if len(fields) > 0 {
			return fail(errcode.New(errcode.KnowledgeInvalidEmbedder).WithFields(fields))
		}
		choice = ports.KnowledgeEmbedder{
			CapabilityChoice: ports.CapabilityChoice{Provider: e.Provider, Model: strings.TrimSpace(e.Model)},
			Dimensions:       e.Dimensions,
		}
		if ports.LeavesMachine(provider.BaseURL, provider.Trusted) {
			choice.ConsentedAt = previous.ConsentedAt
			if previous.CapabilityChoice != choice.CapabilityChoice || choice.ConsentedAt.IsZero() {
				choice.ConsentedAt = s.deps.Now().UTC().Truncate(time.Second)
			}
		}
	}
	settings.Knowledge.Embedder = choice
	if err := s.save(settings); err != nil {
		return err
	}
	if previous.Provider != choice.Provider {
		slog.Info("provider choice changed", "capability", string(ports.CapabilityEmbedding),
			"from", choiceID(previous.CapabilityChoice), "to", choiceID(choice.CapabilityChoice))
	}
	return nil
}

// TestEmbedder sends one probe text to the model of the form and returns
// the size of its vectors; it saves nothing. An empty model of the Kleia
// toolkit is the toolkit's. A size given that differs is
// knowledge.embedder_dimensions_mismatch {expected, actual}.
func (s *KnowledgeService) TestEmbedder(ctx context.Context, e KnowledgeEmbedderView) (KnowledgeEmbedderTestView, error) {
	provider, err := embeddingProvider(s.deps.Store.Current(), e.Provider)
	if err != nil {
		return KnowledgeEmbedderTestView{}, err
	}
	model := embedder.ModelOf(ports.CapabilityChoice{Provider: e.Provider, Model: strings.TrimSpace(e.Model)})
	if model == "" {
		return KnowledgeEmbedderTestView{}, fail(errcode.New(errcode.KnowledgeInvalidEmbedder).WithFields(
			[]errcode.FieldError{{InstancePath: "/model", Keyword: "required"}}))
	}
	if s.deps.Probe == nil {
		return KnowledgeEmbedderTestView{}, fail(errcode.New(errcode.KnowledgeEmbedderUnavailable))
	}
	dims, err := s.deps.Probe(ctx, provider, model)
	if err != nil {
		return KnowledgeEmbedderTestView{}, fail(err)
	}
	if e.Dimensions > 0 && dims != e.Dimensions {
		return KnowledgeEmbedderTestView{}, fail(errcode.New(errcode.KnowledgeEmbedderDimensionsMismatch,
			"expected", strconv.Itoa(e.Dimensions), "actual", strconv.Itoa(dims)))
	}
	return KnowledgeEmbedderTestView{Dimensions: dims}, nil
}

// openAIProvider is the OpenAI-compatible provider of the settings named
// id (settings.unknown_provider otherwise): the providers that can embed
// and transcribe.
func openAIProvider(settings ports.Settings, id string) (ports.ProviderConfig, error) {
	i := slices.IndexFunc(settings.Providers, func(p ports.ProviderConfig) bool { return p.ID == id })
	if id == "" || i < 0 || settings.Providers[i].Kind != "openai" {
		return ports.ProviderConfig{}, fail(errcode.New(errcode.SettingsUnknownProvider, "id", id))
	}
	return settings.Providers[i], nil
}

// embeddingProvider is the provider an embedder choice names
// (embedder.ProviderOf: the Kleia toolkit, or a provider of the settings),
// if it speaks the OpenAI embeddings API; settings.unknown_provider
// otherwise.
func embeddingProvider(settings ports.Settings, id string) (ports.ProviderConfig, error) {
	p, ok := embedder.ProviderOf(settings, id)
	if id == "" || !ok || p.Kind != "openai" {
		return ports.ProviderConfig{}, fail(errcode.New(errcode.SettingsUnknownProvider, "id", id))
	}
	return p, nil
}

// choiceID names a choice in the application log: its provider, "local"
// for this computer's embedded runtime.
func choiceID(c ports.CapabilityChoice) string {
	if !c.Chosen() {
		return "local"
	}
	return c.Provider
}

func (s *KnowledgeService) save(settings ports.Settings) error {
	if err := scope.Validate(settings.Knowledge); err != nil {
		return fail(err)
	}
	if err := s.deps.Store.Save(settings); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	s.deps.Applied(settings)
	return nil
}
