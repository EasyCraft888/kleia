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
func (f *contaminationFile) settings(add func(string, ...any)) ports.ContaminationSettings {
	var out ports.ContaminationSettings
	if f == nil {
		return out
	}
	known := ports.TaintSources()
	for i, s := range f.IgnoredSources {
		src := ports.TaintSource(s)
		if !slices.Contains(known, src) {
			add("contamination.ignored_sources[%d]: unknown source %q", i, s)
			continue
		}
		out.Ignored = append(out.Ignored, src)
	}
	for i, e := range f.Exceptions {
		if _, err := policy.New([]ports.PermissionRule{{Pattern: e, Level: ports.LevelAuto}}); err != nil {
			add("contamination.exceptions[%d]: %s", i, strings.TrimPrefix(err.Error(), "policy: "))
			continue
		}
		out.Exceptions = append(out.Exceptions, e)
	}
	out.StrictSession = f.SessionApproval != nil && !*f.SessionApproval
	return out
}

// contaminationToFile writes only what differs from the default.
func contaminationToFile(s ports.ContaminationSettings) *contaminationFile {
	if len(s.Ignored) == 0 && len(s.Exceptions) == 0 && !s.StrictSession {
		return nil
	}
	f := &contaminationFile{Exceptions: append([]string(nil), s.Exceptions...)}
	for _, src := range s.Ignored {
		f.IgnoredSources = append(f.IgnoredSources, string(src))
	}
	if s.StrictSession {
		off := false
		f.SessionApproval = &off
	}
	return f
}
