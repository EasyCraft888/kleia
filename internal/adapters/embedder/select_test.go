package embedder_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func TestSelect(t *testing.T) {
	local := embedder.NewLocal(embedder.LocalOptions{})
	providers := []ports.ProviderConfig{
		{ID: "claude", Kind: "anthropic"},
		{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1", Local: true},
	}
	if e, err := embedder.Select(ports.KnowledgeEmbedder{}, providers, local, nil, nil); err != nil || e != local {
		t.Fatalf("no choice: %v %v", e, err)
	}
	e, err := embedder.Select(choice("lmstudio", "nomic", 768), providers, local, nil, nil)
	if err != nil || e.Model().ID != "lmstudio/nomic" {
		t.Fatalf("provider: %v %v", e, err)
	}
	if _, err := embedder.Select(choice("gone", "m", 1), providers, local, nil, nil); err == nil {
		t.Fatal("unknown provider accepted")
	} else if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsUnknownProvider {
		t.Fatalf("unknown provider: %v", err)
	}
	if _, err := embedder.Select(choice("claude", "m", 1), providers, local, nil, nil); err == nil {
		t.Fatal("anthropic accepted")
	}
}

func choice(provider, model string, dims int) ports.KnowledgeEmbedder {
	return ports.KnowledgeEmbedder{CapabilityChoice: ports.CapabilityChoice{Provider: provider, Model: model}, Dimensions: dims}
}
