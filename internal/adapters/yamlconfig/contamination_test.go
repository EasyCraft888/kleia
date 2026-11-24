package yamlconfig_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

func TestContaminationDefaults(t *testing.T) {
	for name, doc := range map[string]string{"no section": "version: 1\n", "empty section": "contamination: {}\n"} {
		s, problems := yamlconfig.Parse([]byte(doc))
		if len(problems) != 0 || !reflect.DeepEqual(s.Contamination, ports.ContaminationSettings{}) {
			t.Errorf("%s: %v %+v", name, problems, s.Contamination)
		}
	}
}

func TestContaminationRoundTrip(t *testing.T) {
	s := yamlconfig.Defaults()
	data, err := yamlconfig.Marshal(s)
	if err != nil || strings.Contains(string(data), "contamination") {
		t.Fatalf("defaults write no section: %v\n%s", err, data)
	}
	s.Contamination = ports.ContaminationSettings{
		Ignored:       []ports.TaintSource{ports.SourceWebSearch, ports.SourceKnowledge},
		Exceptions:    []string{"notion.*"},
		StrictSession: true,
	}
	data, err = yamlconfig.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || !reflect.DeepEqual(got.Contamination, s.Contamination) {
		t.Fatalf("%v %+v\n%s", problems, got.Contamination, data)
	}
}

func TestContaminationValidation(t *testing.T) {
	for name, doc := range map[string]string{
		"unknown source":    "contamination:\n  ignored_sources: [rumours]\n",
		"invalid exception": "contamination:\n  exceptions: [\"Not A Pattern\"]\n",
		"unknown key":       "contamination:\n  strict: true\n",
		"not a boolean":     "contamination:\n  session_approval: maybe\n",
	} {
		if _, problems := yamlconfig.Parse([]byte(doc)); len(problems) == 0 {
			t.Errorf("%s accepted", name)
		}
	}
}
