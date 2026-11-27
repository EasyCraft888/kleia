package policy

import (
	"fmt"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// strictness orders the levels: forbidden > confirm > auto.
func strictness(l ports.PermissionLevel) int {
	switch l {
	case ports.LevelAuto:
		return 0
	case ports.LevelConfirm:
		return 1
	default: // forbidden, or a level no rule can hold
		return 2
	}
}

// Within returns the policy of a conversation whose own rules are conv,
// under the receiver as the ceiling (ADR 0069): for each tool, the level is
// the stricter of the ceiling's lookup and the conversation's, each the
// usual longest match. The conversation's rules get the ceiling's built-in
// defaults too, so a core tool automatic on both sides stays automatic. The
// contamination settings are the ceiling's only. The receiver is not
// changed; a nil receiver stands for the default levels.
func (p *Policy) Within(conv []ports.PermissionRule) (*Policy, error) {
	out := &Policy{exact: map[string]rule{}}
	if p != nil {
		*out = *p
	}
	side, err := WithDefaults(conv, out.defaults...)
	if err != nil {
		return nil, fmt.Errorf("policy: conversation rules: %w", err)
	}
	out.conversation = side
	return out, nil
}

// CheckWithin is the save check of a conversation's rules (ADR 0069): it
// refuses them when one makes a tool of tools looser than the ceiling, with
// the code settings.above_ceiling and the params {pattern, tool}. An
// invalid rule is settings.invalid_pattern {pattern}. A tool registered
// later is clamped at runtime by Within, whatever was saved.
func CheckWithin(ceiling *Policy, conv []ports.PermissionRule, tools []string) error {
	written := make(map[string]bool, len(conv))
	for _, r := range conv {
		if _, err := New([]ports.PermissionRule{r}); err != nil {
			return RuleError(err, r.Pattern)
		}
		written[r.Pattern] = true
	}
	var defaults []ports.PermissionRule
	if ceiling != nil {
		defaults = ceiling.defaults
	}
	side, err := WithDefaults(conv, defaults...)
	if err != nil {
		return errcode.Wrap(errcode.SettingsInvalidPattern, err, "pattern", "")
	}
	for _, tool := range tools {
		got := side.Level(tool)
		// Only a rule the conversation holds can loosen a tool: no rule, or
		// a built-in default, is clamped by the ceiling at runtime.
		if !written[got.Pattern] {
			continue
		}
		if strictness(got.Level) < strictness(ceiling.Level(tool).Level) {
			return fmt.Errorf("policy: %w", errcode.New(errcode.SettingsAboveCeiling, "pattern", got.Pattern, "tool", tool))
		}
	}
	return nil
}

// RuleError is the coded error of an invalid rule, for whoever saves rules:
// its own code when it has one (settings.invalid_constraint),
// settings.invalid_pattern {pattern} otherwise.
func RuleError(err error, pattern string) error {
	if _, ok := errcode.As(err); ok {
		return err
	}
	return errcode.Wrap(errcode.SettingsInvalidPattern, err, "pattern", pattern)
}

// ToolLevel is how one tool stands in a conversation, against the ceiling
// (the conversation panel's Permissions tab, E26-4).
type ToolLevel struct {
	Tool string
	// Level is the tool's level in the conversation: the stricter side.
	Level ports.PermissionLevel
	// Default is the ceiling's level: the user's current defaults, the
	// built-in ones included.
	Default ports.PermissionLevel
	// Allowed are the levels the user may give the tool in the
	// conversation, from the loosest: never looser than Default.
	Allowed []ports.PermissionLevel
}

// Differs reports whether the conversation sets the tool apart from the
// user's current defaults.
func (t ToolLevel) Differs() bool { return t.Level != t.Default }

// levels are the permission levels, from the loosest to the strictest.
var levels = []ports.PermissionLevel{ports.LevelAuto, ports.LevelConfirm, ports.LevelForbidden}

// AllowedLevels returns the levels no looser than ceiling, from the
// loosest.
func AllowedLevels(ceiling ports.PermissionLevel) []ports.PermissionLevel {
	out := make([]ports.PermissionLevel, 0, len(levels))
	for _, l := range levels {
		if strictness(l) >= strictness(ceiling) {
			out = append(out, l)
		}
	}
	return out
}

// ToolLevels returns the level of each tool in a conversation whose own
// rules are conv, under the receiver as the ceiling. custom false is a
// conversation without settings of its own: it follows the ceiling alone,
// whatever conv holds (ADR 0069).
func (p *Policy) ToolLevels(conv []ports.PermissionRule, custom bool, tools []string) ([]ToolLevel, error) {
	effective := p
	if custom {
		var err error
		if effective, err = p.Within(conv); err != nil {
			return nil, err
		}
	}
	out := make([]ToolLevel, 0, len(tools))
	for _, tool := range tools {
		def := p.Level(tool).Level
		out = append(out, ToolLevel{Tool: tool, Level: effective.Level(tool).Level, Default: def, Allowed: AllowedLevels(def)})
	}
	return out, nil
}

// WithRule returns a copy of rules with the exact rule of rule.Pattern
// replaced by rule, its constraints included, or rule appended when there
// was none. A forbidden rule takes no constraints (ADR 0079).
func WithRule(rules []ports.PermissionRule, rule ports.PermissionRule) []ports.PermissionRule {
	rule.Constraints = rule.Constraints.Clone()
	if rule.Level == ports.LevelForbidden {
		rule.Constraints = nil
	}
	out := make([]ports.PermissionRule, 0, len(rules)+1)
	set := false
	for _, r := range ports.ClonePermissions(rules) {
		if r.Pattern == rule.Pattern {
			r = rule
			set = true
		}
		out = append(out, r)
	}
	if !set {
		out = append(out, rule)
	}
	return out
}

// WithLevel returns a copy of rules with an exact rule giving tool the
// level (WithRule): the exact rule it had keeps its constraints, unless the
// level is forbidden.
func WithLevel(rules []ports.PermissionRule, tool string, level ports.PermissionLevel) []ports.PermissionRule {
	rule := ports.PermissionRule{Pattern: tool, Level: level}
	for _, r := range rules {
		if r.Pattern == tool {
			rule.Constraints = r.Constraints
		}
	}
	return WithRule(rules, rule)
}

// Stricter reports whether level a is stricter than level b (forbidden >
// confirm > auto).
func Stricter(a, b ports.PermissionLevel) bool { return strictness(a) > strictness(b) }
