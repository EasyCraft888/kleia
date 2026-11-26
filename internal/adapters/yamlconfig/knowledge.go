package yamlconfig

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// knowledgeFile holds the semantic search settings (E16): the files and
// folders the user chose to index, the embedder, and the idle delay of the
// local engine.
type knowledgeFile struct {
	Sources     []string               `yaml:"sources,omitempty"`
	Embedder    *knowledgeEmbedderFile `yaml:"embedder,omitempty"`
	Store       *knowledgeStoreFile    `yaml:"store,omitempty"`
	IdleSeconds int                    `yaml:"idle_seconds,omitempty"`
}

// knowledgeStoreFile is the vector store (E38-12); absent is the local
// index. The key stays in the keychain: api_key is its reference.
type knowledgeStoreFile struct {
	Kind   string `yaml:"kind,omitempty"`
	URL    string `yaml:"url,omitempty"`
	APIKey string `yaml:"api_key,omitempty"`
	// APIKeyFor is the address the key was typed for: it is sent there
	// only.
	APIKeyFor   string `yaml:"api_key_for,omitempty"`
	Collection  string `yaml:"collection,omitempty"`
	Trusted     bool   `yaml:"trusted,omitempty"`
	ConsentedAt string `yaml:"consented_at,omitempty"`
}

// defaultCollection is the Qdrant collection when the file names none.
const defaultCollection = "kleia"

// store validates the vector store section.
func (f *knowledgeStoreFile) store(add func(string, ...any)) ports.KnowledgeStore {
	if f == nil {
		return ports.KnowledgeStore{}
	}
	out := ports.KnowledgeStore{APIKey: ports.SecretRef(f.APIKey), APIKeyFor: f.APIKeyFor}
	if f.APIKey != "" && !out.APIKey.Valid() {
		add("knowledge.store.api_key must be a reference to the keyring (e.g. provider/qdrant), never the key itself")
	}
	switch f.Kind {
	case "":
		return out
	case ports.KnowledgeStoreQdrant:
	default:
		add("knowledge.store.kind: unknown store %q", f.Kind)
		return out
	}
	if u, err := url.Parse(f.URL); err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		add("knowledge.store.url: an http or https address is required")
	}
	out.Provider, out.URL, out.Collection, out.Trusted = f.Kind, f.URL, f.Collection, f.Trusted
	if out.Collection == "" {
		out.Collection = defaultCollection
	}
	if f.ConsentedAt != "" {
		at, err := time.Parse(time.RFC3339, f.ConsentedAt)
		if err != nil {
			add("knowledge.store.consented_at: an RFC 3339 date is required")
		}
		out.ConsentedAt = at
	}
	return out
}

func storeToFile(s ports.KnowledgeStore) *knowledgeStoreFile {
	if s.Local() && s.APIKey == "" {
		return nil
	}
	f := &knowledgeStoreFile{APIKey: string(s.APIKey)}
	if s.APIKey != "" {
		f.APIKeyFor = s.APIKeyFor
	}
	if s.Chosen() {
		f.Kind, f.URL, f.Collection, f.Trusted = s.Provider, s.URL, s.Collection, s.Trusted
		if !s.ConsentedAt.IsZero() {
			f.ConsentedAt = s.ConsentedAt.UTC().Format(time.RFC3339)
		}
	}
	return f
}

type knowledgeEmbedderFile struct {
	Provider   string `yaml:"provider"`
	Model      string `yaml:"model"`
	Dimensions int    `yaml:"dimensions"`
	// ConsentedAt is the date of the consent to a remote provider, RFC 3339;
	// absent from the files written before E38-10.
	ConsentedAt string `yaml:"consented_at,omitempty"`
}

// knowledge validates the section; providers are the ids of the settings.
func (k *knowledgeFile) knowledge(providers map[string]bool, problems []string) (ports.KnowledgeSettings, []string) {
	var out ports.KnowledgeSettings
	if k == nil {
		return out, problems
	}
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	for i, s := range k.Sources {
		if strings.TrimSpace(s) == "" || !filepath.IsAbs(s) {
			add("knowledge.sources[%d]: an absolute path is required", i)
			continue
		}
		out.Sources = append(out.Sources, filepath.Clean(s))
	}
	if e := k.Embedder; e != nil && e.Provider != "" {
		// The Kleia toolkit is an endpoint, not a provider of the list; an
		// empty model is its own (ADR 0065).
		toolkit := e.Provider == ports.KleiaToolkit
		switch {
		case !providers[e.Provider] && !toolkit:
			add("knowledge.embedder.provider: unknown provider %q", e.Provider)
		case (e.Model == "" && !toolkit) || e.Dimensions <= 0:
			add("knowledge.embedder: a model and its dimensions are required")
		}
		out.Embedder = ports.KnowledgeEmbedder{
			CapabilityChoice: ports.CapabilityChoice{Provider: e.Provider, Model: e.Model}, Dimensions: e.Dimensions,
		}
		if e.ConsentedAt != "" {
			at, err := time.Parse(time.RFC3339, e.ConsentedAt)
			if err != nil {
				add("knowledge.embedder.consented_at: an RFC 3339 date is required")
			}
			out.Embedder.ConsentedAt = at
		}
	}
	out.Store = k.Store.store(add)
	if k.IdleSeconds < 0 {
		add("knowledge.idle_seconds: must be positive")
	}
	out.IdleSeconds = k.IdleSeconds
	return out, problems
}

func knowledgeToFile(k ports.KnowledgeSettings) *knowledgeFile {
	store := storeToFile(k.Store)
	if len(k.Sources) == 0 && k.Embedder.Local() && store == nil && k.IdleSeconds == 0 {
		return nil
	}
	f := &knowledgeFile{Sources: k.Sources, Store: store, IdleSeconds: k.IdleSeconds}
	if !k.Embedder.Local() {
		f.Embedder = &knowledgeEmbedderFile{Provider: k.Embedder.Provider, Model: k.Embedder.Model, Dimensions: k.Embedder.Dimensions}
		if !k.Embedder.ConsentedAt.IsZero() {
			f.Embedder.ConsentedAt = k.Embedder.ConsentedAt.UTC().Format(time.RFC3339)
		}
	}
	return f
}
