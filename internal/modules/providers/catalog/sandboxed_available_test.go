package catalog_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/sandboxtest"
)

// E20-4: the picker offers the sandboxed model only when both paths are set
// and pass the checks Start makes (the program is a file, the model is a
// file outside the protected zones). The model is named after its file.

func writeFile(t *testing.T, path string, mode os.FileMode) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func offered(c *catalog.Catalog, provider string) []string {
	var out []string
	for _, m := range c.Available() {
		if m.Provider == provider {
			out = append(out, m.Model.Model)
		}
	}
	return out
}

func TestThePickerOffersTheSandboxedModelOnlyWhenBothPathsPassTheChecks(t *testing.T) {
	root := t.TempDir()
	program := writeFile(t, filepath.Join(root, "bin", "llama-server"), 0o755)
	model := writeFile(t, filepath.Join(root, "models", "qwen3.gguf"), 0o600)
	zone := filepath.Join(root, "kleia-private")
	protectedModel := writeFile(t, filepath.Join(zone, "secrets.gguf"), 0o600)
	missing := filepath.Join(root, "nowhere")

	cases := map[string]struct {
		program, model string
		want           []string
	}{
		"both set and valid":        {program, model, []string{"qwen3.gguf"}},
		"no program":                {"", model, nil},
		"no model file":             {program, "", nil},
		"program does not exist":    {missing, model, nil},
		"model does not exist":      {program, missing, nil},
		"program is a folder":       {root, model, nil},
		"model in a protected zone": {program, protectedModel, nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			settings := func() ports.Settings {
				return ports.Settings{Providers: []ports.ProviderConfig{
					{ID: "sandboxed", Kind: "sandboxed", Local: true, ExecutablePath: tc.program, ModelPath: tc.model},
				}}
			}
			c := catalog.New(settings, noSecrets{}, catalog.WithSandbox(sandboxtest.New(), filepath.Join(root, "scratch"), []string{zone}))
			got := offered(c, "sandboxed")
			if len(got) != len(tc.want) || (len(got) == 1 && got[0] != tc.want[0]) {
				t.Errorf("offered %v, want %v", got, tc.want)
			}
		})
	}
}

// Another provider's models are not touched by the rule.
func TestTheRuleOnlyConcernsTheSandboxedProvider(t *testing.T) {
	settings := func() ports.Settings {
		return ports.Settings{Providers: []ports.ProviderConfig{
			{ID: "sandboxed", Kind: "sandboxed", Local: true},
			{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1", Local: true, Models: []string{"qwen3-32b"}},
		}}
	}
	c := catalog.New(settings, noSecrets{}, catalog.WithSandbox(sandboxtest.New(), t.TempDir(), nil))
	if got := offered(c, "lmstudio"); len(got) != 1 || got[0] != "qwen3-32b" {
		t.Errorf("lmstudio offers %v", got)
	}
	if got := offered(c, "sandboxed"); len(got) != 0 {
		t.Errorf("sandboxed offers %v with no path set", got)
	}
}
