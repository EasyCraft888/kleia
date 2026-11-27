package policy

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// exactTool is an exact tool name: a prefix and a name, never a pattern.
var exactTool = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)+$`)

// WithGrants returns a copy of the policy holding the dedicated grants of
// the user's defaults (Settings.ContaminatedGrants, ADR 0079). The receiver
// is not changed; a nil receiver stands for the default levels.
func (p *Policy) WithGrants(grants []ports.Grant) *Policy {
	out := &Policy{exact: map[string]rule{}}
	if p != nil {
		*out = *p
	}
	out.grants = ports.CloneGrants(grants)
	return out
}

// Grants returns a copy of the dedicated grants of the user's defaults.
func (p *Policy) Grants() []ports.Grant {
	if p == nil {
		return nil
	}
	return ports.CloneGrants(p.grants)
}

// Dedicated tells where a dedicated grant covers a call of tool to targets
// that resolves to confirm (ADR 0079, ADR 0082): ScopeConversation for one
// the conversation holds (conv), ScopeProject for one of its project,
// unless the conversation's own rules made the tool stricter than the
// ceiling for that call, ScopeDefaults for one of the user's defaults,
// unless the conversation's or the project's rules made it stricter than
// the user's (a restriction wins). A grant with constraints covers only a
// call whose targets are known and inside them (Covers). The caller never
// asks for a forbidden tool nor a once-only one: no grant applies to them.
func (p *Policy) Dedicated(tool string, targets *ports.Targets, conv []ports.Grant) (ports.Scope, bool) {
	_, scope, ok := p.DedicatedGrant(tool, targets, conv)
	return scope, ok
}

// DedicatedGrant is Dedicated with the grant that covers the call, as the
// journal records it (ADR 0079).
func (p *Policy) DedicatedGrant(tool string, targets *ports.Targets, conv []ports.Grant) (ports.Grant, ports.Scope, bool) {
	if g, ok := covered(conv, tool, targets); ok {
		return g, ports.ScopeConversation, true
	}
	if p == nil || p.restricted(tool, targets) {
		return ports.Grant{}, "", false
	}
	if p.project != nil {
		if g, ok := covered(p.project.grants, tool, targets); ok {
			return g, ports.ScopeProject, true
		}
		if m, ok := p.projectLookup(tool, targets); ok && strictness(m.Level) > strictness(p.lookup(tool, targets).Level) {
			return ports.Grant{}, "", false
		}
	}
	g, ok := covered(p.grants, tool, targets)
	if !ok {
		return ports.Grant{}, "", false
	}
	return g, ports.ScopeDefaults, true
}

// restricted reports whether the conversation's own rules make a call of
// tool to targets stricter than the ceiling's.
func (p *Policy) restricted(tool string, targets *ports.Targets) bool {
	if p.conversation == nil {
		return false
	}
	return strictness(p.conversation.lookup(tool, targets).Level) > strictness(p.ceilingLookup(tool, targets).Level)
}

// covered is the grant of grants for tool that covers a call to targets,
// if any.
func covered(grants []ports.Grant, tool string, targets *ports.Targets) (ports.Grant, bool) {
	for _, g := range grants {
		if g.Tool == tool && Covers(g.Constraints, targets) {
			return ports.Grant{Tool: g.Tool, Constraints: g.Constraints.Clone()}, true
		}
	}
	return ports.Grant{}, false
}

// WithGrant returns a copy of grants with the grant of g.Tool replaced by
// g, or g appended when there was none.
func WithGrant(grants []ports.Grant, g ports.Grant) []ports.Grant {
	out := make([]ports.Grant, 0, len(grants)+1)
	set := false
	for _, x := range ports.CloneGrants(grants) {
		if x.Tool == g.Tool {
			x = g
			set = true
		}
		out = append(out, x)
	}
	if !set {
		out = append(out, g)
	}
	return out
}

// CheckGrants validates dedicated grants: an exact tool name each, one
// grant per tool, and constraints, when given, valid as a rule's, without
// an outside level. A problem is settings.invalid_grant {tool}.
func CheckGrants(grants []ports.Grant) error {
	seen := make(map[string]bool, len(grants))
	for _, g := range grants {
		if err := checkGrant(g); err != nil {
			return fmt.Errorf("policy: %w", errcode.Wrap(errcode.SettingsInvalidGrant, err, "tool", g.Tool))
		}
		if seen[g.Tool] {
			return fmt.Errorf("policy: %w", errcode.Wrap(errcode.SettingsInvalidGrant, fmt.Errorf("%q is granted twice", g.Tool), "tool", g.Tool))
		}
		seen[g.Tool] = true
	}
	return nil
}

func checkGrant(g ports.Grant) error {
	if !exactTool.MatchString(g.Tool) {
		return fmt.Errorf("%q is not an exact tool name", g.Tool)
	}
	c := g.Constraints
	if c == nil {
		return nil
	}
	if c.Outside != "" {
		return fmt.Errorf("a grant of %q has no outside level", g.Tool)
	}
	if len(c.Folders)+len(c.Accounts)+len(c.Recipients) == 0 {
		return fmt.Errorf("the constraints of %q bound nothing", g.Tool)
	}
	// The same bounds as a rule's (ADR 0079).
	return checkConstraints(ports.PermissionRule{Pattern: g.Tool, Level: ports.LevelConfirm, Constraints: c})
}

// SameRules reports whether p and q give every tool the same levels, with
// the same contamination settings: only their dedicated grants may differ.
func (p *Policy) SameRules(q *Policy) bool {
	if p == nil || q == nil {
		return p == q
	}
	a, b := *p, *q
	a.grants, b.grants = nil, nil
	return reflect.DeepEqual(a, b)
}

// GrantBounds are the constraints a dedicated grant of tool saved from a
// dialog carries (ADR 0079): those of the rules that give the tool its
// level, on every side under a project's or a conversation's rules, so the
// grant stays bounded the way the rules bound the call. Several sides
// constrained, a kind is bounded by what all allow. Nil: no rule bounds the tool. ok is false
// when the sides allow nothing in common for a kind: no grant can be
// saved.
func (p *Policy) GrantBounds(tool string) (bounds *ports.Constraints, ok bool) {
	if p == nil {
		return nil, true
	}
	bounds, ok = p.ruleConstraints(tool), true
	for _, side := range []*Policy{p.project, p.conversation} {
		if side == nil {
			continue
		}
		var both bool
		bounds, both = intersect(bounds, side.ruleConstraints(tool))
		ok = ok && both
	}
	return bounds, ok
}

// ruleConstraints are the constraints of the policy's own rule for tool,
// without their outside level; nil when it has none.
func (p *Policy) ruleConstraints(tool string) *ports.Constraints {
	var c *ports.Constraints
	if r, ok := p.exact[tool]; ok {
		c = r.constraints
	} else {
		for _, w := range p.wildcards {
			if strings.HasPrefix(tool, w.prefix) {
				c = w.constraints
				break
			}
		}
	}
	if c == nil {
		return nil
	}
	out := c.Clone()
	out.Outside = ""
	return out
}

// intersect bounds each kind by what both a and b allow; nil is no bound.
// ok is false when a kind both bound has nothing in common.
func intersect(a, b *ports.Constraints) (*ports.Constraints, bool) {
	switch {
	case a == nil:
		return b, true
	case b == nil:
		return a, true
	}
	folders, okF := both(a.Folders, b.Folders, inFolders)
	accounts, okA := both(a.Accounts, b.Accounts, func(x string, in []string) bool { return slices.Contains(in, x) })
	recipients, okR := both(a.Recipients, b.Recipients, recipientIn)
	return &ports.Constraints{Folders: folders, Accounts: accounts, Recipients: recipients}, okF && okA && okR
}

// both keeps the entries of each list the other allows (inside), or a
// list alone when the other is empty (no bound of that kind); ok is false
// when both bound the kind and nothing is left.
func both(a, b []string, inside func(string, []string) bool) (out []string, ok bool) {
	switch {
	case len(a) == 0:
		return slices.Clone(b), true
	case len(b) == 0:
		return slices.Clone(a), true
	}
	out = []string{}
	for _, x := range a {
		if inside(x, b) && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	for _, x := range b {
		if inside(x, a) && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out, len(out) > 0
}

// recipientIn reports whether every address r allows is allowed by in: an
// address in, or a "@domain" that in holds as such.
func recipientIn(r string, in []string) bool {
	if strings.HasPrefix(r, "@") {
		return slices.ContainsFunc(in, func(x string) bool { return strings.EqualFold(x, r) })
	}
	return toRecipients(r, in)
}
