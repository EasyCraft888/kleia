package wails_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/sandbox"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// E20-4, backend side of the settings card and of the picker.
//
// Contract assumed (the symbols do not exist yet, so the tests reach them
// through small interfaces: a missing method is a test failure, not a build
// failure):
//   - (*SettingsService).SetSandboxCheck(func(ports.SandboxSpec) error): the
//     check Start makes, given by the composition root
//     (sandbox.Check with the protected zones);
//   - (*SettingsService).SaveSandboxedModel(id, executablePath, modelPath
//     string) error: enables the provider "id" (kind sandboxed, local, no
//     address, no key); refuses with the codes of Start;
//   - ProviderView.ExecutablePath / ModelPath, JSON "executablePath" /
//     "modelPath"; ModelEntry.Sandboxed, JSON "sandboxed".

type sandboxSaver interface {
	SetSandboxCheck(func(ports.SandboxSpec) error)
	SaveSandboxedModel(id, executablePath, modelPath string) error
}

func sandboxedFiles(t *testing.T) (program, model, protectedModel, zone string) {
	t.Helper()
	root := t.TempDir()
	write := func(p string, mode os.FileMode) string {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	zone = filepath.Join(root, "kleia-private")
	return write(filepath.Join(root, "bin", "llama-server"), 0o755),
		write(filepath.Join(root, "models", "qwen3.gguf"), 0o600),
		write(filepath.Join(zone, "secrets.gguf"), 0o600), zone
}

func saverOf(t *testing.T, svc *wails.SettingsService, zone string) sandboxSaver {
	t.Helper()
	var s any = svc
	saver, ok := s.(sandboxSaver)
	if !ok {
		t.Fatal("SettingsService has no SetSandboxCheck / SaveSandboxedModel")
	}
	saver.SetSandboxCheck(func(spec ports.SandboxSpec) error { return sandbox.Check(spec, []string{zone}) })
	return saver
}

func sandboxedProvider(s ports.Settings) (ports.ProviderConfig, bool) {
	for _, p := range s.Providers {
		if p.Kind == "sandboxed" {
			return p, true
		}
	}
	return ports.ProviderConfig{}, false
}

func TestSavingTheSandboxedModelKeepsBothPathsAndAppliesThem(t *testing.T) {
	svc, store, _, applied := newSettings(t)
	program, model, _, zone := sandboxedFiles(t)
	if err := saverOf(t, svc, zone).SaveSandboxedModel("sandboxed", program, model); err != nil {
		t.Fatal(err)
	}
	p, ok := sandboxedProvider(store.Current())
	if !ok || p.ID != "sandboxed" || p.ExecutablePath != program || p.ModelPath != model || p.BaseURL != "" || p.APIKey != "" {
		t.Fatalf("provider %+v", p)
	}
	if len(*applied) != 1 {
		t.Errorf("applied %d times, want 1", len(*applied))
	}
}

// The same codes as Start, from the same checks; a refused save changes and
// applies nothing.
func TestSavingARefusedPathReturnsTheCodeOfStartAndChangesNothing(t *testing.T) {
	program, model, protectedModel, zone := sandboxedFiles(t)
	missing := filepath.Join(filepath.Dir(model), "nowhere.gguf")
	cases := map[string]struct {
		program, model string
		want           errcode.Code
	}{
		"program missing": {filepath.Join(filepath.Dir(program), "nowhere"), model, errcode.SandboxExecutableMissing},
		"model missing":   {program, missing, errcode.SandboxModelMissing},
		"model protected": {program, protectedModel, errcode.SandboxModelProtected},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			svc, store, _, applied := newSettings(t)
			err := saverOf(t, svc, zone).SaveSandboxedModel("sandboxed", tc.program, tc.model)
			if got := code(err); got != tc.want {
				t.Fatalf("code %q (%v), want %q", got, err, tc.want)
			}
			if _, ok := sandboxedProvider(store.Current()); ok || len(*applied) != 0 {
				t.Errorf("kept %+v, applied %d", store.Current().Providers, len(*applied))
			}
		})
	}
}

// A path that stopped being valid (file moved, drive unplugged) does not make
// the settings file invalid: everything else loads, the card shows the paths
// and the picker simply does not offer the model.
func TestABadSavedPathDoesNotInvalidateTheSettingsFile(t *testing.T) {
	ctx := context.Background()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if err := os.WriteFile(store.Path(), []byte(`default_model: claude-sonnet-5-5
providers:
  - id: sandboxed
    kind: sandboxed
    model_path: /gone/qwen3.gguf
    executable_path: /gone/llama-server
`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(ctx); err != nil {
		t.Fatal(err)
	}
	// A file edited by hand waits for the user's approval; it is valid.
	loaded, err := store.Approve()
	if err != nil || loaded.DefaultModel != "claude-sonnet-5-5" {
		t.Fatalf("approve: %v, %+v", err, loaded)
	}
	svc := wails.NewSettingsService(store, memSecrets{}, nil, nil)
	raw, _ := json.Marshal(svc.Get(ctx).Providers)
	var providers []map[string]any
	if err := json.Unmarshal(raw, &providers); err != nil {
		t.Fatal(err)
	}
	for _, p := range providers {
		if p["id"] == "sandboxed" {
			if p["modelPath"] != "/gone/qwen3.gguf" || p["executablePath"] != "/gone/llama-server" {
				t.Errorf("the card does not show the saved paths: %v", p)
			}
			return
		}
	}
	t.Fatalf("no sandboxed card in %v", providers)
}

// The settings offer the sandboxed provider before it is configured, with
// no address and no key to ask for.
func TestTheSandboxedProviderIsOfferedBeforeItIsConfigured(t *testing.T) {
	svc, _, _, _ := newSettings(t)
	for _, p := range svc.Get(context.Background()).Providers {
		if p.Kind == "sandboxed" {
			if p.ID != "sandboxed" || p.Configured || !p.Local || p.KeyRequired || p.BaseURL != "" {
				t.Errorf("provider %+v", p)
			}
			return
		}
	}
	t.Fatal("no sandboxed provider offered")
}

type sandboxedModels struct{ staticModels }

func (sandboxedModels) Available() []session.ModelInfo {
	return []session.ModelInfo{
		{Model: session.Model{Provider: "sandboxed", Model: "qwen3.gguf"}, Local: true},
		{Model: session.Model{Provider: "lmstudio", Model: "qwen3-32b"}, Local: true},
		{Model: session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
	}
}

// The interface marks the sandboxed model apart from the other local ones.
func TestTheModelListMarksOnlyTheSandboxedModel(t *testing.T) {
	settings := func() ports.Settings {
		return ports.Settings{Providers: []ports.ProviderConfig{
			{ID: "sandboxed", Kind: "sandboxed", Local: true},
			{ID: "lmstudio", Kind: "openai", Local: true},
			{ID: "anthropic", Kind: "anthropic"},
		}}
	}
	svc := wails.NewModelService(nil, sandboxedModels{}, nil, settings)
	raw, _ := json.Marshal(svc.List(context.Background()))
	var entries []map[string]any
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"sandboxed": true, "lmstudio": false, "anthropic": false}
	for _, e := range entries {
		provider, _ := e["provider"].(string)
		if got, _ := e["sandboxed"].(bool); got != want[provider] {
			t.Errorf("%s: sandboxed %v, want %v", provider, got, want[provider])
		}
	}
}
