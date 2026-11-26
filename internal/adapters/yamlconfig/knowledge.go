package yamlconfig

import (
	"fmt"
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
	IdleSeconds int                    `yaml:"idle_seconds,omitempty"`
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
		switch {
		case !providers[e.Provider]:
			add("knowledge.embedder.provider: unknown provider %q", e.Provider)
		case e.Model == "" || e.Dimensions <= 0:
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
	if k.IdleSeconds < 0 {
		add("knowledge.idle_seconds: must be positive")
	}
	out.IdleSeconds = k.IdleSeconds
	return out, problems
}

func knowledgeToFile(k ports.KnowledgeSettings) *knowledgeFile {
	if len(k.Sources) == 0 && k.Embedder.Local() && k.IdleSeconds == 0 {
		return nil
	}
	f := &knowledgeFile{Sources: k.Sources, IdleSeconds: k.IdleSeconds}
	if !k.Embedder.Local() {
		f.Embedder = &knowledgeEmbedderFile{Provider: k.Embedder.Provider, Model: k.Embedder.Model, Dimensions: k.Embedder.Dimensions}
		if !k.Embedder.ConsentedAt.IsZero() {
			f.Embedder.ConsentedAt = k.Embedder.ConsentedAt.UTC().Format(time.RFC3339)
		}
	}
	return f
}
