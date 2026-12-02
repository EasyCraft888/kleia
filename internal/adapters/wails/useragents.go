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
func WithUserAgents(service *SettingsService, store ports.AgentStore, tools func() []ports.ToolSpec, forbidden []string) *SettingsService {
	service.users = &userAgents{store: store, tools: tools, forbidden: slices.Clone(forbidden)}
	return service
}

// entries are the user's agent files now; none when they cannot be read.
func (service *SettingsService) entries() []ports.AgentEntry {
	if service.users == nil {
		return nil
	}
	entries, err := service.users.store.List(context.Background())
	if err != nil {
		_ = Classify(err) // logged
		return nil
	}
	return entries
}

// userAgentsView adds the user's agents after the standard ones, and the
// tools one may get. A file named as a standard agent is in error: the
// standard agent wins.
func (service *SettingsService) userAgentsView(view *SubAgentsView, current ports.SubAgentSettings) {
	if service.users == nil {
		return
	}
	for _, entry := range service.entries() {
		on, set := current.Agents[entry.Name]
		agent := AgentView{Name: entry.Name, Enabled: on || !set}
		err := entry.Err
		if err == nil && service.isStandard(entry.Profile.Name) {
			err = errcode.New(errcode.AgentProfileDuplicateName, "name", entry.Profile.Name)
		}
		if err != nil {
			agent.Error = payload(err)
		} else {
			profile := entry.Profile
			agent.Description, agent.Tools, agent.Model, agent.Prompt = profile.Description, slices.Clone(profile.Tools), profile.Model, profile.Prompt
		}
		view.Agents = append(view.Agents, agent)
	}
	for _, spec := range service.users.tools() {
		if !slices.Contains(service.users.forbidden, spec.Name) {
			view.Tools = append(view.Tools, ToolView{Name: spec.Name, Description: spec.Description})
		}
	}
}

// isUserAgent: name is the file name of one of the user's agents.
func (service *SettingsService) isUserAgent(name string) bool {
	return slices.ContainsFunc(service.entries(), func(entry ports.AgentEntry) bool { return entry.Name == name })
}

// checked is the profile of view once checked on save: its tools are among
// the assistant's now and never a forbidden one, its name is not a
// standard agent's.
func (service *SettingsService) checked(view AgentProfileView) (agentprofile.Profile, error) {
	if service.users == nil {
		return agentprofile.Profile{}, fail(errcode.New(errcode.AgentProfileNotFound, "name", view.Name))
	}
	profile := agentprofile.Profile{Name: view.Name, Description: view.Description, Tools: slices.Clone(view.Tools), Model: view.Model, Prompt: view.Prompt}
	tools := service.users.tools()
	known := func(name string) bool {
		return slices.ContainsFunc(tools, func(spec ports.ToolSpec) bool { return spec.Name == name })
	}
	if err := agentprofile.Validate(profile, known, service.users.forbidden); err != nil {
		return profile, err //nolint:wrapcheck // already coded
	}
	if service.isStandard(profile.Name) {
		return profile, fail(errcode.New(errcode.AgentProfileDuplicateName, "name", profile.Name))
	}
	return profile, nil
}

// CreateSubAgent saves a new agent of the user's; it is on, from the next
// message. A refusal carries its code: agent_profile.duplicate_name, the
// codes of the format, unknown_tool for a tool the assistant lacks now.
func (service *SettingsService) CreateSubAgent(view AgentProfileView) error {
	profile, err := service.checked(view)
	if err != nil {
		return fail(err)
	}
	return fail(service.users.store.Create(context.Background(), profile))
}

// UpdateSubAgent replaces the user's agent of the file name, a file in
// error included; a new name must be free, and the agent's switch follows
// it.
func (service *SettingsService) UpdateSubAgent(name string, view AgentProfileView) error {
	profile, err := service.checked(view)
	if err != nil {
		return fail(err)
	}
	if err := service.users.store.Update(context.Background(), name, profile); err != nil {
		return fail(err)
	}
	if profile.Name == name {
		return nil
	}
	return service.moveSwitch(name, profile.Name, true)
}

// DeleteSubAgent removes the user's agent of the file name, and its
// switch.
func (service *SettingsService) DeleteSubAgent(name string) error {
	if service.users == nil {
		return fail(errcode.New(errcode.AgentProfileNotFound, "name", name))
	}
	if err := service.users.store.Delete(context.Background(), name); err != nil {
		return fail(err)
	}
	return service.moveSwitch(name, "", false)
}

// moveSwitch moves the switch of from to to (keep), or drops it; nothing
// is saved when from has none.
func (service *SettingsService) moveSwitch(from, to string, keep bool) error {
	settings := service.store.Current()
	enabled, set := settings.SubAgents.Agents[from]
	if !set {
		return nil
	}
	agents := maps.Clone(settings.SubAgents.Agents)
	delete(agents, from)
	if keep {
		agents[to] = enabled
	}
	if len(agents) == 0 {
		agents = nil
	}
	settings.SubAgents.Agents = agents
	return service.save(settings)
}

// AgentDrafter writes the draft of a user's agent from its description
// (E39-4, subagent.Drafter).
type AgentDrafter interface {
	Draft(ctx context.Context, description string) (agentprofile.Profile, error)
}

// WithAgentDrafter lets the editor of a new agent draft it with a model's
// help (E39-4). A function, not a method: Wails would bind a method.
func WithAgentDrafter(service *SettingsService, drafter AgentDrafter) *SettingsService {
	service.drafter = drafter
	return service
}

// DraftSubAgent is "Write with help" in the editor of a new agent: the
// draft of the agent described, cleaned but not saved nor validated — the
// user saves it with CreateSubAgent. A refusal carries its code:
// command.invalid_arguments for a blank description, model.not_configured,
// subagent.draft_failed for an answer that is not an agent.
func (service *SettingsService) DraftSubAgent(ctx context.Context, description string) (AgentProfileView, error) {
	if service.drafter == nil {
		return AgentProfileView{}, fail(errcode.New(errcode.ModelNotConfigured))
	}
	profile, err := service.drafter.Draft(ctx, description)
	if err != nil {
		return AgentProfileView{}, fail(err)
	}
	tools := slices.Clone(profile.Tools)
	if tools == nil {
		tools = []string{}
	}
	return AgentProfileView{Name: profile.Name, Description: profile.Description, Tools: tools, Model: profile.Model, Prompt: profile.Prompt}, nil
}
