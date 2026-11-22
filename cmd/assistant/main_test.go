package main

import (
	"testing"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/modules/askuser"
	"github.com/easycraft/kleia/internal/modules/memory"
	"github.com/easycraft/kleia/internal/ports"
)

// The core tools are Automatic by default; a rule of the user wins.
func TestCorePolicyDefaults(t *testing.T) {
	p, err := corePolicy(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{askuser.Name, memory.SaveName, memory.SearchName} {
		if got := p.Level(tool).Level; got != ports.LevelAuto {
			t.Errorf("%s: level %s, want auto by default", tool, got)
		}
	}
	if got := p.Level("websearch.search").Level; got != policy.DefaultLevel {
		t.Errorf("websearch.search: level %s, want the default", got)
	}
	p, err = corePolicy([]ports.PermissionRule{{Pattern: "memory.*", Level: ports.LevelConfirm}})
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Level(memory.SaveName).Level; got != ports.LevelConfirm {
		t.Errorf("memory.save with the user's rule memory.*: level %s, want confirm", got)
	}
}

// Only a save that changes what the indexer reads restarts its pass.
func TestKnowledgeInputsChangeOnlyWithTheirSettings(t *testing.T) {
	k := &knowledgeEngine{}
	base := ports.Settings{
		Providers: []ports.ProviderConfig{{ID: "ollama", BaseURL: "http://127.0.0.1:11434"}, {ID: "openai"}},
		Knowledge: ports.KnowledgeSettings{
			Sources:  []string{"/Users/me/notes"},
			Embedder: ports.KnowledgeEmbedder{Provider: "ollama", Model: "nomic", Dimensions: 768},
		},
	}
	k.remember(base.Clone())

	unrelated := base.Clone()
	unrelated.Permissions = []ports.PermissionRule{{Pattern: "files.*", Level: ports.LevelConfirm}}
	unrelated.Providers[1].BaseURL = "https://api.openai.example"
	if k.remember(unrelated) {
		t.Error("a permission or another provider changed: want no new pass")
	}

	source := unrelated.Clone()
	source.Knowledge.Sources = nil
	if !k.remember(source) {
		t.Error("a source removed: want a new pass")
	}

	address := source.Clone()
	address.Providers[0].BaseURL = "http://127.0.0.1:11435"
	if !k.remember(address) {
		t.Error("the embedder's provider moved: want a new pass")
	}
	if k.remember(address.Clone()) {
		t.Error("the same settings saved again: want no new pass")
	}
}
