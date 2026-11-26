package acceptance_test

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/easycraft/kleia/internal/adapters/agentfiles"
	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/agentprofile"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/modules/scratchpad"
	"github.com/easycraft/kleia/internal/modules/subagent"
	"github.com/easycraft/kleia/internal/ports"
)

// The seam of the sub-agents: the only place the steps reach the subagent
// module (E37-1 to E37-4), next to the scratchpad module it relies on
// (E36-1). Nothing else in the steps names these packages.
//
// E37-3 made delegation non-blocking: core.delegate starts a sub-agent and
// returns at once, core.subagent_wait reads its result, core.subagent_stop
// stops it. Every delegation scenario runs on these three tools. Until they
// exist, the two bodies below return a pending error and the scenarios fail
// on it; the implementation replaces those bodies, and only them, with the
// wiring of cmd/assistant:
//
//	subagentTools: the handlers of subagent.New(tools, models, usage, sink,
//	  maxParallel) — core.delegate, core.subagent_wait, core.subagent_stop —
//	  over one registry of running sub-agents; models satisfies the
//	  module-local Models through session.Models.
//	saveSubAgents: return svc.SaveSubAgents(wails.SubAgentsView{MaxParallel: n}).
//
// delegateDefaults must give the default rules of the three tools (all
// Automatic). The steps read the rest on the wire, as the frontend does:
// the callId of a pending validation, the subagent_ended event, the
// subAgents section of the settings view, the late state of a delegate call.

// delegateTool is the name of the delegate tool: the scenarios name it
// literally.
const delegateTool = subagent.Name

// subagents is the sub-agent module of a scenario: its tools, and what the
// interface reaches of it (E37-4: the user's cancel).
type subagents = *subagent.Handler

// newSubagents builds the module on the parent's tools, the offered models,
// the usage tracker (nil: the sub-agents' calls are neither priced nor
// recorded), the sink of their events (SubAgentEnded, SubAgentStep) and the
// number of sub-agents at once, read at each delegation.
func newSubagents(tools agent.Tools, models session.Models, usage session.Usage, sink agent.Sink, maxParallel func() int) subagents {
	return subagent.New(tools, models, usage, sink, maxParallel, nil)
}

// subagentHandlers are the module's tools: delegate, wait and stop.
func subagentHandlers(s subagents) []command.Handler { return s.Handlers() }

// subagentTools builds the module and returns its tools alone.
func subagentTools(tools agent.Tools, models session.Models, usage session.Usage, sink agent.Sink, maxParallel func() int) ([]command.Handler, error) {
	return subagentHandlers(newSubagents(tools, models, usage, sink, maxParallel)), nil
}

// E39-1 seam: the catalog of agents. The body below is the wiring of
// cmd/assistant on the catalog of the scenario:
//
//	spec.standard: the standard catalog embedded in the subagent module
//	  (research, review, summary), alone.
//	spec.profiles: each parsed with agentprofile.Parse and checked against
//	  the never list only (a tool the assistant lacks in the scenario stands
//	  for a module disabled since: it is left out at the delegation, not
//	  refused at load), behind a catalog with Agents() and Agent(name).
//
// then subagent.New(tools, models, usage, sink, maxParallel, catalog).

// catalogSpec is the catalog of agents of a scenario: Kleia's standard one,
// or the profiles the scenario writes, as Markdown with a YAML front matter.
type catalogSpec struct {
	standard bool
	profiles []string
	// switches are the user's switches of the agents (E39-2), read at each
	// call: name → enabled, only the ones that differ from the default (a
	// standard agent is on).
	switches func() map[string]bool
	// configDir is the configuration folder holding the user's agents
	// (E39-3), "<configDir>/agents/<name>.md"; empty: the scenario has none.
	configDir string
}

