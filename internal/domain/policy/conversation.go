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
	out := &Policy{exact: map[string]ports.PermissionLevel{}}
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
			return errcode.Wrap(errcode.SettingsInvalidPattern, err, "pattern", r.Pattern)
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
