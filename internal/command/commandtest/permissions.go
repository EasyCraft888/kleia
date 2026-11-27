package commandtest

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

// Permissions is an in-memory ports.ConversationPermissions: the rules of
// each conversation, set with Set. Err, if set, is returned by each Rules.
type Permissions struct {
	mu     sync.Mutex
	rules  map[ports.ConversationID][]ports.PermissionRule
	grants map[ports.ConversationID][]ports.Grant
	Err    error
	reads  int
}

// SetGrants gives a conversation its own dedicated grants (ADR 0079).
func (p *Permissions) SetGrants(conv ports.ConversationID, grants ...ports.Grant) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.grants == nil {
		p.grants = make(map[ports.ConversationID][]ports.Grant)
	}
	p.grants[conv] = ports.CloneGrants(grants)
}

// ContaminatedGrants implements ports.ConversationPermissions; Err, if
// set, is returned too.
func (p *Permissions) ContaminatedGrants(_ context.Context, conv ports.ConversationID) ([]ports.Grant, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Err != nil {
		return nil, p.Err
	}
	return ports.CloneGrants(p.grants[conv]), nil
}

// Set gives a conversation its own rules.
func (p *Permissions) Set(conv ports.ConversationID, rules ...ports.PermissionRule) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.rules == nil {
		p.rules = make(map[ports.ConversationID][]ports.PermissionRule)
	}
	p.rules[conv] = slices.Clone(rules)
}

// Rules implements ports.ConversationPermissions.
func (p *Permissions) Rules(_ context.Context, conv ports.ConversationID) ([]ports.PermissionRule, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reads++
	if p.Err != nil {
		return nil, false, p.Err
	}
	rules, found := p.rules[conv]
	return slices.Clone(rules), found, nil
}

// Reads is the number of Rules calls.
func (p *Permissions) Reads() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reads
}

// Grants is the in-memory ports.PermissionGrants over Permissions: a rule
// granted to a conversation joins its rules (policy.WithRule), or the
// rules given by Defaults for a conversation without any. Err, if set, is
// returned by each GrantRule and GrantContaminated; ContaminatedErr by each
// GrantContaminated only.
type Grants struct {
	Perms    *Permissions
	Defaults []ports.PermissionRule
	Err      error
	// ContaminatedErr, if set, fails GrantContaminated only.
	ContaminatedErr error
	// RuleErr, if set, fails GrantRule only.
	RuleErr error
	// Saved are the dedicated grants saved to the user's defaults
	// (GrantContaminated with ScopeDefaults), in order; OnDefaults, if set,
	// is called after each, as the composition root applies the settings.
	Saved      []ports.Grant
	OnDefaults func([]ports.Grant)
	// ProjectRules and ProjectGrants are what was granted "this project"
	// (ADR 0082), in order; ProjectErr, if set, fails those grants.
	ProjectRules  []ports.PermissionRule
	ProjectGrants []ports.Grant
	ProjectErr    error
}

// GrantProjectRule implements ports.PermissionGrants: the rule joins
// ProjectRules.
func (g *Grants) GrantProjectRule(_ context.Context, _ ports.ConversationID, rule ports.PermissionRule) error {
	if g.Err != nil {
		return g.Err
	}
	if g.ProjectErr != nil {
		return g.ProjectErr
	}
	g.ProjectRules = policy.WithRule(g.ProjectRules, rule)
	return nil
}

// GrantContaminated implements ports.PermissionGrants: a conversation's
// grant joins its grants in Perms, a defaults' one joins Saved.
func (g *Grants) GrantContaminated(ctx context.Context, conv ports.ConversationID, grant ports.Grant, scope ports.Scope) error {
	if g.Err != nil {
		return g.Err
	}
	if g.ContaminatedErr != nil {
		return g.ContaminatedErr
	}
	switch scope {
	case ports.ScopeConversation:
		own, err := g.Perms.ContaminatedGrants(ctx, conv)
		if err != nil {
			return err
		}
		g.Perms.SetGrants(conv, policy.WithGrant(own, grant)...)
	case ports.ScopeProject:
		if g.ProjectErr != nil {
			return g.ProjectErr
		}
		g.ProjectGrants = policy.WithGrant(g.ProjectGrants, grant)
	case ports.ScopeDefaults:
		g.Saved = policy.WithGrant(g.Saved, grant)
		if g.OnDefaults != nil {
			g.OnDefaults(ports.CloneGrants(g.Saved))
		}
	default:
		return fmt.Errorf("commandtest: no grant for the scope %q", scope)
	}
	return nil
}

// GrantRule implements ports.PermissionGrants.
func (g *Grants) GrantRule(ctx context.Context, conv ports.ConversationID, rule ports.PermissionRule) error {
	if g.Err != nil {
		return g.Err
	}
	if g.RuleErr != nil {
		return g.RuleErr
	}
	rules, found, err := g.Perms.Rules(ctx, conv)
	if err != nil {
		return err
	}
	if !found {
		rules = slices.Clone(g.Defaults)
	}
	g.Perms.Set(conv, policy.WithRule(rules, rule)...)
	return nil
}
