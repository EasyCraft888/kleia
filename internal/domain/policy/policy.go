package policy

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

// DefaultLevel is the level of a tool that no rule targets.
const DefaultLevel = ports.LevelConfirm

// pattern: exact tool name (files.delete), pattern (files.*, docker.images.*)
// or universal wildcard (*).
var pattern = regexp.MustCompile(`^(\*|[a-z0-9_]+(\.[a-z0-9_]+)*\.\*|[a-z0-9_]+(\.[a-z0-9_]+)+)$`)

// Match is the level kept for a tool and the rule that set it.
type Match struct {
	Level   ports.PermissionLevel
	Pattern string // empty: no rule, default level
	// Outside: the call is outside the constraints of the rule (or of one
	// side's rule, under a conversation): Level is their Outside level
	// (ADR 0079). Never set without the call's targets.
	Outside bool
}

// rule is one validated rule: its level and constraints.
type rule struct {
	level       ports.PermissionLevel
	constraints *ports.Constraints // nil: none
}

type wildcard struct {
	prefix  string // "files." for files.*, empty for *
	pattern string
	rule
}

// Policy is a validated, frozen set of rules. A nil Policy applies the
// default level to every tool.
type Policy struct {
	exact     map[string]rule
	wildcards []wildcard // from the longest prefix to the shortest
	trust     trust      // contamination settings (ADR 0048)
	// defaults are the built-in rules WithDefaults was given: a
	// conversation's rules get them too (Within).
	defaults []ports.PermissionRule
	// builtin are the patterns that come from defaults alone, no rule of
	// the user's: they match built-in tools only (Call.Foreign, ADR 0099).
	builtin map[string]bool
	// conversation, set by Within, holds the rules of one conversation: the
	// level of a tool is then the stricter of both sides (ADR 0069).
	conversation *Policy
	// grants are the dedicated grants of the user's defaults (ADR 0079),
	// set by WithGrants.
	grants []ports.Grant
}

// New validates the user's rules and builds the policy.
func New(rules []ports.PermissionRule) (*Policy, error) {
	p := &Policy{exact: make(map[string]rule)}
	seen := make(map[string]bool, len(rules))
	for _, r := range rules {
		if !pattern.MatchString(r.Pattern) {
			return nil, fmt.Errorf("policy: invalid pattern %q", r.Pattern)
		}
		if !validLevel(r.Level) {
			return nil, fmt.Errorf("policy: invalid level %q for %q", r.Level, r.Pattern)
		}
		if seen[r.Pattern] {
			return nil, fmt.Errorf("policy: duplicate rule for %q", r.Pattern)
		}
		if err := checkConstraints(r); err != nil {
			return nil, err
		}
		seen[r.Pattern] = true
		entry := rule{level: r.Level, constraints: r.Constraints.Clone()}
		if prefix, ok := strings.CutSuffix(r.Pattern, "*"); ok {
			p.wildcards = append(p.wildcards, wildcard{prefix: prefix, pattern: r.Pattern, rule: entry})
			continue
		}
		p.exact[r.Pattern] = entry
	}
	sort.Slice(p.wildcards, func(i, j int) bool {
		return len(p.wildcards[i].prefix) > len(p.wildcards[j].prefix)
	})
	return p, nil
}

func validLevel(l ports.PermissionLevel) bool {
	switch l {
	case ports.LevelAuto, ports.LevelConfirm, ports.LevelForbidden:
		return true
	default:
		return false
	}
}

// Level returns the level configured for a tool, ignoring the state of the
// conversation and what the call touches: the rule's level, constraints
// aside (what the model is offered, ADR 0079). Under a conversation's rules
// (Within), it is the stricter of the two lookups, the conversation's on a
// tie.
func (p *Policy) Level(tool string) Match {
	return p.LevelOf(tool, nil)
}

// LevelOf is Level for a call that touches targets: on each side, a call
// outside the constraints of its rule gets their Outside level (ADR 0079),
// then the stricter side wins. Nil targets are a call whose targets are not
// known: the rules' levels.
func (p *Policy) LevelOf(tool string, targets *ports.Targets) Match {
	return p.levelOf(tool, targets, false)
}

// levelOf is LevelOf; a foreign tool (an MCP server's) skips the built-in
// default rules, whatever its name (ADR 0099, audit K-13).
func (p *Policy) levelOf(tool string, targets *ports.Targets, foreign bool) Match {
	if p == nil {
		return Match{Level: DefaultLevel}
	}
	own := p.lookup(tool, targets, foreign)
	if p.conversation == nil {
		return own
	}
	conv := p.conversation.lookup(tool, targets, foreign)
	switch {
	case strictness(conv.Level) > strictness(own.Level):
		return conv
	case strictness(conv.Level) == strictness(own.Level):
		conv.Outside = conv.Outside || own.Outside
		return conv
	default:
		return own
	}
}

// lookup is the longest match of the policy's own rules, its constraints
// applied to the targets.
func (p *Policy) lookup(tool string, targets *ports.Targets, foreign bool) Match {
	if r, ok := p.exact[tool]; ok && (!foreign || !p.builtin[tool]) {
		return r.match(tool, targets)
	}
	for _, w := range p.wildcards {
		if foreign && p.builtin[w.pattern] {
			continue
		}
		if strings.HasPrefix(tool, w.prefix) {
			return w.match(w.pattern, targets)
		}
	}
	return Match{Level: DefaultLevel}
}

// match is the level the rule gives a call to targets.
func (r rule) match(pattern string, targets *ports.Targets) Match {
	if targets != nil && !allows(r.constraints, *targets) {
		return Match{Level: outsideLevel(r.constraints), Pattern: pattern, Outside: true}
	}
	return Match{Level: r.level, Pattern: pattern}
}

// Constrained reports whether the rule a tool matches carries constraints,
// on either side under a conversation's rules: its level then holds only
// inside them (permissions.request, ADR 0079).
func (p *Policy) Constrained(tool string) bool {
	if p == nil {
		return false
	}
	if p.conversation.Constrained(tool) {
		return true
	}
	if r, ok := p.exact[tool]; ok {
		return r.constraints != nil
	}
	for _, w := range p.wildcards {
		if strings.HasPrefix(tool, w.prefix) {
			return w.constraints != nil
		}
	}
	return false
}

// Forbidden reports whether a tool is forbidden by the configuration. A
// forbidden tool is never offered to the model.
func (p *Policy) Forbidden(tool string) bool {
	return p.Level(tool).Level == ports.LevelForbidden
}

// WithDefaults builds the policy of the user's rules, plus default rules for
// the tools no rule of the user matches (core tools that need no validation
// of their own). A rule of the user always wins, wildcards included.
func WithDefaults(rules []ports.PermissionRule, defaults ...ports.PermissionRule) (*Policy, error) {
	user, err := New(rules)
	if err != nil {
		return nil, err
	}
	var extra []ports.PermissionRule
	builtin := map[string]bool{}
	for _, d := range defaults {
		if user.Level(d.Pattern).Pattern == "" {
			extra = append(extra, d)
			builtin[d.Pattern] = true
		}
	}
	p := user
	if len(extra) > 0 {
		if p, err = New(append(extra, rules...)); err != nil {
			return nil, err
		}
	}
	p.defaults = slices.Clone(defaults)
	p.builtin = builtin
	return p, nil
}
