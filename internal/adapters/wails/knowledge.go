package wails

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/domain/cost"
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
}

// KnowledgeService is the "Semantic search" section of the settings: the
// sources the user indexes, the embedder, the progress. Every change is
// saved to the configuration file and starts an indexing pass.
type KnowledgeService struct {
	gated
	deps KnowledgeDeps
}

// NewKnowledgeService creates the service.
func NewKnowledgeService(d KnowledgeDeps) *KnowledgeService {
	if d.Applied == nil {
		d.Applied = func(ports.Settings) {}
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
}

// KnowledgeEmbedderView is the chosen embedder; an empty provider is the
// local one.
type KnowledgeEmbedderView struct {
	Provider   string `json:"provider"`
	Model      string `json:"model"`
	Dimensions int    `json:"dimensions"`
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

// KnowledgeView is the section.
type KnowledgeView struct {
	Sources   []KnowledgeSourceView   `json:"sources"`
	Embedder  KnowledgeEmbedderView   `json:"embedder"`
	Providers []KnowledgeProviderView `json:"providers"`
	Progress  knowledge.Progress      `json:"progress"`
	Model     KnowledgeModelView      `json:"model"`
}

// Get returns the section.
func (s *KnowledgeService) Get(ctx context.Context) (KnowledgeView, error) {
	if err := s.closed(); err != nil {
		return KnowledgeView{}, err
	}
	settings := s.deps.Store.Current()
	indexed, err := s.deps.Indexed(ctx)
	if err != nil {
		return KnowledgeView{}, fail(err)
	}
	v := KnowledgeView{
		Sources:   []KnowledgeSourceView{},
		Providers: []KnowledgeProviderView{},
		Embedder: KnowledgeEmbedderView{
			Provider: settings.Knowledge.Embedder.Provider, Model: settings.Knowledge.Embedder.Model,
			Dimensions: settings.Knowledge.Embedder.Dimensions,
		},
		Progress: s.deps.Progress(),
		Model:    s.deps.Model(),
	}
	for _, src := range settings.Knowledge.Sources {
		view := KnowledgeSourceView{Path: src, Kind: "missing"}
		if info, err := os.Stat(src); err == nil {
			view.Kind = "file"
			if info.IsDir() {
				view.Kind = "folder"
			}
		}
		for _, i := range indexed {
			if i.Kind == ports.KnowledgeFile && under(i.Ref, src) {
				view.Files++
				view.Chunks += i.Chunks
			}
		}
		v.Sources = append(v.Sources, view)
	}
	for _, p := range settings.Providers {
		if p.Kind == "openai" && p.BaseURL != "" {
			v.Providers = append(v.Providers, KnowledgeProviderView{ID: p.ID, Remote: !cost.IsLocal(p)})
		}
	}
	return v, nil
}

// under tells whether path is root or inside it.
func under(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Choose opens the native picker and returns the files and folders the user
// picked; nothing when they cancel.
func (s *KnowledgeService) Choose() ([]string, error) {
	if err := s.closed(); err != nil {
		return nil, err
	}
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

// AddSources adds absolute files or folders to the sources, once each.
func (s *KnowledgeService) AddSources(paths []string) error {
	if err := s.closed(); err != nil {
		return err
	}
	settings := s.deps.Store.Current()
	for _, p := range paths {
		if strings.TrimSpace(p) == "" || !filepath.IsAbs(p) {
			return fail(errcode.New(errcode.KnowledgeInvalidSource, "path", p))
		}
		p = filepath.Clean(p)
		if !slices.Contains(settings.Knowledge.Sources, p) {
			settings.Knowledge.Sources = append(settings.Knowledge.Sources, p)
		}
	}
	return s.save(settings)
}

// RemoveSource removes a source; its chunks are forgotten by the next pass,
// which the save starts at once.
func (s *KnowledgeService) RemoveSource(path string) error {
	if err := s.closed(); err != nil {
		return err
	}
	settings := s.deps.Store.Current()
	settings.Knowledge.Sources = slices.DeleteFunc(slices.Clone(settings.Knowledge.Sources), func(p string) bool { return p == path })
	return s.save(settings)
}

// SetEmbedder chooses the embedder: no provider is the local one; a
// provider needs an OpenAI-compatible provider of the settings, a model and
// its dimensions. The interface announces the full reindex before calling.
func (s *KnowledgeService) SetEmbedder(e KnowledgeEmbedderView) error {
	if err := s.closed(); err != nil {
		return err
	}
	settings := s.deps.Store.Current()
	choice := ports.KnowledgeEmbedder{}
	if e.Provider != "" {
		i := slices.IndexFunc(settings.Providers, func(p ports.ProviderConfig) bool { return p.ID == e.Provider })
		if i < 0 || settings.Providers[i].Kind != "openai" {
			return fail(errcode.New(errcode.SettingsUnknownProvider, "id", e.Provider))
		}
		var fields []errcode.FieldError
		if strings.TrimSpace(e.Model) == "" {
			fields = append(fields, errcode.FieldError{InstancePath: "/model", Keyword: "required"})
		}
		if e.Dimensions <= 0 {
			fields = append(fields, errcode.FieldError{InstancePath: "/dimensions", Keyword: "minimum", Params: map[string]string{"limit": "1"}})
		}
		if len(fields) > 0 {
			return fail(errcode.New(errcode.KnowledgeInvalidEmbedder).WithFields(fields))
		}
		choice = ports.KnowledgeEmbedder{Provider: e.Provider, Model: strings.TrimSpace(e.Model), Dimensions: e.Dimensions}
	}
	settings.Knowledge.Embedder = choice
	return s.save(settings)
}

func (s *KnowledgeService) save(settings ports.Settings) error {
	if err := s.deps.Store.Save(settings); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	s.deps.Applied(settings)
	return nil
}