// newSubagentsWithCatalog builds the module as newSubagents does, with the
// catalog of agents the delegate tool starts by name.
func newSubagentsWithCatalog(tools agent.Tools, models session.Models, usage session.Usage, sink agent.Sink,
	maxParallel func() int, spec catalogSpec,
) (subagents, error) {
	var catalog subagent.Catalog
	if spec.standard {
		standard, err := subagent.Standard()
		if err != nil {
			return nil, err
		}
		catalog = standard
	} else {
		profiles := make([]agentprofile.Profile, 0, len(spec.profiles))
		for _, doc := range spec.profiles {
			p, err := agentprofile.Parse([]byte(doc))
			if err != nil {
				return nil, err
			}
			profiles = append(profiles, p)
		}
		custom, err := subagent.NewCatalog(profiles...)
		if err != nil {
			return nil, err
		}
		catalog = custom
	}
	if spec.configDir != "" {
		withUsers, err := userCatalog(catalog, spec.configDir)
		if err != nil {
			return nil, err
		}
		catalog = withUsers
	}
	return subagent.New(tools, models, usage, sink, maxParallel, switchedCatalog(catalog, spec.switches)), nil
}

// E39-2 seam: the switches of the agents. Until they exist, the bodies
// below leave every agent on and the Sub-agents section without its list
// of agents, and setAgentEnabled returns a pending error: the E39-2
// scenarios fail on their checks. The implementation replaces these three
// bodies, and only them, with the wiring of cmd/assistant:
//
//	switchedCatalog: the catalog over base that reads the switches at each
//	  call (ports.SubAgentSettings.Agents in cmd/assistant): Agents() lists
//	  only the agents turned on; Agent(name) tells an agent turned off
//	  (refused with subagent.agent_disabled {agent}, in Prepare and in Run)
//	  from an unknown one (subagent.unknown_agent). switches may be nil:
//	  every agent is on.
//	subAgentSettingsService: the settings service of cmd/assistant on the
//	  store, given the standard catalog, so that the Sub-agents view lists
//	  its agents (subAgents.agents: name, description, standard, enabled).
//	setAgentEnabled: return svc.SetSubAgentEnabled(name, enabled) (or the
//	  save of the Sub-agents section extended), saving through the settings
//	  write path: only the switches that differ from the default are
//	  written, a name outside the catalog already in the file is kept.

// switchedCatalog is the catalog of the delegate tool once the user's
// switches apply.
func switchedCatalog(base subagent.Catalog, switches func() map[string]bool) subagent.Catalog {
	return subagent.Switched(base, switches)
}

// subAgentSettingsService is the settings service the Sub-agents section
// calls, on a real settings file.
func subAgentSettingsService(store *yamlconfig.Store) *wails.SettingsService {
	standard, err := subagent.Standard()
	if err != nil {
		panic(err) // an embedded profile is invalid: a programming error
	}
	return wails.WithStandardAgents(wails.NewSettingsService(store, keychain{}, func(ports.Settings) {}, nil), standard)
}

// setAgentEnabled is the user's click on the switch of an agent in the
// Sub-agents section.
func setAgentEnabled(svc *wails.SettingsService, name string, enabled bool) error {
	return svc.SetSubAgentEnabled(name, enabled)
}

// E39-3 seam: the user's own agents. Until they exist, the five bodies
// below return errUserAgentsNotWired and the E39-3 scenarios fail on it;
// the implementation replaces these bodies, and only them, with the wiring
// of cmd/assistant:
//
//	userCatalog: the catalog of the delegate tool over base (the standard
//	  one) and the valid agents of the store (ports.AgentStore, adapter in
//	  internal/adapters, on "<configDir>/agents"), read at each listing or
//	  re-read on change: standard agents first, then the user's. A file
//	  checked on load (format, name = file name, never list) and refused is
//	  left out, never offered to the model.
//	userAgentSettingsService: subAgentSettingsService's service also given
//	  the store and the tools the assistant has now (tools, read at each
//	  call), so that the Sub-agents view lists the user's agents after the
//	  standard ones (subAgents.agents: name, description, standard false,
//	  enabled, tools, model, prompt; a file in error: name = the file name
//	  without ".md", error = {code, params}) and the tools an agent may get
//	  (subAgents.tools: name, description — the tools now minus the never
//	  list), and SetSubAgentEnabled accepts a user agent's name.
//	createUserAgent: return svc.CreateSubAgent(<the draft as the binding's
//	  profile view>).
//	updateUserAgent: return svc.UpdateSubAgent(name, <profile view>).
//	deleteUserAgent: return svc.DeleteSubAgent(name), which also removes
//	  subagents.agents.<name> from the configuration file.
//
// On save, unknown_tool is checked against tools; collisions (standard
// agents included) are agent_profile.duplicate_name {name}. Files 0600,
// folder 0700, written atomically.

