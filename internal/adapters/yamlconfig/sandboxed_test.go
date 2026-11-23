package yamlconfig_test

import (
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
)

// The sandboxed provider in the settings file (E20-3): kind sandboxed, the
// program and the model the user saved (model_path, executable_path). It is
// local by nature, and holds neither an address nor a key.

const sandboxedFile = `providers:
  - id: local
    kind: sandboxed
    model_path: /models/qwen3.gguf
    executable_path: /opt/llama/llama-server
`

func TestSandboxedProviderLoadsItsPathsAndIsLocal(t *testing.T) {
	s, problems := yamlconfig.Parse([]byte(sandboxedFile))
	if len(problems) != 0 {
		t.Fatalf("problems %v", problems)
	}
	if len(s.Providers) != 1 {
		t.Fatalf("providers %+v", s.Providers)
	}
	p := s.Providers[0]
	if p.ID != "local" || p.Kind != "sandboxed" || p.ModelPath != "/models/qwen3.gguf" || p.ExecutablePath != "/opt/llama/llama-server" {
		t.Errorf("provider %+v", p)
	}
	if !p.Local || p.BaseURL != "" || p.APIKey != "" {
		t.Errorf("identity: local %v, base_url %q, api_key %q", p.Local, p.BaseURL, p.APIKey)
	}
}

func TestSandboxedProviderIsLocalWhateverTheFileSays(t *testing.T) {
	s, problems := yamlconfig.Parse([]byte(sandboxedFile + "    local: false\n"))
	if len(problems) != 0 || len(s.Providers) != 1 || !s.Providers[0].Local {
		t.Errorf("problems %v, providers %+v", problems, s.Providers)
	}
}

// An address or a key would give the provider a way out: the file is refused.
func TestSandboxedProviderRefusesABaseURLOrAKey(t *testing.T) {
	cases := map[string]struct{ extra, want string }{
		"base_url": {"    base_url: http://localhost:8080/v1\n", "base_url"},
		"api_key":  {"    api_key: provider/local\n", "api_key"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, problems := yamlconfig.Parse([]byte(sandboxedFile + c.extra))
			if len(problems) == 0 || !strings.Contains(strings.Join(problems, "\n"), c.want) {
				t.Errorf("problems %v, want one naming %s", problems, c.want)
			}
		})
	}
}

// A path that points at nothing does not invalidate the file (the other
// providers keep working): the start reports sandbox.executable_missing or
// sandbox.model_missing.
func TestSandboxedProviderWithPathsThatPointAtNothingIsStillValid(t *testing.T) {
	file := `providers:
  - id: local
    kind: sandboxed
    model_path: /nonexistent/model.gguf
    executable_path: /nonexistent/llama-server
  - id: lmstudio
    kind: openai
    base_url: http://localhost:1234/v1
`
	s, problems := yamlconfig.Parse([]byte(file))
	if len(problems) != 0 || len(s.Providers) != 2 {
		t.Errorf("problems %v, providers %+v", problems, s.Providers)
	}
}

// The path fields mean something for the sandboxed kind only: on another kind
// they are read and ignored.
func TestPathsOnAnotherKindAreTolerated(t *testing.T) {
	file := `providers:
  - id: lmstudio
    kind: openai
    base_url: http://localhost:1234/v1
    model_path: /models/qwen3.gguf
    executable_path: /opt/llama/llama-server
`
	s, problems := yamlconfig.Parse([]byte(file))
	if len(problems) != 0 || len(s.Providers) != 1 || s.Providers[0].Local {
		t.Errorf("problems %v, providers %+v", problems, s.Providers)
	}
	var _ = s.Providers[0]
}
