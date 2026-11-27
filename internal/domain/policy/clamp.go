package policy

import "github.com/easycraft/kleia/internal/ports"

// Clamp is the save check of a conversation's rules (CheckWithin) applied
// rule by rule (ADR 0082): it drops each rule of conv that makes a tool of
// tools looser than the ceiling, that is not a valid rule, or that repeats
// the pattern of an earlier one, and keeps the others in their order.
// Dropping a rule can let a looser one match a tool, so it checks again
// until every kept rule holds. A tool registered later is clamped at
// runtime by Within, as for any saved rule.
func Clamp(ceiling *Policy, conv []ports.PermissionRule, tools []string) (kept []ports.PermissionRule, dropped []ports.PermissionRule) {
	kept = make([]ports.PermissionRule, 0, len(conv))
	seen := make(map[string]bool, len(conv))
	for _, r := range ports.ClonePermissions(conv) {
		if _, err := New([]ports.PermissionRule{r}); err != nil || seen[r.Pattern] {
			dropped = append(dropped, r)
			continue
		}
		seen[r.Pattern] = true
		kept = append(kept, r)
	}
	for {
		pattern, above := firstAbove(ceiling, kept, tools)
		if !above {
			return kept, dropped
		}
		next := kept[:0:0]
		for _, r := range kept {
			if r.Pattern == pattern {
				dropped = append(dropped, r)
				continue
			}
			next = append(next, r)
		}
		kept = next
	}
}

// firstAbove returns the pattern of the rule of conv (valid rules of
// distinct patterns) that makes the first tool looser than the ceiling.
func firstAbove(ceiling *Policy, conv []ports.PermissionRule, tools []string) (string, bool) {
	written := make(map[string]bool, len(conv))
	for _, r := range conv {
		written[r.Pattern] = true
	}
	var defaults []ports.PermissionRule
	if ceiling != nil {
		defaults = ceiling.defaults
	}
	side, err := WithDefaults(conv, defaults...)
	if err != nil {
		return "", false // valid rules of distinct patterns always build
	}
	for _, tool := range tools {
		got := side.Level(tool)
		if written[got.Pattern] && strictness(got.Level) < strictness(ceiling.Level(tool).Level) {
			return got.Pattern, true
		}
	}
	return "", false
}
