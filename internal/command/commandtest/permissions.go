package commandtest

import (
	"context"
	"slices"
	"sync"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

// Permissions is an in-memory ports.ConversationPermissions: the rules of
// each conversation, set with Set. Err, if set, is returned by each Rules.
type Permissions struct {
	mu    sync.Mutex
	rules map[ports.ConversationID][]ports.PermissionRule
	Err   error
	reads int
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
// returned by each GrantRule.
type Grants struct {
	Perms    *Permissions
	Defaults []ports.PermissionRule
	Err      error
}

// GrantRule implements ports.PermissionGrants.
func (g *Grants) GrantRule(ctx context.Context, conv ports.ConversationID, rule ports.PermissionRule) error {
	if g.Err != nil {
		return g.Err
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
