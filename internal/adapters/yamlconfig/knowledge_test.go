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
		ge.Dimensions != se.Dimensions || !ge.ConsentedAt.Equal(se.ConsentedAt) {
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
		"consent date":     "providers:\n  - {id: openai, kind: openai, base_url: 'https://x/v1'}\nknowledge:\n  embedder: {provider: openai, model: m, dimensions: 4, consented_at: yesterday}\n",
		"store kind":       "knowledge:\n  store: {kind: milvus, url: 'http://x'}\n",
		"store address":    "knowledge:\n  store: {kind: qdrant, url: 'ftp://x'}\n",
		"store key":        "knowledge:\n  store: {kind: qdrant, url: 'http://x', api_key: 'QD secret 4711'}\n",
		"store consent":    "knowledge:\n  store: {kind: qdrant, url: 'http://x', consented_at: yesterday}\n",
	} {
		if _, problems := yamlconfig.Parse([]byte("version: 1\n" + yaml)); len(problems) == 0 {
			t.Errorf("%s: accepted", name)
		}
	}
	if runtime.GOOS == "windows" {
		return // "/a" is not an absolute path there
	}
	s, problems := yamlconfig.Parse([]byte("version: 1\nknowledge:\n  sources: [/a/../b]\n"))
	if len(problems) != 0 || s.Knowledge.Sources[0] != "/b" || s.Knowledge.Embedder.Chosen() {
		t.Errorf("%v %+v", problems, s.Knowledge)
	}
}

// A file written before E38-17 may hold the idle delay of the removed
// embedded embedder: it loads, and is written back without it.
func TestKnowledgeIdleSecondsIsIgnored(t *testing.T) {
	s, problems := yamlconfig.Parse([]byte("version: 1\nknowledge:\n  idle_seconds: 90\n"))
	if len(problems) != 0 {
		t.Fatalf("problems %v", problems)
	}
	data, err := yamlconfig.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "idle_seconds") || strings.Contains(string(data), "knowledge") {
		t.Errorf("written back:\n%s", data)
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

// The Kleia toolkit is chosen by its endpoint kind, not a provider of the
// list, and its model may be left empty (ADR 0065, E38-14); its dimensions
// stay required.
func TestKnowledgeEmbedderOnTheToolkit(t *testing.T) {
	s, problems := yamlconfig.Parse([]byte("version: 1\nknowledge:\n  embedder: {provider: kleia_toolkit, dimensions: 768}\n"))
	if e := s.Knowledge.Embedder; len(problems) != 0 || e.Provider != ports.KleiaToolkit || e.Model != "" || e.Dimensions != 768 {
		t.Fatalf("%v %+v", problems, e)
	}
	data, err := yamlconfig.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if back, problems := yamlconfig.Parse(data); len(problems) != 0 || back.Knowledge.Embedder != s.Knowledge.Embedder {
		t.Errorf("%v %+v\n%s", problems, back.Knowledge.Embedder, data)
	}
	if _, problems := yamlconfig.Parse([]byte("version: 1\nknowledge:\n  embedder: {provider: kleia_toolkit}\n")); len(problems) != 1 {
		t.Errorf("no dimensions: %v", problems)
	}
}

// The vector store (E38-12): its key stays a reference, the collection
// defaults to "kleia", and a file without the section is the local index.
func TestKnowledgeStoreRoundTrip(t *testing.T) {
	s := yamlconfig.Defaults()
	s.Knowledge.Store = ports.KnowledgeStore{
		CapabilityChoice: ports.CapabilityChoice{Provider: ports.KnowledgeStoreQdrant},
		URL:              "https://qdrant.example.com:6333", APIKey: "provider/qdrant", APIKeyFor: "https://qdrant.example.com:6333",
		Collection: "notes", Trusted: true,
		ConsentedAt: time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC),
	}
	data, err := yamlconfig.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 {
		t.Fatalf("problems %v\n%s", problems, data)
	}
	g := got.Knowledge.Store
	if g.CapabilityChoice != s.Knowledge.Store.CapabilityChoice || g.URL != s.Knowledge.Store.URL || g.APIKey != "provider/qdrant" ||
		g.APIKeyFor != "https://qdrant.example.com:6333" ||
		g.Collection != "notes" || !g.Trusted || !g.ConsentedAt.Equal(s.Knowledge.Store.ConsentedAt) {
		t.Fatalf("store %+v\n%s", g, data)
	}
	got, problems = yamlconfig.Parse([]byte("version: 1\nknowledge:\n  store: {kind: qdrant, url: 'http://localhost:6333'}\n"))
	if len(problems) != 0 || got.Knowledge.Store.Collection != "kleia" {
		t.Fatalf("%v %+v", problems, got.Knowledge.Store)
	}
	// The local index with a key kept for later writes only the reference.
	local := yamlconfig.Defaults()
	local.Knowledge.Store = ports.KnowledgeStore{APIKey: "provider/qdrant", URL: "ignored"}
	data, _ = yamlconfig.Marshal(local)
	if !strings.Contains(string(data), "api_key: provider/qdrant") || strings.Contains(string(data), "ignored") || strings.Contains(string(data), "kind") {
		t.Fatalf("local store:\n%s", data)
	}
	if got, problems := yamlconfig.Parse(data); len(problems) != 0 || !got.Knowledge.Store.Local() || got.Knowledge.Store.APIKey != "provider/qdrant" {
		t.Fatalf("%v %+v", problems, got.Knowledge.Store)
	}
}
