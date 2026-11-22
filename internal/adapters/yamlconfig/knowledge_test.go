package yamlconfig_test

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

func TestKnowledgeRoundTrip(t *testing.T) {
	root := t.TempDir()
	s := yamlconfig.Defaults()
	s.Providers = []ports.ProviderConfig{{ID: "openai", Kind: "openai", BaseURL: "https://api.openai.com/v1"}}
	s.Knowledge = ports.KnowledgeSettings{
		Sources:     []string{filepath.Join(root, "Notes"), filepath.Join(root, "plan.md")},
		Embedder:    ports.KnowledgeEmbedder{Provider: "openai", Model: "text-embedding-3-small", Dimensions: 1536},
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
	if !slices.Equal(got.Knowledge.Sources, s.Knowledge.Sources) || got.Knowledge.Embedder != s.Knowledge.Embedder || got.Knowledge.IdleSeconds != 90 {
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
