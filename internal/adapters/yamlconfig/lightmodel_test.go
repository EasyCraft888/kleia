package yamlconfig_test

import (
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

const lightModelProviders = "version: 1\nproviders:\n  - id: lmstudio\n    kind: openai\n    base_url: http://localhost:1234/v1\n"

// Absent, the section is no choice and no switch, and is not written.
func TestLightModelAbsent(t *testing.T) {
	settings, problems := yamlconfig.Parse([]byte("version: 1\n"))
	if len(problems) != 0 || settings.LightModel.Chosen() || settings.LightModel.Suggestions != nil {
		t.Fatalf("%v %+v", problems, settings.LightModel)
	}
	data, _ := yamlconfig.Marshal(yamlconfig.Defaults())
	if strings.Contains(string(data), "light_model") {
		t.Errorf("default settings:\n%s", data)
	}
}

// Only what is set is written, and read back the same.
func TestLightModelRoundTrip(t *testing.T) {
	settings, problems := yamlconfig.Parse([]byte(lightModelProviders))
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	off := false
	settings.LightModel = ports.LightModelSettings{CapabilityChoice: ports.CapabilityChoice{Provider: "lmstudio", Model: "qwen3-4b"}, Titles: &off}
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "light_model:\n    provider: lmstudio\n    model: qwen3-4b\n    titles: false\n") {
		t.Fatalf("written:\n%s", data)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || got.LightModel.Provider != "lmstudio" || got.LightModel.Titles == nil || *got.LightModel.Titles ||
		got.LightModel.Suggestions != nil || got.LightModel.CommandSummaries != nil {
		t.Fatalf("%v %+v", problems, got.LightModel)
	}
	clone := got.Clone()
	*clone.LightModel.Titles = true
	if *got.LightModel.Titles {
		t.Fatal("a clone shares its switches")
	}
}

// The toolkit needs no provider entry; switches alone are kept.
func TestLightModelToolkitAndSwitches(t *testing.T) {
	settings, problems := yamlconfig.Parse([]byte("version: 1\nlight_model:\n  provider: kleia_toolkit\n  suggestions: true\n  command_summaries: false\n"))
	if len(problems) != 0 || settings.LightModel.Provider != ports.KleiaToolkit ||
		settings.LightModel.Suggestions == nil || !*settings.LightModel.Suggestions ||
		settings.LightModel.CommandSummaries == nil || *settings.LightModel.CommandSummaries {
		t.Fatalf("%v %+v", problems, settings.LightModel)
	}
}

// An unknown provider, or a model with no provider, is a problem; the
// choice is dropped.
func TestLightModelUnknownProvider(t *testing.T) {
	for section, want := range map[string]string{
		"light_model:\n  provider: ghost\n  model: tiny\n": "light_model.provider",
		"light_model:\n  model: tiny\n":                    "light_model.model",
	} {
		settings, problems := yamlconfig.Parse([]byte(lightModelProviders + section))
		if len(problems) != 1 || !strings.Contains(problems[0], want) {
			t.Errorf("%s: %v", section, problems)
		}
		if settings.LightModel.Chosen() {
			t.Errorf("%s: the choice must be dropped: %+v", section, settings.LightModel)
		}
	}
}
