package policy

import (
	"fmt"
	"slices"

	"github.com/easycraft/kleia/internal/ports"
)

// trust is what the user decided about contamination (ADR 0048). Its zero
// value is the default: every source contaminates, no exception, session
// approvals offered in a contaminated conversation.
type trust struct {
	ignored    map[ports.TaintSource]bool
	exceptions *Policy // patterns only; a match is an exception
	strict     bool
}

// WithContamination returns a copy of the policy that applies the user's
// contamination settings. The receiver is not changed; a nil receiver
// stands for the default levels.
func (p *Policy) WithContamination(c ports.ContaminationSettings) (*Policy, error) {
	t := trust{strict: c.StrictSession}
	known := ports.TaintSources()
	for _, s := range c.Ignored {
		if !slices.Contains(known, s) {
			return nil, fmt.Errorf("policy: unknown contamination source %q", s)
		}
		if t.ignored == nil {
			t.ignored = make(map[ports.TaintSource]bool)
		}
		t.ignored[s] = true
	}
	if len(c.Exceptions) > 0 {
		rules := make([]ports.PermissionRule, 0, len(c.Exceptions))
		for _, e := range c.Exceptions {
			rules = append(rules, ports.PermissionRule{Pattern: e, Level: ports.LevelAuto})
		}
		ex, err := New(rules)
		if err != nil {
			return nil, fmt.Errorf("policy: contamination exception: %w", err)
		}
		t.exceptions = ex
	}
	out := &Policy{}
	if p != nil {
		*out = *p
	} else {
		out.exact = map[string]rule{}
	}
	out.trust = t
	return out, nil
}

// Contaminates reports whether an untrusted result of a tool marks its
// conversation as contaminated. An empty source always contaminates: a tool
// that did not say where its content comes from cannot be spared, nor can
// an artifact read back (ports.SourceArtifact, ADR 0088): no ignored source
// and no exception spare it.
func (p *Policy) Contaminates(tool string, source ports.TaintSource) bool {
	if p == nil || source == ports.SourceArtifact {
		return true
	}
	if p.trust.exceptions != nil && p.trust.exceptions.Level(tool).Pattern != "" {
		return false
	}
	return source == "" || !p.trust.ignored[source]
}

// SessionWhenContaminated reports whether a contaminated conversation
// offers "yes, always, even in contaminated conversations" (ADR 0079):
// false under the strict rule (contamination.session_approval: false). The
// grants the user set in the settings apply all the same.
func (p *Policy) SessionWhenContaminated() bool {
	return p == nil || !p.trust.strict
}
