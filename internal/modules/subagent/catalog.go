package subagent

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"slices"

	"github.com/easycraft/kleia/internal/domain/agentprofile"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Catalog is the catalog of agents core.delegate starts by name (E39-1,
// ADR 0061), read at each tool listing and each delegation: what the
// assistant can start may change between two calls (the user's switches,
// E39-2).
type Catalog interface {
	// Agents are the agents that can be started, in the order they are
	// shown.
	Agents() []agentprofile.Profile
	// Agent is the agent of that name; the error carries why it cannot be
	// started: errcode.SubagentUnknownAgent outside the catalog,
	// errcode.SubagentAgentDisabled turned off by the user.
	Agent(name string) (agentprofile.Profile, error)
}

// Profiles is a fixed catalog of agents.
type Profiles struct {
	list []agentprofile.Profile
}

// NewCatalog holds the profiles, in their order, once each is checked
// against the tools a sub-agent never gets: whether its tools exist is
// known only at the delegation, a disabled module dropping its tools.
// Two profiles of the same name are refused.
func NewCatalog(profiles ...agentprofile.Profile) (*Profiles, error) {
	seen := map[string]bool{}
	for _, p := range profiles {
		if err := agentprofile.Validate(p, nil, never); err != nil {
			return nil, fmt.Errorf("catalog: %w", err)
		}
		if seen[p.Name] {
			return nil, fmt.Errorf("catalog: the agent %s is listed twice", p.Name)
		}
		seen[p.Name] = true
	}
	return &Profiles{list: slices.Clone(profiles)}, nil
}

// Agents implements Catalog.
func (c *Profiles) Agents() []agentprofile.Profile { return slices.Clone(c.list) }

// Agent implements Catalog.
func (c *Profiles) Agent(name string) (agentprofile.Profile, error) {
	for _, p := range c.list {
		if p.Name == name {
			return p, nil
		}
	}
	return agentprofile.Profile{}, unknownAgent(name)
}

// unknownAgent refuses an agent outside the catalog.
func unknownAgent(name string) error {
	return fmt.Errorf("%w: no agent %s in the catalog", errcode.New(errcode.SubagentUnknownAgent, "agent", name), name)
}

// Forbidden are the tools a sub-agent never gets, which no agent profile
// may list (ADR 0061).
func Forbidden() []string { return slices.Clone(never) }

// UserAgents lists the user's agent files (ports.AgentStore).
type UserAgents interface {
	List(ctx context.Context) ([]ports.AgentEntry, error)
}

// withUsers is a catalog once the user's agents join it (E39-3).
type withUsers struct {
	base  Catalog
	users UserAgents
}

// WithUserAgents is the catalog of base followed by the user's valid
// agents, read from users at each call so that a file changed outside the
// application counts from the next message. A file in error is never
// listed, nor one named as an agent of base: base wins. users failing to
// list leaves base alone.
func WithUserAgents(base Catalog, users UserAgents) Catalog {
	return withUsers{base: base, users: users}
}

// valid are the user's agents that can be started, by name.
func (c withUsers) valid(taken []agentprofile.Profile) []agentprofile.Profile {
	entries, err := c.users.List(context.Background())
	if err != nil {
		slog.Warn("user agents", "err", err)
		return nil
	}
	var out []agentprofile.Profile
	for _, e := range entries {
		if e.Err != nil || slices.ContainsFunc(taken, func(p agentprofile.Profile) bool { return p.Name == e.Profile.Name }) {
			continue
		}
		out = append(out, e.Profile)
	}
	return out
}

// Agents implements Catalog.
func (c withUsers) Agents() []agentprofile.Profile {
	base := c.base.Agents()
	return append(base, c.valid(base)...)
}

// Agent implements Catalog.
func (c withUsers) Agent(name string) (agentprofile.Profile, error) {
	p, err := c.base.Agent(name)
	if err == nil {
		return p, nil
	}
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SubagentUnknownAgent {
		return p, fmt.Errorf("catalog: %w", err)
	}
	for _, u := range c.valid(c.base.Agents()) {
		if u.Name == name {
			return u, nil
		}
	}
	return agentprofile.Profile{}, unknownAgent(name)
}

// switched is a catalog once the user's switches apply (E39-2).
type switched struct {
	base     Catalog
	switches func() map[string]bool
}

// Switched is the catalog of base once the user's switches apply, read at
// each call (name → enabled; an agent absent is on): only the agents
// turned on are listed, and one turned off is refused with
// errcode.SubagentAgentDisabled. switches may be nil: every agent is on.
func Switched(base Catalog, switches func() map[string]bool) Catalog {
	return switched{base: base, switches: switches}
}

// off are the agents turned off now.
func (c switched) off() map[string]bool {
	off := map[string]bool{}
	if c.switches == nil {
		return off
	}
	for name, on := range c.switches() {
		if !on {
			off[name] = true
		}
	}
	return off
}

// Agents implements Catalog.
func (c switched) Agents() []agentprofile.Profile {
	off := c.off()
	return slices.DeleteFunc(c.base.Agents(), func(p agentprofile.Profile) bool { return off[p.Name] })
}

// Agent implements Catalog.
func (c switched) Agent(name string) (agentprofile.Profile, error) {
	p, err := c.base.Agent(name)
	if err != nil {
		return p, fmt.Errorf("catalog: %w", err)
	}
	if c.off()[name] {
		return agentprofile.Profile{}, fmt.Errorf("%w: the agent %s is turned off",
			errcode.New(errcode.SubagentAgentDisabled, "agent", name), name)
	}
	return p, nil
}

// standardAgents are the agents Kleia ships, one profile per file.
//
//go:embed agents/*.md
var standardAgents embed.FS

// Standard is the catalog of the agents Kleia ships (research, review,
// summary), in the order of their files. An error is a programming error:
// an embedded profile is invalid.
func Standard() (*Profiles, error) {
	files, err := fs.Glob(standardAgents, "agents/*.md")
	if err != nil {
		return nil, fmt.Errorf("standard agents: %w", err)
	}
	slices.Sort(files)
	profiles := make([]agentprofile.Profile, 0, len(files))
	for _, f := range files {
		content, err := standardAgents.ReadFile(f)
		if err != nil {
			return nil, fmt.Errorf("standard agents: %w", err)
		}
		p, err := agentprofile.Parse(content)
		if err != nil {
			return nil, fmt.Errorf("standard agent %s: %w", f, err)
		}
		if want := path.Base(f[:len(f)-len(".md")]); p.Name != want {
			return nil, fmt.Errorf("standard agent %s is named %s", f, p.Name)
		}
		profiles = append(profiles, p)
	}
	return NewCatalog(profiles...)
}
