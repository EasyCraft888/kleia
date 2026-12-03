package wails

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// ToolKinds returns, for every registered tool, the kinds of constraints
// its calls can be bounded by (command.Targeter.TargetKinds, ADR 0079).
type ToolKinds func() map[string][]string

// constraintKinds are the kinds of constraints, in the order they are shown.
var constraintKinds = []string{"folders", "accounts", "recipients", "domains"}

// matches reports whether a rule's pattern (exact, "prefix.*" or "*")
// matches tool.
func matches(pattern, tool string) bool {
	if pattern == "*" || pattern == tool {
		return true
	}
	prefix, ok := strings.CutSuffix(pattern, "*")
	return ok && strings.HasPrefix(tool, prefix)
}

// patternKinds are the kinds declared by at least one registered tool the
// pattern matches, in their shown order. partial: a tool the pattern
// matches does not declare every one of them, so a constraint of that kind
// leaves it unbounded. matched: the pattern matches a registered tool.
func patternKinds(pattern string, kinds map[string][]string) (union []string, partial, matched bool) {
	var tools [][]string
	for tool, declared := range kinds {
		if matches(pattern, tool) {
			tools = append(tools, declared)
		}
	}
	for _, kind := range constraintKinds {
		count := 0
		for _, declared := range tools {
			if slices.Contains(declared, kind) {
				count++
			}
		}
		if count > 0 {
			union = append(union, kind)
			partial = partial || count < len(tools)
		}
	}
	return union, partial, len(tools) > 0
}

// checkKinds refuses a rule whose constraints name a kind no registered
// tool it matches declares, with settings.invalid_constraint {pattern,
// kind}: such a constraint could never bound anything. Only the rules whose
// constraints differ from before are checked, so a rule saved earlier never
// blocks another change; nor is a pattern that matches no registered tool
// (a module turned off). Nil kinds: nothing is checked.
func checkKinds(rules, before []ports.PermissionRule, kinds map[string][]string) error {
	if kinds == nil {
		return nil
	}
	for _, rule := range rules {
		constraints := rule.Constraints
		if constraints == nil || slices.ContainsFunc(before, func(earlier ports.PermissionRule) bool {
			return earlier.Pattern == rule.Pattern && reflect.DeepEqual(earlier.Constraints, constraints)
		}) {
			continue
		}
		union, _, matched := patternKinds(rule.Pattern, kinds)
		if !matched {
			continue
		}
		for kind, entries := range map[string][]string{
			"folders": constraints.Folders, "accounts": constraints.Accounts, "recipients": constraints.Recipients, "domains": constraints.Domains,
		} {
			if len(entries) > 0 && !slices.Contains(union, kind) {
				return fmt.Errorf("settings: %w", errcode.New(errcode.SettingsInvalidConstraint, "pattern", rule.Pattern, "kind", kind))
			}
		}
	}
	return nil
}

// project keeps of constraints the kinds a tool declares; nil when nothing is left.
func project(constraints *ports.Constraints, kinds []string) *ports.Constraints {
	if constraints == nil {
		return nil
	}
	out := constraints.Clone()
	if !slices.Contains(kinds, "folders") {
		out.Folders = nil
	}
	if !slices.Contains(kinds, "accounts") {
		out.Accounts = nil
	}
	if !slices.Contains(kinds, "recipients") {
		out.Recipients = nil
	}
	if !slices.Contains(kinds, "domains") {
		out.Domains = nil
	}
	if out.Empty() {
		return nil
	}
	return out
}
