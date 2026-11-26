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
}

type wildcard struct {
	prefix  string // "files." for files.*, empty for *
	pattern string
	level   ports.PermissionLevel
}

// Policy is a validated, frozen set of rules. A nil Policy applies the
// default level to every tool.
type Policy struct {
	exact     map[string]ports.PermissionLevel
	wildcards []wildcard // from the longest prefix to the shortest
	trust     trust      // contamination settings (ADR 0048)
	// defaults are the built-in rules WithDefaults was given: a
	// conversation's rules get them too (Within).
	defaults []ports.PermissionRule
	// conversation, set by Within, holds the rules of one conversation: the
	// level of a tool is then the stricter of both sides (ADR 0069).
	conversation *Policy
}

// New validates the user's rules and builds the policy.
func New(rules []ports.PermissionRule) (*Policy, error) {
	p := &Policy{exact: make(map[string]ports.PermissionLevel)}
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
		seen[r.Pattern] = true
		if prefix, ok := strings.CutSuffix(r.Pattern, "*"); ok {
			p.wildcards = append(p.wildcards, wildcard{prefix: prefix, pattern: r.Pattern, level: r.Level})
			continue
		}
		p.exact[r.Pattern] = r.Level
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
// conversation. Under a conversation's rules (Within), it is the stricter
// of the two lookups, the conversation's on a tie.
func (p *Policy) Level(tool string) Match {
	if p == nil {
		return Match{Level: DefaultLevel}
	}
	own := p.lookup(tool)
	if p.conversation == nil {
		return own
	}
	if conv := p.conversation.lookup(tool); strictness(conv.Level) >= strictness(own.Level) {
		return conv
	}
	return own
}

// lookup is the longest match of the policy's own rules.
func (p *Policy) lookup(tool string) Match {
	if level, ok := p.exact[tool]; ok {
		return Match{Level: level, Pattern: tool}
	}
	for _, w := range p.wildcards {
		if strings.HasPrefix(tool, w.prefix) {
			return Match{Level: w.level, Pattern: w.pattern}
		}
	}
	return Match{Level: DefaultLevel}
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
	for _, d := range defaults {
		if user.Level(d.Pattern).Pattern == "" {
			extra = append(extra, d)
		}
	}
	p := user
	if len(extra) > 0 {
		if p, err = New(append(extra, rules...)); err != nil {
			return nil, err
		}
	}
	p.defaults = slices.Clone(defaults)
	return p, nil
}
