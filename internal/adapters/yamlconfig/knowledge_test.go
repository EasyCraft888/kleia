package yamlconfig_test

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

func TestKnowledgeRoundTrip(t *testing.T) {
	root := t.TempDir()
	s := yamlconfig.Defaults()
	s.Providers = []ports.ProviderConfig{{ID: "openai", Kind: "openai", BaseURL: "https://api.openai.com/v1"}}
	s.Knowledge = ports.KnowledgeSettings{
		Sources: []string{filepath.Join(root, "Notes"), filepath.Join(root, "plan.md")},
		Embedder: ports.KnowledgeEmbedder{
			CapabilityChoice: ports.CapabilityChoice{Provider: "openai", Model: "text-embedding-3-small"}, Dimensions: 1536,
			ConsentedAt: time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC),
		},
		IdleSeconds: 90,
	}
	data, err := yamlconfig.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 {
		t.Fatalf("problems %v\n%s", problems, data)
	}
	ge, se := got.Knowledge.Embedder, s.Knowledge.Embedder
	if !slices.Equal(got.Knowledge.Sources, s.Knowledge.Sources) || ge.CapabilityChoice != se.CapabilityChoice ||
		ge.Dimensions != se.Dimensions || !ge.ConsentedAt.Equal(se.ConsentedAt) || got.Knowledge.IdleSeconds != 90 {
		t.Fatalf("knowledge %+v", got.Knowledge)
	}
	// The defaults write no knowledge section.
	data, _ = yamlconfig.Marshal(yamlconfig.Defaults())
	if strings.Contains(string(data), "knowledge") {
		t.Errorf("default settings:\n%s", data)
	}
	clone := got.Clone()
	clone.Knowledge.Sources[0] = "/changed"
	if got.Knowledge.Sources[0] == "/changed" {
		t.Error("Clone shares the sources")
	}
}

func TestKnowledgeValidation(t *testing.T) {
	for name, yaml := range map[string]string{
		"relative source":  "knowledge:\n  sources: [notes]\n",
		"empty source":     "knowledge:\n  sources: ['']\n",
		"unknown provider": "knowledge:\n  embedder: {provider: gone, model: m, dimensions: 4}\n",
		"no model":         "providers:\n  - {id: openai, kind: openai, base_url: 'https://x/v1'}\nknowledge:\n  embedder: {provider: openai, dimensions: 4}\n",
		"negative idle":    "knowledge:\n  idle_seconds: -1\n",
		"consent date":     "providers:\n  - {id: openai, kind: openai, base_url: 'https://x/v1'}\nknowledge:\n  embedder: {provider: openai, model: m, dimensions: 4, consented_at: yesterday}\n",
	} {
		if _, problems := yamlconfig.Parse([]byte("version: 1\n" + yaml)); len(problems) == 0 {
			t.Errorf("%s: accepted", name)
		}
	}
	if runtime.GOOS == "windows" {
		return // "/a" is not an absolute path there
	}
	s, problems := yamlconfig.Parse([]byte("version: 1\nknowledge:\n  sources: [/a/../b]\n"))
	if len(problems) != 0 || s.Knowledge.Sources[0] != "/b" || !s.Knowledge.Embedder.Local() {
		t.Errorf("%v %+v", problems, s.Knowledge)
	}
}

// A file written before E38-10 has no consent date: it is read unchanged,
// and written back without one.
func TestKnowledgeEmbedderWithoutConsent(t *testing.T) {
	yaml := "version: 1\nproviders:\n  - {id: lmstudio, kind: openai, base_url: 'http://localhost:1234/v1'}\n" +
		"knowledge:\n  embedder: {provider: lmstudio, model: nomic, dimensions: 768}\n"
	s, problems := yamlconfig.Parse([]byte(yaml))
	e := s.Knowledge.Embedder
	if len(problems) != 0 || e.Provider != "lmstudio" || e.Model != "nomic" || e.Dimensions != 768 || !e.ConsentedAt.IsZero() {
		t.Fatalf("%v %+v", problems, e)
	}
	data, err := yamlconfig.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "consented_at") {
		t.Errorf("a consent date was written:\n%s", data)
	}
}
