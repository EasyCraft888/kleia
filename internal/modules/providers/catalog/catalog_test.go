package catalog_test

import (
	"context"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/ports"
)

type noSecrets struct{}

func (noSecrets) Get(context.Context, ports.SecretRef) (string, error) { return "", errors.New("none") }

var settings = ports.Settings{
	DefaultModel: "openrouter/openai/gpt-5-mini",
	Providers: []ports.ProviderConfig{
		{ID: "anthropic", Kind: "anthropic", APIKey: "provider/anthropic"},
		{ID: "openrouter", Kind: "openai", BaseURL: "https://openrouter.ai/api/v1", APIKey: "provider/openrouter", Models: []string{"openai/gpt-5-mini"}},
		{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1", Models: []string{"qwen3-32b"}},
	},
}

func TestResolve(t *testing.T) {
	cases := map[string]session.Model{
		"openrouter/openai/gpt-5-mini": {Provider: "openrouter", Model: "openai/gpt-5-mini"},
		"qwen3-32b":                    {Provider: "lmstudio", Model: "qwen3-32b"},
		"claude-sonnet-5-5":            {Provider: "anthropic", Model: "claude-sonnet-5-5"},
	}
	for name, want := range cases {
		if got, ok := catalog.Resolve(settings, name); !ok || got != want {
			t.Errorf("%s: %+v %v", name, got, ok)
		}
	}
	if _, ok := catalog.Resolve(settings, "mystery"); ok {
		t.Error("unknown model resolved")
	}
}

func TestDefaultAndLLM(t *testing.T) {
	c := catalog.New(func() ports.Settings { return settings }, noSecrets{})
	def, ok := c.Default()
	if !ok || def.Provider != "openrouter" {
		t.Fatalf("default %+v", def)
	}
	a, err := c.LLM("lmstudio", "qwen3-32b")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := c.LLM("lmstudio", "qwen3-32b")
	if a != b {
		t.Error("adapter not cached")
	}
	if _, err := c.LLM("nope", "x"); !errors.Is(err, catalog.ErrUnknownProvider) {
		t.Errorf("%v", err)
	}
	models := c.Available()
	if len(models) != 3 || !models[2].Local || models[0].Local {
		t.Errorf("%+v", models)
	}
	empty := catalog.New(func() ports.Settings { return ports.Settings{} }, noSecrets{})
	if _, ok := empty.Default(); ok {
		t.Error("default without provider")
	}
}
