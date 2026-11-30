package yamlconfig

import (
	"maps"
	"slices"

	"github.com/easycraft/kleia/internal/domain/agentprofile"
	"github.com/easycraft/kleia/internal/ports"
)

// subAgentsFile is the Sub-agents section (E37-3): how many sub-agents work
// at once in a conversation, and the user's switches of the agents of the
// catalog (E39-2).
type subAgentsFile struct {
	MaxParallel *int                       `yaml:"max_parallel,omitempty"`
	Agents      map[string]agentSwitchFile `yaml:"agents,omitempty"`
}

// agentSwitchFile is the switch of an agent: subagents.agents.<name>.
type agentSwitchFile struct {
	Enabled *bool `yaml:"enabled"`
}

// settings validates the section: a number out of 1 to
// ports.MaxSubAgentsParallel, an agent name that is not a valid agent name
// or a switch without its value is a problem, never silently replaced. A
// valid name outside the catalog is kept as it is. add records a problem.
func (subAgents *subAgentsFile) settings(add func(format string, arguments ...any)) ports.SubAgentSettings {
	out := ports.SubAgentSettings{MaxParallel: ports.DefaultSubAgentsParallel}
	if subAgents == nil {
		return out
	}
	out.Agents = agentSwitches(subAgents.Agents, add)
	if subAgents.MaxParallel == nil {
		return out
	}
	if parallel := *subAgents.MaxParallel; parallel < 1 || parallel > ports.MaxSubAgentsParallel {
		add("subagents.max_parallel: %d is out of range (1 to %d; absent: %d)",
			parallel, ports.MaxSubAgentsParallel, ports.DefaultSubAgentsParallel)
		return out
	}
	out.MaxParallel = *subAgents.MaxParallel
	return out
}

// agentSwitches are the valid switches of the file, in name order for the
// problems to come out the same each time; nil without one.
func agentSwitches(agents map[string]agentSwitchFile, add func(format string, arguments ...any)) map[string]bool {
	var out map[string]bool
	for _, name := range slices.Sorted(maps.Keys(agents)) {
		switch agent := agents[name]; {
		case !agentprofile.ValidName(name):
			add("subagents.agents: %q is not a valid agent name (lowercase letters, digits and dashes, at most 32 characters)", name)
		case agent.Enabled == nil:
			add("subagents.agents.%s: enabled is missing (true or false)", name)
		default:
			if out == nil {
				out = map[string]bool{}
			}
			out[name] = *agent.Enabled
		}
	}
	return out
}

// subAgentsToFile omits the section at its defaults; the switches are
// written as the settings hold them.
func subAgentsToFile(settings ports.SubAgentSettings) *subAgentsFile {
	var subAgents subAgentsFile
	if settings.MaxParallel != 0 && settings.MaxParallel != ports.DefaultSubAgentsParallel {
		parallel := settings.MaxParallel
		subAgents.MaxParallel = &parallel
	}
	for name, enabled := range settings.Agents {
		if subAgents.Agents == nil {
			subAgents.Agents = map[string]agentSwitchFile{}
		}
		subAgents.Agents[name] = agentSwitchFile{Enabled: &enabled}
	}
	if subAgents.MaxParallel == nil && subAgents.Agents == nil {
		return nil
	}
	return &subAgents
}
