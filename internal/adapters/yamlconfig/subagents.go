package yamlconfig

import "github.com/easycraft/kleia/internal/ports"

// subAgentsFile is the Sub-agents section (E37-3): how many sub-agents work
// at once in a conversation.
type subAgentsFile struct {
	MaxParallel *int `yaml:"max_parallel,omitempty"`
}

// settings validates the section: a number out of 1 to
// ports.MaxSubAgentsParallel is a problem, never silently replaced. add
// records a problem.
func (f *subAgentsFile) settings(add func(format string, args ...any)) ports.SubAgentSettings {
	out := ports.SubAgentSettings{MaxParallel: ports.DefaultSubAgentsParallel}
	if f == nil || f.MaxParallel == nil {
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

// subAgentsToFile omits the section at its default.
func subAgentsToFile(s ports.SubAgentSettings) *subAgentsFile {
	if s.MaxParallel == 0 || s.MaxParallel == ports.DefaultSubAgentsParallel {
		return nil
	}
	n := s.MaxParallel
	return &subAgentsFile{MaxParallel: &n}
}
