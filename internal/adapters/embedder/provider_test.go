package embedder_test

import (
	"context"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/ports"
)

type secrets map[ports.SecretRef]string

func (secrets secrets) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if value, ok := secrets[ref]; ok {
		return value, nil
	}
	return "", ports.ErrSecretNotFound
}

func TestProviderSendsTheKeyOfTheKeychain(t *testing.T) {
	server := newOpenAI()
	defer server.Close()
	provider, err := embedder.NewProvider(embedder.ProviderOptions{
		Provider: ports.ProviderConfig{ID: "openai", Kind: "openai", BaseURL: server.URL + "/v1", APIKey: "provider/openai"},
		Model:    "text-embedding-3-small", Dimensions: 4, QueryPrefix: "q: ",
		Secrets: secrets{"provider/openai": "sk-test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if provider.Model() != (ports.EmbeddingModel{ID: "openai/text-embedding-3-small", Dimensions: 4}) {
		t.Fatalf("model %+v", provider.Model())
	}
	if _, err := provider.Embed(context.Background(), ports.EmbedQuery, []string{"budget"}); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Embed(context.Background(), ports.EmbedDocument, []string{"doc"}); err != nil {
		t.Fatal(err)
	}
	if server.auth[0] != "Bearer sk-test" || server.batches[0][0] != "q: budget" || server.batches[1][0] != "doc" {
		t.Errorf("auth %v, batches %v", server.auth, server.batches)
	}
	if vectors, err := provider.Embed(context.Background(), ports.EmbedQuery, nil); err != nil || vectors != nil {
		t.Error("an empty batch was sent")
	}
}

func TestProviderWithoutKey(t *testing.T) {
	server := newOpenAI()
	defer server.Close()
	provider, err := embedder.NewProvider(embedder.ProviderOptions{
		Provider: ports.ProviderConfig{ID: "lmstudio", Kind: "openai", BaseURL: server.URL + "/v1", Local: true},
		Model:    "nomic-embed", Dimensions: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Embed(context.Background(), ports.EmbedDocument, []string{"x"}); err != nil || server.auth[0] != "" {
		t.Fatalf("%v, auth %q", err, server.auth[0])
	}
}

func TestProviderOptionsAreChecked(t *testing.T) {
	ok := ports.ProviderConfig{ID: "openai", Kind: "openai", BaseURL: "http://x/v1", APIKey: "provider/openai"}
	for name, options := range map[string]embedder.ProviderOptions{
		"anthropic":     {Provider: ports.ProviderConfig{ID: "a", Kind: "anthropic", BaseURL: "http://x"}, Model: "m", Dimensions: 4},
		"no address":    {Provider: ports.ProviderConfig{ID: "o", Kind: "openai"}, Model: "m", Dimensions: 4},
		"no model":      {Provider: ok, Dimensions: 4, Secrets: secrets{}},
		"no dimensions": {Provider: ok, Model: "m", Secrets: secrets{}},
		"no keychain":   {Provider: ok, Model: "m", Dimensions: 4},
	} {
		if _, err := embedder.NewProvider(options); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := embedder.NewProvider(embedder.ProviderOptions{Provider: ports.ProviderConfig{Kind: "anthropic", BaseURL: "x"}, Model: "m", Dimensions: 1}); !errors.Is(err, embedder.ErrUnsupportedProvider) {
		t.Errorf("anthropic: %v", err)
	}
	if _, err := embedder.NewProvider(embedder.ProviderOptions{Provider: ok, Model: "m", Unsized: true, Secrets: secrets{}}); err != nil {
		t.Errorf("unsized: %v", err)
	}
	if _, err := embedder.NewProvider(embedder.ProviderOptions{Provider: ok, Model: "m", Dimensions: -1, Unsized: true, Secrets: secrets{}}); err == nil {
		t.Error("negative dimensions: accepted")
	}
	provider, _ := embedder.NewProvider(embedder.ProviderOptions{Provider: ok, Model: "m", Dimensions: 4, Secrets: secrets{}})
	if _, err := provider.Embed(context.Background(), ports.EmbedQuery, []string{"x"}); !errors.Is(err, ports.ErrEmbeddingUnauthorized) {
		t.Errorf("missing key: %v", err)
	}
}
