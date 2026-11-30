package embedder_test

import (
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

func TestSelect(t *testing.T) {
	providers := []ports.ProviderConfig{
		{ID: "claude", Kind: "anthropic"},
		{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1", Local: true},
	}
	// No choice is no embedder: never a hidden default (E38-17).
	if selected, err := embedder.Select(settings(ports.KnowledgeEmbedder{}, providers), nil, nil, nil); selected != nil || embedder.Code(err) != errcode.EmbeddingNotConfigured {
		t.Fatalf("no choice: %v %v", selected, err)
	}
	// A model alone is no choice either.
	if _, err := embedder.Select(settings(choice("", "nomic", 768), providers), nil, nil, nil); embedder.Code(err) != errcode.EmbeddingNotConfigured {
		t.Fatalf("a model alone: %v", err)
	}
	selected, err := embedder.Select(settings(choice("lmstudio", "nomic", 768), providers), nil, nil, nil)
	if err != nil || selected.Model().ID != "lmstudio/nomic" {
		t.Fatalf("provider: %v %v", selected, err)
	}
	if _, err := embedder.Select(settings(choice("gone", "m", 1), providers), nil, nil, nil); err == nil {
		t.Fatal("unknown provider accepted")
	} else if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsUnknownProvider {
		t.Fatalf("unknown provider: %v", err)
	}
	if _, err := embedder.Select(settings(choice("claude", "m", 1), providers), nil, nil, nil); err == nil {
		t.Fatal("anthropic accepted")
	}
}

// toolkitFactory stands for the gateway's client: an embedder named after
// what it was built for.
func toolkitFactory(settings ports.ToolkitSettings, model string, dimensions int) ports.Embedder {
	return embeddertest.New(ports.EmbeddingModel{ID: settings.BaseURL() + " " + model, Dimensions: dimensions})
}

// The Kleia toolkit is chosen by its endpoint kind, with its own model when
// the choice names none (ADR 0065), and built by the gateway's client (ADR
// 0084).
func TestSelectTheToolkit(t *testing.T) {
	settings := settings(choice(ports.KleiaToolkit, "", 768), nil)
	selected, err := embedder.Select(settings, nil, nil, toolkitFactory)
	if err != nil || selected.Model() != (ports.EmbeddingModel{ID: ports.DefaultToolkitURL + " " + ports.ToolkitEmbeddingModel, Dimensions: 768}) {
		t.Fatalf("toolkit: %v %v", selected, err)
	}
	_, err = embedder.Select(settings, nil, nil, nil)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsProviderUnsupported || coded.Params["capability"] != "embedding" {
		t.Errorf("no toolkit client: %v", err)
	}
	settings.Toolkit = ports.ToolkitSettings{URL: "https://toolkit.example.com", Trusted: true}
	// The toolkit is no provider (E45-7): Select builds it from the
	// toolkit's settings alone.
	if provider, ok := ports.ResolveProvider(settings, ports.KleiaToolkit); ok {
		t.Fatalf("toolkit resolved as a provider: %+v", provider)
	}
	if got := embedder.ModelOf(ports.CapabilityChoice{Provider: ports.KleiaToolkit, Model: "other"}); got != "other" {
		t.Errorf("toolkit model named: %s", got)
	}
	if got := embedder.ModelOf(ports.CapabilityChoice{Provider: "lmstudio"}); got != "" {
		t.Errorf("another provider without model: %s", got)
	}
}

// A toolkit off loopback, not trusted, embeds nothing without a consent,
// whatever the file says (E38-21).
func TestSelectRefusesARemoteToolkitWithoutConsent(t *testing.T) {
	settings := settings(choice(ports.KleiaToolkit, "", 768), nil)
	settings.Toolkit = ports.ToolkitSettings{URL: "https://toolkit.example.com"}
	_, err := embedder.Select(settings, nil, nil, toolkitFactory)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.KnowledgeEmbedderConsentRequired || coded.Params["id"] != ports.KleiaToolkit {
		t.Fatalf("no consent: %v", err)
	}
	if got := embedder.Code(err); got != errcode.KnowledgeEmbedderConsentRequired {
		t.Errorf("Code = %s", got)
	}
	settings.Knowledge.Embedder.ConsentedAt = time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	if _, err := embedder.Select(settings, nil, nil, toolkitFactory); err != nil {
		t.Fatalf("consented: %v", err)
	}
	settings.Knowledge.Embedder.ConsentedAt = time.Time{}
	settings.Toolkit.Trusted = true
	if err := embedder.Check(settings); err != nil {
		t.Fatalf("trusted: %v", err)
	}
}

func settings(embedder ports.KnowledgeEmbedder, providers []ports.ProviderConfig) ports.Settings {
	return ports.Settings{Providers: providers, Knowledge: ports.KnowledgeSettings{Embedder: embedder}}
}

func choice(provider, model string, dimensions int) ports.KnowledgeEmbedder {
	return ports.KnowledgeEmbedder{CapabilityChoice: ports.CapabilityChoice{Provider: provider, Model: model}, Dimensions: dimensions}
}
