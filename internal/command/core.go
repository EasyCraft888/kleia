package command

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// DefaultTimeout is the maximum execution time of a tool, if Deps sets none.
const DefaultTimeout = 60 * time.Second

// toolName: at least a prefix (module or MCP server) and a name, in lowercase.
var toolName = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)+$`)

// Deps groups the core's dependencies.
type Deps struct {
	Policy   *policy.Policy // the user's rules; nil: everything needs confirmation
	Approver ports.Approver // required
	Journal  ports.Journal  // required
	Timeout  time.Duration  // maximum delay per call; zero: DefaultTimeout
	Debug    bool           // journals the full content of calls
	// Incognito, optional: nil means never incognito. While it is on with the
	// audit log switch in effect, calls are not journaled (ADR 0036).
	Incognito ports.Incognito
	// Permissions, optional, holds the rules of each conversation, which
	// can only restrict Policy (ADR 0069). Nil: Policy alone.
	Permissions ports.ConversationPermissions
	// Grants, optional, saves the permissions the user grants a
	// conversation from a permissions.request (ADR 0079). Nil: only "once"
	// is offered.
	Grants ports.PermissionGrants
	// Projects, optional, tells the project of each conversation, whose
	// rules are a ceiling between the user's and the conversation's (ADR
	// 0082). Nil: no projects.
	Projects ports.ConversationProjects
	// IsIncognito, optional, tells an incognito conversation: it is never
	// offered to save a grant to the user's defaults, its grants staying in
	// its memory store (ADR 0036, ADR 0079). Nil: none is.
	IsIncognito func(ports.ConversationID) bool
}

// Core builds the Commands and carries their shared state: the current policy
// and the "for this session" approvals. It is the only constructor of
// Command.
type Core struct {
	policy        atomic.Pointer[policy.Policy]
	approver      ports.Approver
	journal       ports.Journal
	timeout       time.Duration
	debug         bool
	incognito     ports.Incognito
	perms         ports.ConversationPermissions
	projects      ports.ConversationProjects
	saved         ports.PermissionGrants
	incognitoConv func(ports.ConversationID) bool
	grants        grants
}

// NewCore creates the core.
func NewCore(d Deps) (*Core, error) {
	if d.Approver == nil || d.Journal == nil {
		return nil, errors.New("command: Approver and Journal are required")
	}
	c := &Core{approver: d.Approver, journal: d.Journal, timeout: d.Timeout, debug: d.Debug, incognito: d.Incognito, perms: d.Permissions, projects: d.Projects, saved: d.Grants, incognitoConv: d.IsIncognito}
	if c.timeout <= 0 {
		c.timeout = DefaultTimeout
	}
	c.policy.Store(d.Policy)
	return c, nil
}

// SetPolicy replaces the policy, after the user changed the settings. The
// "for this session" approvals are forgotten when the levels or the
// contamination settings changed; a change of the dedicated grants alone
// (one saved from a dialog, ADR 0079) keeps them.
func (c *Core) SetPolicy(p *policy.Policy) {
	if old := c.policy.Swap(p); !old.SameRules(p) {
		c.grants.reset()
	}
}

// Policy returns the current policy: the user's rules, the ceiling of
// every conversation.
func (c *Core) Policy() *policy.Policy {
	return c.policy.Load()
}

// listing is the policy the tools offered to a conversation's model follow:
// its rules unreadable, the ceiling (ADR 0069); Execute still refuses the
// call.
func (c *Core) listing(ctx context.Context, conv ports.ConversationID) *policy.Policy {
	p, err := c.policyFor(ctx, conv)
	if err != nil {
		return c.Policy()
	}
	return p
}

// ForgetConversation forgets the "for this session" approvals of one
// conversation, after the user saved its settings (ADR 0069).
func (c *Core) ForgetConversation(conv ports.ConversationID) {
	c.grants.forget(conv)
}

// policyFor is the policy of a conversation: its ceiling (ceilingFor, the
// user's rules and its project's) under the conversation's own rules
// (policy.Within), or the ceiling alone without a conversation, without
// Permissions, or for a conversation without rules of its own. An error
// means the conversation's rules or its project are unknown: the caller
// never falls back to the ceiling for a call.
func (c *Core) policyFor(ctx context.Context, conv ports.ConversationID) (*policy.Policy, error) {
	ceiling, err := c.ceilingFor(ctx, conv)
	if err != nil {
		return nil, err
	}
	if conv == "" || c.perms == nil {
		return ceiling, nil
	}
	rules, found, err := c.perms.Rules(ctx, conv)
	if err != nil {
		return nil, fmt.Errorf("command: conversation rules: %w", err)
	}
	if !found {
		return ceiling, nil
	}
	p, err := ceiling.Within(rules)
	if err != nil {
		return nil, fmt.Errorf("command: %w", err)
	}
	return p, nil
}

// ceilingFor is the ceiling of a conversation (ADR 0082): the user's
// rules, with its project's folded in (policy.WithProject) when it belongs
// to one. A project that cannot be looked up is
// command.project_unavailable: the project may be stricter, so nobody
// guesses.
func (c *Core) ceilingFor(ctx context.Context, conv ports.ConversationID) (*policy.Policy, error) {
	user := c.Policy()
	if conv == "" || c.projects == nil {
		return user, nil
	}
	p, found, err := c.projects.ProjectOf(ctx, conv)
	if err != nil {
		return nil, fmt.Errorf("command: %w", errcode.Wrap(errcode.CommandProjectUnavailable, err))
	}
	if !found {
		return user, nil
	}
	ceiling, err := user.WithProject(p.Permissions, p.ContaminatedGrants)
	if err != nil {
		return nil, fmt.Errorf("command: %w", errcode.Wrap(errcode.CommandProjectUnavailable, err))
	}
	return ceiling, nil
}

// defaultsOffered reports whether a grant of conv may be saved to the
// user's defaults: a grant store, and a conversation that is not incognito.
func (c *Core) defaultsOffered(conv ports.ConversationID) bool {
	return c.saved != nil && (c.incognitoConv == nil || !c.incognitoConv(conv))
}

// dedicated tells where a dedicated grant covers a call of tool to targets
// in the conversation, under its policy p (ADR 0079). The conversation's grants
// unreadable, only the user's defaults count: the call asks rather than
// guess.
func (c *Core) dedicated(ctx context.Context, conv ports.ConversationID, tool string, targets *ports.Targets, p *policy.Policy) (ports.Grant, ports.Scope, bool) {
	var own []ports.Grant
	if conv != "" && c.perms != nil {
		if g, err := c.perms.ContaminatedGrants(ctx, conv); err == nil {
			own = g
		}
	}
	return p.DedicatedGrant(tool, targets, own)
}

// Wrap checks a handler's declaration and wraps it in a Command. The
// specification, the effects and the schema are read once, here; only the
// description of a Describer is read again at each Spec.
func (c *Core) Wrap(h Handler) (*Command, error) {
	if c == nil || c.approver == nil || h == nil {
		return nil, errors.New("command: core or handler missing")
	}
	spec := h.Spec()
	if !toolName.MatchString(spec.Name) {
		return nil, fmt.Errorf("command: invalid tool name %q (expected prefix.name)", spec.Name)
	}
	effects := h.Effects()
	if !effects.valid() {
		return nil, fmt.Errorf("command: %s: effects not declared", spec.Name)
	}
	schema, err := compileSchema(spec.Name, spec.InputSchema)
	if err != nil {
		return nil, fmt.Errorf("command: %s: %w", spec.Name, err)
	}
	prepare, _ := h.(Preparer)
	describe, _ := h.(Describer)
	targets, _ := h.(Targeter)
	return &Command{core: c, handler: h, prepare: prepare, describe: describe, targets: targets, spec: spec, effects: effects, schema: schema}, nil
}

// grants remembers the "for this session" approvals and the one-shot
// grants of a permissions.request answered "once" (ADR 0079), per
// conversation, per tool and per contamination state: an approval given
// while the conversation was sound never applies once it is contaminated.
type grants struct {
	mu  sync.Mutex
	set map[grantKey]struct{}
	// once are the one-shot grants, each used by the next call of its
	// tool, with the level and the constraints the user granted it under.
	once map[grantKey]onceGrant
}

// onceGrant is a permission request answered "once": the level asked for,
// inside its constraints (nil: none).
type onceGrant struct {
	level       ports.PermissionLevel
	constraints *ports.Constraints
}

// addOnce gives the next call of the tool the level asked for.
func (g *grants) addOnce(k grantKey, level ports.PermissionLevel, c *ports.Constraints) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.once == nil {
		g.once = make(map[grantKey]onceGrant)
	}
	g.once[k] = onceGrant{level: level, constraints: c}
}

// takeOnce uses the one-shot grant of k when covers accepts the
// constraints it was granted under (the call's targets inside them): it is
// gone afterwards. A call outside them neither uses nor consumes it.
func (g *grants) takeOnce(k grantKey, covers func(*ports.Constraints) bool) (onceGrant, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	o, ok := g.once[k]
	if !ok || !covers(o.constraints) {
		return onceGrant{}, false
	}
	delete(g.once, k)
	return o, true
}

type grantKey struct {
	conversation ports.ConversationID
	tool         string
	contaminated bool
}

func (g *grants) add(k grantKey) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.set == nil {
		g.set = make(map[grantKey]struct{})
	}
	g.set[k] = struct{}{}
}

func (g *grants) has(k grantKey) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	_, ok := g.set[k]
	return ok
}

// revoke forgets the approvals a conversation got while it was sound, once it
// is contaminated (ADR 0048). They no longer apply anyway, the key holding
// the contamination state: this only frees them.
func (g *grants) revoke(conv ports.ConversationID) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for k := range g.set {
		if k.conversation == conv && !k.contaminated {
			delete(g.set, k)
		}
	}
	for k := range g.once {
		if k.conversation == conv && !k.contaminated {
			delete(g.once, k)
		}
	}
}

// forget drops every approval of a conversation.
func (g *grants) forget(conv ports.ConversationID) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for k := range g.set {
		if k.conversation == conv {
			delete(g.set, k)
		}
	}
	for k := range g.once {
		if k.conversation == conv {
			delete(g.once, k)
		}
	}
}

func (g *grants) reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.set = nil
	g.once = nil
}
