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
func (f *subAgentsFile) settings(add func(format string, args ...any)) ports.SubAgentSettings {
	out := ports.SubAgentSettings{MaxParallel: ports.DefaultSubAgentsParallel}
	if f == nil {
		return out
	}
	out.Agents = agentSwitches(f.Agents, add)
	if f.MaxParallel == nil {
		return out
	}
	if n := *f.MaxParallel; n < 1 || n > ports.MaxSubAgentsParallel {
		add("subagents.max_parallel: %d is out of range (1 to %d; absent: %d)",
			n, ports.MaxSubAgentsParallel, ports.DefaultSubAgentsParallel)
		return out
	}
	out.MaxParallel = *f.MaxParallel
	return out
}

// agentSwitches are the valid switches of the file, in name order for the
// problems to come out the same each time; nil without one.
func agentSwitches(agents map[string]agentSwitchFile, add func(format string, args ...any)) map[string]bool {
	var out map[string]bool
	for _, name := range slices.Sorted(maps.Keys(agents)) {
		switch a := agents[name]; {
		case !agentprofile.ValidName(name):
			add("subagents.agents: %q is not a valid agent name (lowercase letters, digits and dashes, at most 32 characters)", name)
		case a.Enabled == nil:
			add("subagents.agents.%s: enabled is missing (true or false)", name)
		default:
			if out == nil {
				out = map[string]bool{}
			}
			out[name] = *a.Enabled
		}
	}
	return out
}

// subAgentsToFile omits the section at its defaults; the switches are
// written as the settings hold them.
func subAgentsToFile(s ports.SubAgentSettings) *subAgentsFile {
	var f subAgentsFile
	if s.MaxParallel != 0 && s.MaxParallel != ports.DefaultSubAgentsParallel {
		n := s.MaxParallel
		f.MaxParallel = &n
	}
	for name, on := range s.Agents {
		if f.Agents == nil {
			f.Agents = map[string]agentSwitchFile{}
		}
		f.Agents[name] = agentSwitchFile{Enabled: &on}
	}
	if f.MaxParallel == nil && f.Agents == nil {
		return nil
	}
	return &f
}
