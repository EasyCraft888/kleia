package knowledge

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/ports"
)

// ContactResolver resolves the references an email rule names (ADR 0081
// § Indexing and scope rules) to email addresses. The composition root
// implements it over the contacts module, which this module never
// imports. A reference that no longer resolves (the contact deleted, the
// account off or unreachable) is an error.
type ContactResolver interface {
	// Addresses are every email address of the contact ref names.
	Addresses(ctx context.Context, ref string) ([]string, error)
	// GroupAddresses are every address of every contact of the group ref
	// names.
	GroupAddresses(ctx context.Context, ref string) ([]string, error)
}

// ContactRules resolves the email rules naming a contact or a group, for
// the indexer and the search alike: each pass resolves them again
// (Refresh), so a contact who gains an address widens the rule at the next
// pass; a search applies what the last pass resolved (Scope), and resolves
// at once a rule no pass has met yet. A nil *ContactRules, or one with no
// resolver, resolves nothing: such a rule includes nothing and excludes
// nothing.
type ContactRules struct {
	resolver ContactResolver

	mu sync.Mutex
	// last is what each rule resolved to; nil addresses with ok false for
	// one that did not resolve.
	last map[ports.KnowledgeRule]resolution
}

type resolution struct {
	addresses []string
	ok        bool
}

// NewContactRules returns the rules resolved through r.
func NewContactRules(r ContactResolver) *ContactRules {
	return &ContactRules{resolver: r, last: map[ports.KnowledgeRule]resolution{}}
}

// Unresolved is a rule of an email source whose reference did not resolve
// in a pass: the account of its source, and the rule.
type Unresolved struct {
	Account string
	Rule    ports.KnowledgeRule
}

// Refresh resolves again every rule naming a contact or a group of the
// sources, and returns the sources with those rules replaced by sender
// rules (scope.WithContacts), and the rules that did not resolve, once
// per source account. Only the end of ctx is an error.
func (c *ContactRules) Refresh(ctx context.Context, sources []ports.KnowledgeScopeSource) ([]ports.KnowledgeScopeSource, []Unresolved, error) {
	fresh := map[ports.KnowledgeRule]resolution{}
	for _, src := range sources {
		for _, r := range slices.Concat(src.Include, src.Exclude) {
			if _, done := fresh[r]; !done && scope.ContactRule(r) {
				fresh[r] = c.resolve(ctx, r)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err //nolint:wrapcheck // the pass's own cancellation
	}
	if c != nil {
		// A clone: a search (cached) adds to the published map under the
		// lock, while this pass still reads fresh without it.
		c.mu.Lock()
		c.last = maps.Clone(fresh)
		c.mu.Unlock()
	}
	out := make([]ports.KnowledgeScopeSource, 0, len(sources))
	var missing []Unresolved
	for _, src := range sources {
		rewritten, failed := scope.WithContacts(src, func(r ports.KnowledgeRule) ([]string, bool) {
			res := fresh[r]
			return res.addresses, res.ok
		})
		out = append(out, rewritten)
		for _, r := range failed {
			u := Unresolved{Account: src.Ref, Rule: r}
			if !slices.Contains(missing, u) {
				missing = append(missing, u)
			}
		}
	}
	return out, missing, nil
}

// Scope is s with the rules of its email sources naming a contact or a
// group replaced by sender rules: on what the last pass resolved, a rule
// it did not meet resolved now.
func (c *ContactRules) Scope(ctx context.Context, s ports.KnowledgeScope) ports.KnowledgeScope {
	out := ports.KnowledgeScope{ID: s.ID, Name: s.Name, Sources: make([]ports.KnowledgeScopeSource, 0, len(s.Sources))}
	for _, src := range s.Sources {
		rewritten, _ := scope.WithContacts(src, func(r ports.KnowledgeRule) ([]string, bool) {
			res := c.cached(ctx, r)
			return res.addresses, res.ok
		})
		out.Sources = append(out.Sources, rewritten)
	}
	return out
}

// cached is what the last pass resolved r to, or r resolved now.
func (c *ContactRules) cached(ctx context.Context, r ports.KnowledgeRule) resolution {
	if c == nil {
		return resolution{}
	}
	c.mu.Lock()
	res, ok := c.last[r]
	c.mu.Unlock()
	if ok {
		return res
	}
	res = c.resolve(ctx, r)
	if ctx.Err() == nil {
		c.mu.Lock()
		c.last[r] = res
		c.mu.Unlock()
	}
	return res
}

// resolve asks the resolver for r's addresses.
func (c *ContactRules) resolve(ctx context.Context, r ports.KnowledgeRule) resolution {
	if c == nil || c.resolver == nil {
		return resolution{}
	}
	var addresses []string
	var err error
	if r.Dimension == ports.RuleContactGroup {
		addresses, err = c.resolver.GroupAddresses(ctx, r.Value)
	} else {
		addresses, err = c.resolver.Addresses(ctx, r.Value)
	}
	if err != nil {
		return resolution{}
	}
	return resolution{addresses: addresses, ok: true}
}
