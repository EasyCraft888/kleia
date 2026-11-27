package policy

import "github.com/easycraft/kleia/internal/ports"

// RuleFor returns the rule of rules that sets the level of tool, by the
// longest match (an exact rule first, then the longest wildcard), as a copy
// that shares nothing with rules. ok is false when no rule matches the
// tool, or when rules are not valid.
func RuleFor(rules []ports.PermissionRule, tool string) (ports.PermissionRule, bool) {
	p, err := New(rules)
	if err != nil {
		return ports.PermissionRule{}, false
	}
	pattern := p.Level(tool).Pattern
	if pattern == "" {
		return ports.PermissionRule{}, false
	}
	for _, r := range rules {
		if r.Pattern == pattern {
			r.Constraints = r.Constraints.Clone()
			return r, true
		}
	}
	return ports.PermissionRule{}, false // unreachable: the pattern is one of rules
}
