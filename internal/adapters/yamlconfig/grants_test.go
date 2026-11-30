package yamlconfig_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

func TestContaminatedGrantsRoundTrip(t *testing.T) {
	settings := yamlconfig.Defaults()
	data, err := yamlconfig.Marshal(settings)
	if err != nil || strings.Contains(string(data), "contaminated_grants") {
		t.Fatalf("defaults write no section: %v\n%s", err, data)
	}
	settings.ContaminatedGrants = []ports.Grant{
		{Tool: "email.send", Constraints: &ports.Constraints{Recipients: []string{"@work.test"}}},
		{Tool: "files.write"},
	}
	data, err = yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || !reflect.DeepEqual(got.ContaminatedGrants, settings.ContaminatedGrants) {
		t.Fatalf("%v %+v\n%s", problems, got.ContaminatedGrants, data)
	}
}

func TestContaminatedGrantsValidation(t *testing.T) {
	for name, document := range map[string]string{
		"a pattern":      "contaminated_grants:\n  - tool: \"files.*\"\n",
		"twice":          "contaminated_grants:\n  - tool: files.write\n  - tool: files.write\n",
		"empty bounds":   "contaminated_grants:\n  - tool: files.write\n    constraints: {}\n",
		"relative":       "contaminated_grants:\n  - tool: files.write\n    constraints:\n      folders: [docs]\n",
		"an outside":     "contaminated_grants:\n  - tool: files.write\n    constraints:\n      folders: [/x]\n      outside: forbidden\n",
		"an unknown key": "contaminated_grants:\n  - tool: files.write\n    level: auto\n",
	} {
		if _, problems := yamlconfig.Parse([]byte(document)); len(problems) == 0 {
			t.Errorf("%s accepted", name)
		} else if name == "twice" && !strings.Contains(problems[0], "twice") {
			t.Errorf("twice: %v", problems)
		}
	}
}
