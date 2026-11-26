package subagent

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"slices"

	"github.com/easycraft/kleia/internal/domain/agentprofile"
)

// Catalog is the catalog of agents core.delegate starts by name (E39-1,
// ADR 0061), read at each tool listing and each delegation: what the
// assistant can start may change between two calls.
type Catalog interface {
	// Agents are the agents of the catalog, in the order they are shown.
	Agents() []agentprofile.Profile
	// Agent is the agent of that name, if the catalog holds one.
	Agent(name string) (agentprofile.Profile, bool)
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
func (c *Profiles) Agent(name string) (agentprofile.Profile, bool) {
	for _, p := range c.list {
		if p.Name == name {
			return p, true
		}
	}
	return agentprofile.Profile{}, false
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