// errUserAgentsNotWired: the user's agents do not exist yet.
var errUserAgentsNotWired = errors.New("pending E39-3: ports.AgentStore and wails.SettingsService.CreateSubAgent/UpdateSubAgent/DeleteSubAgent do not exist")

// agentDraft is an agent as the user fills the editor of Settings ›
// Sub-agents: an empty model is the conversation's.
type agentDraft struct {
	Name        string
	Description string
	Tools       []string
	Model       string
	Prompt      string
}

// userCatalog is the catalog of the delegate tool once the user's agents
// of the configuration folder join base.
func userCatalog(base subagent.Catalog, configDir string) (subagent.Catalog, error) {
	return subagent.WithUserAgents(base, agentfiles.New(filepath.Join(configDir, agentfiles.FolderName), subagent.Forbidden())), nil
}

// userAgentSettingsService is the settings service the Sub-agents section
// calls, on a real settings file and the user's agents of its
// configuration folder, given the tools the assistant has now.
func userAgentSettingsService(store *yamlconfig.Store, configDir string, tools func() []ports.ToolSpec) (*wails.SettingsService, error) {
	agents := agentfiles.New(filepath.Join(configDir, agentfiles.FolderName), subagent.Forbidden())
	return wails.WithUserAgents(subAgentSettingsService(store), agents, tools, subagent.Forbidden()), nil
}

// profileView is the draft as the binding's profile.
func profileView(d agentDraft) wails.AgentProfileView {
	return wails.AgentProfileView{Name: d.Name, Description: d.Description, Tools: d.Tools, Model: d.Model, Prompt: d.Prompt}
}

// createUserAgent is the user's Save of a new agent in the editor.
func createUserAgent(svc *wails.SettingsService, d agentDraft) error {
	return svc.CreateSubAgent(profileView(d))
}

// updateUserAgent is the user's Save of an agent edited in the editor,
// renamed or not.
func updateUserAgent(svc *wails.SettingsService, name string, d agentDraft) error {
	return svc.UpdateSubAgent(name, profileView(d))
}

// deleteUserAgent is the user's confirmed Delete of one of their agents.
func deleteUserAgent(svc *wails.SettingsService, name string) error { return svc.DeleteSubAgent(name) }

// readAgentFile reads a user's agent file as the format of a profile.
func readAgentFile(content []byte) (agentDraft, error) {
	p, err := agentprofile.Parse(content)
	if err != nil {
		return agentDraft{}, err
	}
	return agentDraft{Name: p.Name, Description: p.Description, Tools: p.Tools, Model: p.Model, Prompt: p.Prompt}, nil
}

// E39-4 seam: an agent written with a model's help. Until the draft
// exists, draftSubAgent returns errAgentDraftNotWired and the E39-4
// scenarios fail on it; the implementation replaces these two bodies, and
// only them, with the wiring of cmd/assistant:
//
//	draftingSettingsService: userAgentSettingsService's service also given
//	  the drafter: one call to the default model of models
//	  (models.Default(); none → model.not_configured), with no tool, a fixed
//	  system prompt, the user's description as the user message, the tools
//	  of tools minus subagent.Forbidden() (name + description) and the
//	  models of models.Available(); priced and recorded through usage
//	  (Price + Record) with an empty ConversationID.
//	draftSubAgent: return svc.DraftSubAgent(ctx, description), as the
//	  binding's profile view (wails.AgentProfileView), read back as a
//	  draft: the answer parsed strictly (else subagent.draft_failed), the
//	  tools kept only if the assistant has them and a sub-agent may get
//	  them, a model not offered dropped (""), the name slugified to the
//	  profile pattern, fields cut to the profile limits; a blank
//	  description is command.invalid_arguments before any model call.
//	  Nothing is written to the agents folder.

