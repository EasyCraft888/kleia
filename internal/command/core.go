package command

import (
	"errors"
	"fmt"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

// DefaultTimeout is the maximum execution time of a tool, if Deps sets none.
const DefaultTimeout = 60 * time.Second

// toolName: at least a prefix (module or plugin) and a name, in lowercase.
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
}

// Core builds the Commands and carries their shared state: the current policy
// and the "for this session" approvals. It is the only constructor of
// Command.
type Core struct {
	policy    atomic.Pointer[policy.Policy]
	approver  ports.Approver
	journal   ports.Journal
	timeout   time.Duration
	debug     bool
	incognito ports.Incognito
	grants    grants
}

// NewCore creates the core.
func NewCore(d Deps) (*Core, error) {
	if d.Approver == nil || d.Journal == nil {
		return nil, errors.New("command: Approver and Journal are required")
	}
	c := &Core{approver: d.Approver, journal: d.Journal, timeout: d.Timeout, debug: d.Debug, incognito: d.Incognito}
	if c.timeout <= 0 {
		c.timeout = DefaultTimeout
	}
	c.policy.Store(d.Policy)
	return c, nil
}

// SetPolicy replaces the policy, after the user changed the settings. The
// "for this session" approvals are forgotten.
func (c *Core) SetPolicy(p *policy.Policy) {
	c.policy.Store(p)
	c.grants.reset()
}

// Policy returns the current policy.
func (c *Core) Policy() *policy.Policy {
	return c.policy.Load()
}

// Wrap checks a handler's declaration and wraps it in a Command. The
// specification, the effects and the schema are read once, here.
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
	return &Command{core: c, handler: h, prepare: prepare, spec: spec, effects: effects, schema: schema}, nil
}

// grants remembers the "for this session" approvals, per conversation and per
// tool. They never apply in a contaminated conversation.
type grants struct {
	mu  sync.Mutex
	set map[grantKey]struct{}
}

type grantKey struct {
	conversation ports.ConversationID
	tool         string
}

func (g *grants) add(conv ports.ConversationID, tool string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.set == nil {
		g.set = make(map[grantKey]struct{})
	}
	g.set[grantKey{conv, tool}] = struct{}{}
}

func (g *grants) has(conv ports.ConversationID, tool string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	_, ok := g.set[grantKey{conv, tool}]
	return ok
}

func (g *grants) reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.set = nil
}
