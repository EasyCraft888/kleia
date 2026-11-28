package policy

import (
	"fmt"

	"github.com/easycraft/kleia/internal/ports"
)

// WithProject returns a copy of the policy with a project side (ADR 0082):
// the project's rules, a ceiling under the receiver's, and its dedicated
// grants of contaminated conversations. For each tool the level is then
// the strictest of the receiver's lookup, the project's and, under Within,
// the conversation's. The project's rules get the receiver's built-in
// defaults too, so a core tool automatic on every side stays automatic.
// The receiver is not changed; a nil receiver stands for the default
// levels.
func (p *Policy) WithProject(rules []ports.PermissionRule, grants []ports.Grant) (*Policy, error) {
	out := &Policy{exact: map[string]rule{}}
	if p != nil {
		*out = *p
	}
	side, err := WithDefaults(rules, out.defaults...)
	if err != nil {
		return nil, fmt.Errorf("policy: project rules: %w", err)
	}
	side.grants = ports.CloneGrants(grants)
	out.project = side
	return out, nil
}

// InProject reports whether the policy has a project side (WithProject):
// the conversation belongs to a project.
func (p *Policy) InProject() bool { return p != nil && p.project != nil }

// ceilingLookup is the lookup of the ceiling of a conversation: the
// receiver's own rules, under the project's when it has a project side;
// the stricter wins, the project's on a tie.
func (p *Policy) ceilingLookup(tool string, targets *ports.Targets) Match {
	own := p.lookup(tool, targets)
	side, ok := p.projectLookup(tool, targets)
	if !ok {
		return own
	}
	return stricterOf(side, own)
}

// projectLookup is the lookup of the project's rules; ok is false without
// a project side or when none of its rules matches the tool: a project
// without a rule for a tool leaves it to the user's ("Empty: the user's
// ceiling alone", ADR 0082).
func (p *Policy) projectLookup(tool string, targets *ports.Targets) (Match, bool) {
	if p.project == nil {
		return Match{}, false
	}
	m := p.project.lookup(tool, targets)
	return m, m.Pattern != ""
}

// ProjectLevels returns the level of each tool in a project whose rules
// are rules, under the receiver (the user's policy) as the ceiling: the
// project page's Permissions section. Default is the user's level.
func (p *Policy) ProjectLevels(rules []ports.PermissionRule, tools []string) ([]ToolLevel, error) {
	effective, err := p.WithProject(rules, nil)
	if err != nil {
		return nil, err
	}
	out := make([]ToolLevel, 0, len(tools))
	for _, tool := range tools {
		def := p.Level(tool).Level
		out = append(out, ToolLevel{Tool: tool, Level: effective.Level(tool).Level, Default: def, Allowed: AllowedLevels(def)})
	}
	return out, nil
}

// stricterOf is the stricter of two lookups, first on a tie, which then
// is outside when either is.
func stricterOf(first, second Match) Match {
	switch {
	case strictness(first.Level) > strictness(second.Level):
		return first
	case strictness(first.Level) == strictness(second.Level):
		first.Outside = first.Outside || second.Outside
		return first
	default:
		return second
	}
}