// errAgentDraftNotWired: the draft of an agent does not exist yet.
var errAgentDraftNotWired = errors.New("pending E39-4: wails.SettingsService.DraftSubAgent and its drafter do not exist")

// draftingSettingsService is the settings service the editor of a new
// agent calls, given the offered models (the default one drafts) and the
// usage tracker that prices and records the drafting call.
func draftingSettingsService(store *yamlconfig.Store, configDir string, tools func() []ports.ToolSpec,
	models session.Models, usage session.Usage,
) (*wails.SettingsService, error) {
	svc, err := userAgentSettingsService(store, configDir, tools)
	if err != nil {
		return nil, err
	}
	return wails.WithAgentDrafter(svc, subagent.NewDrafter(models, usage, tools)), nil
}

// draftSubAgent is the user's Draft in "Write with help": the profile the
// editor is filled with, unsaved.
func draftSubAgent(ctx context.Context, svc *wails.SettingsService, description string) (agentDraft, error) {
	v, err := svc.DraftSubAgent(ctx, description)
	if err != nil {
		return agentDraft{}, err //nolint:wrapcheck // the binding's coded refusal
	}
	return agentDraft{Name: v.Name, Description: v.Description, Tools: v.Tools, Model: v.Model, Prompt: v.Prompt}, nil
}

// E37-4 seam: the user cancels one sub-agent from its delegate block. Until
// the cancel exists, the body below returns a pending error and the cancel
// scenarios fail on it; the implementation replaces it, and only it, with
// the wiring of cmd/assistant:
//
//	return wails.NewChatService(sessions, store, nil, nil, settings,
//	  wails.WithSubAgents(s)).CancelSubAgent(string(conv), callID), nil
//
// (subagent.Handler.Cancel(conv, callID) bool behind the wails SubAgents
// interface). The steps read the rest on the wire: the subagent_step
// events, the model in the delegate call's data.

// cancelSubAgent is the user's click on Cancel in the delegate block of a
// call, through the chat service as the frontend calls it: true when a
// running sub-agent was cancelled.
func cancelSubAgent(sessions *session.Manager, store ports.ConversationStore, settings func() ports.Settings, s subagents,
	conv ports.ConversationID, callID string,
) (bool, error) {
	return wails.NewChatService(sessions, store, nil, nil, settings, wails.WithSubAgents(s)).CancelSubAgent(string(conv), callID), nil
}

// errSubAgentSettingsNotWired: the Sub-agents section is not saved yet.
var errSubAgentSettingsNotWired = errors.New("pending E37-3: wails.SettingsService.SaveSubAgents does not exist")

// saveSubAgents saves the number of sub-agents at once through the
// settings service, as the Sub-agents section does.
func saveSubAgents(svc *wails.SettingsService, n int) error {
	return svc.SaveSubAgents(wails.SubAgentsView{MaxParallel: n}) //nolint:wrapcheck // the service's own coded error
}

// delegateDefaults are the default rules of the delegate tool.
func delegateDefaults() []ports.PermissionRule { return subagent.Defaults() }

// scratchpadTools are scratchpad.read and scratchpad.write on the
// conversation store, with their default rules.
func scratchpadTools(store *memstore.Store, now func() time.Time) ([]command.Handler, []ports.PermissionRule, error) {
	return scratchpad.Handlers(scratchpad.Deps{Store: store, Now: now}), scratchpad.Defaults(), nil
}

// scratchpadOf is the content of a conversation's scratchpad in the store.
func scratchpadOf(ctx context.Context, store *memstore.Store, id ports.ConversationID) (string, error) {
	p, err := store.Scratchpad(ctx, id)
	return p.Content, err
}
