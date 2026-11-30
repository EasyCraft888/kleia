package yamlconfig_test

import (
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

// Absent, the section is the default, and the default is not written.
func TestSubAgentsDefault(t *testing.T) {
	settings, problems := yamlconfig.Parse([]byte("version: 1\n"))
	if len(problems) != 0 || settings.SubAgents.MaxParallel != ports.DefaultSubAgentsParallel {
		t.Fatalf("%v %+v", problems, settings.SubAgents)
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
	settings := yamlconfig.Defaults()
	settings.SubAgents.MaxParallel = 8
	data, err := yamlconfig.Marshal(settings)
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
	for _, value := range []string{"0", "9", "-2"} {
		_, problems := yamlconfig.Parse([]byte("version: 1\nsubagents:\n  max_parallel: " + value + "\n"))
		if len(problems) != 1 || !strings.Contains(problems[0], "subagents.max_parallel") {
			t.Errorf("%s: %v", value, problems)
		}
	}
}

// The switches of the agents (E39-2) are written as the settings hold them,
// alone without max_parallel, and read back; a valid name outside the
// catalog is kept.
func TestAgentSwitchesRoundTrip(t *testing.T) {
	settings := yamlconfig.Defaults()
	settings.SubAgents.Agents = map[string]bool{"review": false, "translator": true}
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "max_parallel") || !strings.Contains(string(data), "review:\n            enabled: false") {
		t.Fatalf("written:\n%s", data)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || len(got.SubAgents.Agents) != 2 || got.SubAgents.Agents["review"] || !got.SubAgents.Agents["translator"] {
		t.Fatalf("%v %+v", problems, got.SubAgents)
	}
	if got.SubAgents.MaxParallel != ports.DefaultSubAgentsParallel {
		t.Errorf("max parallel %d", got.SubAgents.MaxParallel)
	}
}

// A switch under a name that is not a valid agent name, or without its
// value, is a problem.
func TestAgentSwitchProblems(t *testing.T) {
	for document, want := range map[string]string{
		`"Review": {enabled: false}`:  `subagents.agents: "Review"`,
		`"my agent": {enabled: true}`: `subagents.agents: "my agent"`,
		`review: {}`:                  "subagents.agents.review: enabled is missing",
	} {
		_, problems := yamlconfig.Parse([]byte("version: 1\nsubagents:\n  agents:\n    " + document + "\n"))
		if len(problems) != 1 || !strings.Contains(problems[0], want) {
			t.Errorf("%s: %v", document, problems)
		}
	}
}
