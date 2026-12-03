package yamlconfig_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

func TestContaminationDefaults(t *testing.T) {
	for name, document := range map[string]string{"no section": "version: 1\n", "empty section": "contamination: {}\n"} {
		settings, problems := yamlconfig.Parse([]byte(document))
		if len(problems) != 0 || !reflect.DeepEqual(settings.Contamination, ports.ContaminationSettings{}) {
			t.Errorf("%s: %v %+v", name, problems, settings.Contamination)
		}
	}
}

func TestContaminationRoundTrip(t *testing.T) {
	settings := yamlconfig.Defaults()
	data, err := yamlconfig.Marshal(settings)
	if err != nil || strings.Contains(string(data), "contamination") {
		t.Fatalf("defaults write no section: %v\n%s", err, data)
	}
	settings.Contamination = ports.ContaminationSettings{
		Ignored:       []ports.TaintSource{ports.SourceWebSearch, ports.SourceKnowledge},
		Exceptions:    []string{"notion.*"},
		StrictSession: true,
	}
	data, err = yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || !reflect.DeepEqual(got.Contamination, settings.Contamination) {
		t.Fatalf("%v %+v\n%s", problems, got.Contamination, data)
	}
}

func TestContaminationValidation(t *testing.T) {
	for name, document := range map[string]string{
		"unknown source":    "contamination:\n  ignored_sources: [rumours]\n",
		"artifact source":   "contamination:\n  ignored_sources: [artifact]\n",
		"invalid exception": "contamination:\n  exceptions: [\"Not A Pattern\"]\n",
		"unknown key":       "contamination:\n  strict: true\n",
		"not a boolean":     "contamination:\n  session_approval: maybe\n",
	} {
		if _, problems := yamlconfig.Parse([]byte(document)); len(problems) == 0 {
			t.Errorf("%s accepted", name)
		}
	}
}
