package yamlconfig_test

import (
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

// Absent, the section is the default, and the default is not written.
func TestSubAgentsDefault(t *testing.T) {
	s, problems := yamlconfig.Parse([]byte("version: 1\n"))
	if len(problems) != 0 || s.SubAgents.MaxParallel != ports.DefaultSubAgentsParallel {
		t.Fatalf("%v %+v", problems, s.SubAgents)
	}
	if yamlconfig.Defaults().SubAgents.MaxParallel != ports.DefaultSubAgentsParallel {
		t.Fatal("the defaults have no number of sub-agents at once")
	}
	data, _ := yamlconfig.Marshal(yamlconfig.Defaults())
	if strings.Contains(string(data), "subagents") {
		t.Errorf("default settings:\n%s", data)
	}
}

func TestSubAgentsRoundTrip(t *testing.T) {
	s := yamlconfig.Defaults()
	s.SubAgents.MaxParallel = 8
	data, err := yamlconfig.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "subagents:\n    max_parallel: 8") {
		t.Fatalf("written:\n%s", data)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || got.SubAgents.MaxParallel != 8 {
		t.Fatalf("%v %+v", problems, got.SubAgents)
	}
}

// Out of range is a problem, never silently replaced.
func TestSubAgentsOutOfRange(t *testing.T) {
	for _, n := range []string{"0", "9", "-2"} {
		_, problems := yamlconfig.Parse([]byte("version: 1\nsubagents:\n  max_parallel: " + n + "\n"))
		if len(problems) != 1 || !strings.Contains(problems[0], "subagents.max_parallel") {
			t.Errorf("%s: %v", n, problems)
		}
	}
}
