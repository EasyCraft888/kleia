package acceptance_test

import (
	"context"
	"errors"
	"time"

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
