package wails_test

import (
	"context"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

type fakeLister struct {
	asked  []ports.ProviderConfig
	models []string
	err    error
}

func (f *fakeLister) ListModels(_ context.Context, p ports.ProviderConfig) ([]string, error) {
	f.asked = append(f.asked, p)
	return f.models, f.err
}

func TestProviderModels(t *testing.T) {
	svc, _, _, _ := newSettings(t)
	ctx := context.Background()
	if _, err := svc.ProviderModels(ctx, "ollama"); code(err) != errcode.SettingsProviderUnreachable {
		t.Errorf("without a lister: %v", err)
	}
	lister := &fakeLister{models: []string{"qwen2.5:7b"}}
	wails.WithModelLister(svc, lister)
	// A provider not enabled yet is asked at its known address.
	got, err := svc.ProviderModels(ctx, "ollama")
	if err != nil || !slices.Equal(got, []string{"qwen2.5:7b"}) || lister.asked[0].BaseURL != "http://localhost:11434/v1" {
		t.Errorf("ollama: %v, %v, %+v", got, err, lister.asked)
	}
	if _, err := svc.ProviderModels(ctx, "mystery"); code(err) != errcode.SettingsUnknownProvider {
		t.Errorf("unknown provider: %v", err)
	}
	lister.err = errcode.New(errcode.SettingsProviderUnauthorized, "id", "openrouter")
	if _, err := svc.ProviderModels(ctx, "openrouter"); code(err) != errcode.SettingsProviderUnauthorized {
		t.Errorf("refused: %v", err)
	}
}

// The first models picked become the default; a default that still
// resolves is kept.
func TestPickedModelsBecomeTheDefault(t *testing.T) {
	svc, store, _, _ := newSettings(t)
	ctx := context.Background()
	if err := svc.SaveProviderKey(ctx, "anthropic", "sk-ant-api03-abcdefgh7f3a"); err != nil {
		t.Fatal(err)
	}
	if got := noErr(svc.Get(ctx)).DefaultModel; got != "anthropic/claude-opus-5-5" {
		t.Errorf("effective default with a key only: %q", got)
	}
	if err := svc.SaveProviderModels("ollama", []string{"qwen2.5:7b"}); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().DefaultModel; got != "ollama/qwen2.5:7b" {
		t.Errorf("default after picking = %q", got)
	}
	if err := svc.SaveProviderModels("lmstudio", []string{"qwen3-32b"}); err != nil {
		t.Fatal(err)
	}
	if got := noErr(svc.Get(ctx)).DefaultModel; got != "ollama/qwen2.5:7b" {
		t.Errorf("default changed by another provider: %q", got)
	}
	if err := svc.SaveProviderModels("ollama", nil); err != nil {
		t.Fatal(err)
	}
	if got := noErr(svc.Get(ctx)).DefaultModel; got != "lmstudio/qwen3-32b" {
		t.Errorf("default after unticking = %q", got)
	}
}
