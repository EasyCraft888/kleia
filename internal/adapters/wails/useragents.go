package wails

import (
	"context"
	"maps"
	"slices"

	"github.com/easycraft/kleia/internal/domain/agentprofile"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// AgentProfileView is a user's agent as the editor of Settings ›
// Sub-agents saves it (E39-3): an empty model is the conversation's.
type AgentProfileView struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tools       []string `json:"tools"`
	Model       string   `json:"model"`
	Prompt      string   `json:"prompt"`
}

// userAgents are what the settings need of the user's own agents.
type userAgents struct {
	store ports.AgentStore
	// tools are the tools the assistant has now, read at each call.
	tools func() []ports.ToolSpec
	// forbidden are the tools a sub-agent never gets.
	forbidden []string
}

// WithUserAgents lets the Sub-agents section list, create, edit, delete
// and switch the user's own agents of store (E39-3), checked on save
// against the tools the assistant has now (read at each call) and the
// tools a sub-agent never gets. A function, not a method: Wails would bind
// a method.
func WithUserAgents(s *SettingsService, store ports.AgentStore, tools func() []ports.ToolSpec, forbidden []string) *SettingsService {
	s.users = &userAgents{store: store, tools: tools, forbidden: slices.Clone(forbidden)}
	return s
}

// entries are the user's agent files now; none when they cannot be read.
func (s *SettingsService) entries() []ports.AgentEntry {
	if s.users == nil {
		return nil
	}
	entries, err := s.users.store.List(context.Background())
	if err != nil {
		_ = Classify(err) // logged
		return nil
	}
	return entries
}

// userAgentsView adds the user's agents after the standard ones, and the
// tools one may get. A file named as a standard agent is in error: the
// standard agent wins.
func (s *SettingsService) userAgentsView(v *SubAgentsView, cur ports.SubAgentSettings) {
	if s.users == nil {
		return
	}
	for _, e := range s.entries() {
		on, set := cur.Agents[e.Name]
		a := AgentView{Name: e.Name, Enabled: on || !set}
		err := e.Err
		if err == nil && s.isStandard(e.Profile.Name) {
			err = errcode.New(errcode.AgentProfileDuplicateName, "name", e.Profile.Name)
		}
		if err != nil {
			a.Error = payload(err)
		} else {
			p := e.Profile
			a.Description, a.Tools, a.Model, a.Prompt = p.Description, slices.Clone(p.Tools), p.Model, p.Prompt
		}
		v.Agents = append(v.Agents, a)
	}
	for _, t := range s.users.tools() {
		if !slices.Contains(s.users.forbidden, t.Name) {
			v.Tools = append(v.Tools, ToolView{Name: t.Name, Description: t.Description})
		}
	}
}

// isUserAgent: name is the file name of one of the user's agents.
func (s *SettingsService) isUserAgent(name string) bool {
	return slices.ContainsFunc(s.entries(), func(e ports.AgentEntry) bool { return e.Name == name })
}

// checked is the profile of v once checked on save: its tools are among
// the assistant's now and never a forbidden one, its name is not a
// standard agent's.
func (s *SettingsService) checked(v AgentProfileView) (agentprofile.Profile, error) {
	if s.users == nil {
		return agentprofile.Profile{}, fail(errcode.New(errcode.AgentProfileNotFound, "name", v.Name))
	}
	p := agentprofile.Profile{Name: v.Name, Description: v.Description, Tools: slices.Clone(v.Tools), Model: v.Model, Prompt: v.Prompt}
	tools := s.users.tools()
	known := func(name string) bool {
		return slices.ContainsFunc(tools, func(t ports.ToolSpec) bool { return t.Name == name })
	}
	if err := agentprofile.Validate(p, known, s.users.forbidden); err != nil {
		return p, err //nolint:wrapcheck // already coded
	}
	if s.isStandard(p.Name) {
		return p, fail(errcode.New(errcode.AgentProfileDuplicateName, "name", p.Name))
	}
	return p, nil
}

// CreateSubAgent saves a new agent of the user's; it is on, from the next
// message. A refusal carries its code: agent_profile.duplicate_name, the
// codes of the format, unknown_tool for a tool the assistant lacks now.
func (s *SettingsService) CreateSubAgent(v AgentProfileView) error {
	p, err := s.checked(v)
	if err != nil {
		return fail(err)
	}
	return fail(s.users.store.Create(context.Background(), p))
}

// UpdateSubAgent replaces the user's agent of the file name, a file in
// error included; a new name must be free, and the agent's switch follows
// it.
func (s *SettingsService) UpdateSubAgent(name string, v AgentProfileView) error {
	p, err := s.checked(v)
	if err != nil {
		return fail(err)
	}
	if err := s.users.store.Update(context.Background(), name, p); err != nil {
		return fail(err)
	}
	if p.Name == name {
		return nil
	}
	return s.moveSwitch(name, p.Name, true)
}

// DeleteSubAgent removes the user's agent of the file name, and its
// switch.
func (s *SettingsService) DeleteSubAgent(name string) error {
	if s.users == nil {
		return fail(errcode.New(errcode.AgentProfileNotFound, "name", name))
	}
	if err := s.users.store.Delete(context.Background(), name); err != nil {
		return fail(err)
	}
	return s.moveSwitch(name, "", false)
}

// moveSwitch moves the switch of from to to (keep), or drops it; nothing
// is saved when from has none.
func (s *SettingsService) moveSwitch(from, to string, keep bool) error {
	settings := s.store.Current()
	on, set := settings.SubAgents.Agents[from]
	if !set {
		return nil
	}
	agents := maps.Clone(settings.SubAgents.Agents)
	delete(agents, from)
	if keep {
		agents[to] = on
	}
	if len(agents) == 0 {
		agents = nil
	}
	settings.SubAgents.Agents = agents
	return s.save(settings)
}

// AgentDrafter writes the draft of a user's agent from its description
// (E39-4, subagent.Drafter).
type AgentDrafter interface {
	Draft(ctx context.Context, description string) (agentprofile.Profile, error)
}

// WithAgentDrafter lets the editor of a new agent draft it with a model's
// help (E39-4). A function, not a method: Wails would bind a method.
func WithAgentDrafter(s *SettingsService, d AgentDrafter) *SettingsService {
	s.drafter = d
	return s
}

// DraftSubAgent is "Write with help" in the editor of a new agent: the
// draft of the agent described, cleaned but not saved nor validated — the
// user saves it with CreateSubAgent. A refusal carries its code:
// command.invalid_arguments for a blank description, model.not_configured,
// subagent.draft_failed for an answer that is not an agent.
func (s *SettingsService) DraftSubAgent(ctx context.Context, description string) (AgentProfileView, error) {
	if s.drafter == nil {
		return AgentProfileView{}, fail(errcode.New(errcode.ModelNotConfigured))
	}
	p, err := s.drafter.Draft(ctx, description)
	if err != nil {
		return AgentProfileView{}, fail(err)
	}
	tools := slices.Clone(p.Tools)
	if tools == nil {
		tools = []string{}
	}
	return AgentProfileView{Name: p.Name, Description: p.Description, Tools: tools, Model: p.Model, Prompt: p.Prompt}, nil
}
