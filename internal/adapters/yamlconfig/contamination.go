package yamlconfig

import (
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

// contaminationFile says what contaminates a conversation (ADR 0048). A
// missing section is the default: every source contaminates, no exception,
// session approvals offered in a contaminated conversation.
type contaminationFile struct {
	// IgnoredSources no longer contaminate (web_search, mcp...).
	IgnoredSources []string `yaml:"ignored_sources,omitempty"`
	// Exceptions are tool patterns whose results never contaminate.
	Exceptions []string `yaml:"exceptions,omitempty"`
	// SessionApproval: false restores the strict rule, "once" only in a
	// contaminated conversation. Missing means true.
	SessionApproval *bool `yaml:"session_approval,omitempty"`
}

// settings reads the section and reports its problems.
func (contamination *contaminationFile) settings(add func(string, ...any)) ports.ContaminationSettings {
	var out ports.ContaminationSettings
	if contamination == nil {
		return out
	}
	known := ports.TaintSources()
	for i, name := range contamination.IgnoredSources {
		source := ports.TaintSource(name)
		if !slices.Contains(known, source) {
			add("contamination.ignored_sources[%d]: unknown source %q", i, name)
			continue
		}
		out.Ignored = append(out.Ignored, source)
	}
	for i, pattern := range contamination.Exceptions {
		if _, err := policy.New([]ports.PermissionRule{{Pattern: pattern, Level: ports.LevelAuto}}); err != nil {
			add("contamination.exceptions[%d]: %s", i, strings.TrimPrefix(err.Error(), "policy: "))
			continue
		}
		out.Exceptions = append(out.Exceptions, pattern)
	}
	out.StrictSession = contamination.SessionApproval != nil && !*contamination.SessionApproval
	return out
}

// contaminationToFile writes only what differs from the default.
func contaminationToFile(settings ports.ContaminationSettings) *contaminationFile {
	if len(settings.Ignored) == 0 && len(settings.Exceptions) == 0 && !settings.StrictSession {
		return nil
	}
	contamination := &contaminationFile{Exceptions: append([]string(nil), settings.Exceptions...)}
	for _, source := range settings.Ignored {
		contamination.IgnoredSources = append(contamination.IgnoredSources, string(source))
	}
	if settings.StrictSession {
		offset := false
		contamination.SessionApproval = &offset
	}
	return contamination
}
