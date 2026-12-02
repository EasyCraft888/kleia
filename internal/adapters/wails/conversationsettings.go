package wails

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// ConversationSettingsView is what the user set for one conversation
// (ADR 0069).
type ConversationSettingsView struct {
	Permissions []PermissionView `json:"permissions"`
	// ContaminatedGrants are the tools that run without asking in this
	// conversation, even once contaminated (ADR 0079), apart from the
	// rules.
	ContaminatedGrants []GrantView `json:"contaminatedGrants"`
	Instructions       string      `json:"instructions"`
	// Custom: the conversation has settings of its own; false for one
	// created before E26, which follows the user's current rules (shown in
	// Permissions).
	Custom bool `json:"custom"`
	// Scope is the id of the search scope the conversation chose, "" for
	// the default one. The scopes a conversation may choose are in
	// Scopes.
	Scope string `json:"scope"`
	// ScopeMissing: the chosen scope no longer exists (deleted since), the
	// default scope applies instead.
	ScopeMissing bool `json:"scopeMissing"`
	// ScopeFromProject: the conversation is in a project, whose scope
	// applies (E30-4): Scope and ScopeMissing are the project's, and the
	// conversation does not choose its own.
	ScopeFromProject bool `json:"scopeFromProject"`
}

// ConversationSettingsDeps are the dependencies of the service.
type ConversationSettingsDeps struct {
	// Store keeps the settings of each conversation (the history switch).
	Store ports.ConversationSettingsStore
	// Ceiling is the user's current policy, the built-in defaults included:
	// no conversation rule may be looser.
	Ceiling func() *policy.Policy
	// Tools are the names of the registered tools, forbidden ones included.
	Tools func() []string
	// Defaults are the rules the user wrote, copied by "reset to my
	// defaults".
	Defaults func() []ports.PermissionRule
	// Forget forgets the session approvals of a conversation.
	Forget func(ports.ConversationID)
	// Grantable tells the tools a dedicated grant of contaminated
	// conversations may name: registered, not once-only, not forbidden by
	// the user's rules (ADR 0079). Nil: any tool.
	Grantable func(tool string) bool
	// Knowledge returns the current search settings: the named scopes a
	// conversation may choose.
	Knowledge func() ports.KnowledgeSettings
	// Accounts are the ids of the configured email accounts, offered as
	// account constraints (ADR 0079); nil: none.
	Accounts func() []string
	// PickFolder opens the native folder picker, for a folder constraint:
	// "" when the user cancels; nil: no picker.
	PickFolder func() (string, error)
	// Kinds are the kinds of constraints each registered tool declares
	// (ADR 0079); nil: none offered, none checked.
	Kinds ToolKinds
	// Projects tells the project of a conversation, whose rules are part
	// of its ceiling (ADR 0082); nil: no projects.
	Projects SettingsProjects
}

// ConversationSettingsService lets the user read and change the settings
// of one conversation. It is a user action only: no tool reaches it, and
// the model never reads nor changes these settings (ADR 0069). A change
// keeps the fields it does not touch.
type ConversationSettingsService struct {
	dependencies ConversationSettingsDeps
	mu           sync.Mutex // one read-modify-write at a time
}

// NewConversationSettingsService creates the service.
func NewConversationSettingsService(dependencies ConversationSettingsDeps) *ConversationSettingsService {
	return &ConversationSettingsService{dependencies: dependencies}
}

// Get returns the conversation's settings.
func (service *ConversationSettingsService) Get(ctx context.Context, id string) (ConversationSettingsView, error) {
	set, found, err := service.dependencies.Store.ConversationSettings(ctx, ports.ConversationID(id))
	if err != nil {
		return ConversationSettingsView{}, fail(err)
	}
	view := ConversationSettingsView{
		Permissions: []PermissionView{}, ContaminatedGrants: grantViews(set.ContaminatedGrants),
		Instructions: set.Instructions, Custom: found, Scope: set.Scope,
	}
	if err := service.projectScope(ctx, ports.ConversationID(id), &view); err != nil {
		return ConversationSettingsView{}, err
	}
	if view.Scope != "" && service.dependencies.Knowledge != nil {
		_, view.ScopeMissing = scope.ForConversation(service.dependencies.Knowledge(), view.Scope)
	}
	for _, rule := range set.Permissions {
		view.Permissions = append(view.Permissions, permissionView(rule))
	}
	return view, nil
}

// SetPermissions replaces the conversation's rules. A rule that would make
// a registered tool looser than the user's rules is refused with
// settings.above_ceiling {pattern, tool}; an invalid one with
// settings.invalid_pattern. The conversation's session approvals are
// forgotten.
func (service *ConversationSettingsService) SetPermissions(ctx context.Context, id string, rules []PermissionView) error {
	out := permissionRules(rules)
	return service.setPermissions(ctx, ports.ConversationID(id), func(set *ports.ConversationSettings, ceiling *policy.Policy) ([]ports.PermissionRule, error) {
		if err := policy.CheckWithin(ceiling, out, service.dependencies.Tools()); err != nil {
			return nil, err //nolint:wrapcheck // a coded error, wrapped by fail
		}
		if err := checkKinds(out, set.Permissions, service.kinds()); err != nil {
			return nil, err
		}
		return out, nil
	})
}

// ResetPermissions replaces the conversation's rules by a copy of the rules
// the user wrote now ("reset to my defaults"). The conversation's session
// approvals are forgotten.
func (service *ConversationSettingsService) ResetPermissions(ctx context.Context, id string) error {
	return service.setPermissions(ctx, ports.ConversationID(id), func(_ *ports.ConversationSettings, ceiling *policy.Policy) ([]ports.PermissionRule, error) {
		// In a project, the copy is clamped under its ceiling (ADR 0082).
		rules, _ := policy.Clamp(ceiling, service.dependencies.Defaults(), service.dependencies.Tools())
		return rules, nil
	})
}

// SetContaminatedGrants replaces the dedicated grants the conversation
// holds (ADR 0079): the tools that run without asking in it, even once
// contaminated. An invalid grant is refused with settings.invalid_grant
// {tool}. A conversation without settings starts from a copy of the
// user's rules.
func (service *ConversationSettingsService) SetContaminatedGrants(ctx context.Context, id string, grants []GrantView) error {
	out, err := grantsOf(grants)
	if err != nil {
		return err
	}
	set, _, err := service.dependencies.Store.ConversationSettings(ctx, ports.ConversationID(id))
	if err != nil {
		return fail(err)
	}
	if err := refuseUngrantable(out, set.ContaminatedGrants, service.dependencies.Grantable); err != nil {
		return err
	}
	return service.update(ctx, ports.ConversationID(id), func(set *ports.ConversationSettings) { set.ContaminatedGrants = out })
}

// SetInstructions replaces the conversation's own instructions.
func (service *ConversationSettingsService) SetInstructions(ctx context.Context, id, text string) error {
	return service.update(ctx, ports.ConversationID(id), func(set *ports.ConversationSettings) { set.Instructions = text })
}

// SetScope chooses the search scope of the conversation's knowledge search
// (E26-8): a scope id, or "" for the user's default scope. An id no scope
// has is refused with knowledge.scope_not_found {id}; a conversation in a
// project, whose scope applies, with settings.scope_set_by_project
// (E30-4). The model never reads nor changes this choice.
func (service *ConversationSettingsService) SetScope(ctx context.Context, id, scopeID string) error {
	scopeID = strings.TrimSpace(scopeID)
	if scopeID != "" {
		var knowledgeSettings ports.KnowledgeSettings
		if service.dependencies.Knowledge != nil {
			knowledgeSettings = service.dependencies.Knowledge()
		}
		if _, ok := scope.Find(knowledgeSettings, scopeID); !ok {
			return fail(errcode.New(errcode.KnowledgeScopeNotFound, "id", scopeID))
		}
	}
	err := service.change(ctx, ports.ConversationID(id), func(set *ports.ConversationSettings, _ bool) error {
		if set.Project != "" {
			return errcode.New(errcode.SettingsScopeSetByProject)
		}
		set.Scope = scopeID
		return nil
	})
	return fail(err)
}

// projectScope puts the scope of the conversation's project in view, when it
// is in one: command.project_unavailable when it cannot be looked up.
func (service *ConversationSettingsService) projectScope(ctx context.Context, id ports.ConversationID, view *ConversationSettingsView) error {
	if service.dependencies.Projects == nil {
		return nil
	}
	project, found, err := service.dependencies.Projects.ProjectOf(ctx, id)
	if err != nil {
		return fail(errcode.Wrap(errcode.CommandProjectUnavailable, err))
	}
	if found {
		view.Scope, view.ScopeFromProject = project.Scope, true
	}
	return nil
}

// ConversationToolView is one registered tool as the Permissions tab of
// the conversation panel shows it (E26-4).
type ConversationToolView struct {
	Tool string `json:"tool"`
	// Module groups the tools: the prefix before the first dot, "" for a
	// tool without one (ask_user).
	Module string `json:"module"`
	// Level is the tool's level in this conversation.
	Level string `json:"level"`
	// DefaultLevel is its level under the user's current defaults, the
	// built-in ones included.
	DefaultLevel string `json:"defaultLevel"`
	// Differs: Level is not DefaultLevel.
	Differs bool `json:"differs"`
	// Allowed are the levels the user may choose, from the loosest: never
	// looser than DefaultLevel.
	Allowed []string `json:"allowed"`
	// Constraints are those of the conversation's rule that sets the tool's
	// level (the user's rule for a conversation without settings of its
	// own); absent: none (ADR 0079).
	Constraints *ConstraintsView `json:"constraints,omitempty"`
	// CeilingConstraints are those of the user's rule for the tool: a call
	// outside them asks or is refused whatever the conversation's say.
	CeilingConstraints *ConstraintsView `json:"ceilingConstraints,omitempty"`
	// Kinds are the kinds of constraints the tool declares (folders,
	// accounts, recipients); none: it takes no constraints. Constraints
	// and CeilingConstraints hold these kinds only.
	Kinds []string `json:"kinds,omitempty"`
	// Grantable: the tool may get a dedicated grant of contaminated
	// conversations here (ADR 0079): neither once-only nor forbidden.
	Grantable bool `json:"grantable"`
}

// Tools lists every registered tool, forbidden ones included, with its
// level in the conversation and under the user's current defaults (ADR
// 0069). A conversation without settings of its own follows the defaults.
func (service *ConversationSettingsService) Tools(ctx context.Context, id string) ([]ConversationToolView, error) {
	set, found, err := service.dependencies.Store.ConversationSettings(ctx, ports.ConversationID(id))
	if err != nil {
		return nil, fail(err)
	}
	ceiling, err := service.ceilingFor(ctx, ports.ConversationID(id))
	if err != nil {
		return nil, fail(err)
	}
	levels, err := ceiling.ToolLevels(set.Permissions, found, service.dependencies.Tools())
	if err != nil {
		return nil, fail(errcode.Wrap(errcode.SettingsInvalidPattern, err, "pattern", ""))
	}
	defaults := service.defaults()
	base := set.Permissions
	if !found {
		base = defaults
	}
	kinds := service.kinds()
	out := make([]ConversationToolView, 0, len(levels))
	for _, level := range levels {
		module, _, ok := strings.Cut(level.Tool, ".")
		if !ok {
			module = ""
		}
		allowed := make([]string, 0, len(level.Allowed))
		for _, level := range level.Allowed {
			allowed = append(allowed, string(level))
		}
		out = append(out, ConversationToolView{
			Tool: level.Tool, Module: module, Level: string(level.Level), DefaultLevel: string(level.Default),
			Differs: level.Differs(), Allowed: allowed,
			Constraints: constraintsOf(base, level.Tool, kinds[level.Tool]), CeilingConstraints: constraintsOf(defaults, level.Tool, kinds[level.Tool]),
			Kinds:     kinds[level.Tool],
			Grantable: level.Level != ports.LevelForbidden && (service.dependencies.Grantable == nil || service.dependencies.Grantable(level.Tool)),
		})
	}
	return out, nil
}

// SetToolLevel gives one tool a level in the conversation: an exact rule
// for it, added to the conversation's rules or replacing the one it had
// (a conversation without settings starts from a copy of the user's
// rules). It is checked like SetPermissions: a level looser than the
// user's is refused with settings.above_ceiling {pattern, tool}. The
// conversation's session approvals are forgotten.
func (service *ConversationSettingsService) SetToolLevel(ctx context.Context, id, tool, level string) error {
	conversation := ports.ConversationID(id)
	tool = strings.TrimSpace(tool)
	err := service.change(ctx, conversation, func(set *ports.ConversationSettings, found bool) error {
		ceiling, err := service.ceilingIn(ctx, set.Project)
		if err != nil {
			return err
		}
		base := set.Permissions
		if !found {
			base = ports.ClonePermissions(service.dependencies.Defaults())
		}
		rules := policy.WithLevel(base, tool, ports.PermissionLevel(level))
		// A new exact rule, or one leaving forbidden (which took none),
		// gets the constraints of the rule it takes over from (files.* for
		// files.create), of the kinds the tool declares: changing a level
		// never widens a tool.
		i := slices.IndexFunc(base, func(rule ports.PermissionRule) bool { return rule.Pattern == tool })
		if level != string(ports.LevelForbidden) && (i < 0 || base[i].Level == ports.LevelForbidden) {
			others := slices.Delete(slices.Clone(base), max(i, 0), max(i+1, 0))
			if from, ok := policy.RuleFor(others, tool); ok {
				rules = withConstraints(rules, tool, service.projected(from.Constraints, tool))
			}
		}
		if err := policy.CheckWithin(ceiling, rules, service.dependencies.Tools()); err != nil {
			return err //nolint:wrapcheck // a coded error, wrapped by fail
		}
		set.Permissions = rules
		return nil
	})
	if err != nil {
		return fail(err)
	}
	if service.dependencies.Forget != nil {
		service.dependencies.Forget(conversation)
	}
	return nil
}

// SetToolConstraints gives one tool constraints in the conversation (ADR
// 0079): its exact rule gets them, added at the tool's current level in
// the conversation when it had none (a conversation without settings
// starts from a copy of the user's rules). nil removes them. Invalid ones
// are refused with settings.invalid_constraint {pattern, kind}, a rule
// looser than the user's with settings.above_ceiling. They may name
// folders, accounts or recipients outside the user's constraints: a call
// outside those asks or is refused all the same. The conversation's
// session approvals are forgotten.
func (service *ConversationSettingsService) SetToolConstraints(ctx context.Context, id, tool string, constraints *ConstraintsView) error {
	conversation := ports.ConversationID(id)
	tool = strings.TrimSpace(tool)
	err := service.change(ctx, conversation, func(set *ports.ConversationSettings, found bool) error {
		ceiling, err := service.ceilingIn(ctx, set.Project)
		if err != nil {
			return err
		}
		base := set.Permissions
		if !found {
			base = ports.ClonePermissions(service.dependencies.Defaults())
		}
		rules := slices.Clone(base)
		if !slices.ContainsFunc(rules, func(rule ports.PermissionRule) bool { return rule.Pattern == tool }) {
			effective, err := ceiling.Within(base)
			if err != nil {
				return errcode.Wrap(errcode.SettingsInvalidPattern, err, "pattern", "")
			}
			rules = append(rules, ports.PermissionRule{Pattern: tool, Level: effective.Level(tool).Level})
		}
		next := withConstraints(rules, tool, permissionRules([]PermissionView{{Pattern: tool, Constraints: constraints}})[0].Constraints)
		if err := policy.CheckWithin(ceiling, next, service.dependencies.Tools()); err != nil {
			return err //nolint:wrapcheck // a coded error, wrapped by fail
		}
		if err := checkKinds(next, base, service.kinds()); err != nil {
			return err
		}
		set.Permissions = next
		return nil
	})
	if err != nil {
		return fail(err)
	}
	if service.dependencies.Forget != nil {
		service.dependencies.Forget(conversation)
	}
	return nil
}

// Accounts are the ids of the configured email accounts, to choose an
// account constraint from.
func (service *ConversationSettingsService) Accounts() []string {
	if service.dependencies.Accounts == nil {
		return []string{}
	}
	return append([]string{}, service.dependencies.Accounts()...)
}

// PickFolder opens the native folder picker, to choose a folder
// constraint: "" when the user cancels or there is no picker.
func (service *ConversationSettingsService) PickFolder() (string, error) {
	if service.dependencies.PickFolder == nil {
		return "", nil
	}
	path, err := service.dependencies.PickFolder()
	if err != nil {
		return "", fail(err)
	}
	return path, nil
}

// defaults are the rules the user wrote; none without Defaults.
func (service *ConversationSettingsService) defaults() []ports.PermissionRule {
	if service.dependencies.Defaults == nil {
		return nil
	}
	return service.dependencies.Defaults()
}

// kinds are the kinds of the registered tools; nil without them.
func (service *ConversationSettingsService) kinds() map[string][]string {
	if service.dependencies.Kinds == nil {
		return nil
	}
	return service.dependencies.Kinds()
}

// projected keeps of constraints the kinds tool declares; constraints whole without kinds.
func (service *ConversationSettingsService) projected(constraints *ports.Constraints, tool string) *ports.Constraints {
	kinds := service.kinds()
	if kinds == nil {
		return constraints
	}
	return project(constraints, kinds[tool])
}

// constraintsOf are the constraints of the rule of rules that sets the
// level of tool, of the kinds it declares, as a view; nil: none.
func constraintsOf(rules []ports.PermissionRule, tool string, kinds []string) *ConstraintsView {
	rule, ok := policy.RuleFor(rules, tool)
	if !ok {
		return nil
	}
	rule.Constraints = project(rule.Constraints, kinds)
	return permissionView(rule).Constraints
}

// withConstraints returns rules with the exact rule of tool given
// constraints (a copy of them).
func withConstraints(rules []ports.PermissionRule, tool string, constraints *ports.Constraints) []ports.PermissionRule {
	out := ports.ClonePermissions(rules)
	for i := range out {
		if out[i].Pattern == tool {
			out[i].Constraints = constraints.Clone()
		}
	}
	return out
}

// ConversationScopeView is a named search scope a conversation may choose.
type ConversationScopeView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Default: the user's default scope, used when the conversation
	// chooses none.
	Default bool `json:"default"`
}

// Scopes lists the named search scopes a conversation may choose (E26-8),
// the default one flagged.
func (service *ConversationSettingsService) Scopes() []ConversationScopeView {
	out := []ConversationScopeView{}
	if service.dependencies.Knowledge == nil {
		return out
	}
	knowledgeSettings := service.dependencies.Knowledge()
	for _, knowledgeScope := range knowledgeSettings.Scopes {
		out = append(out, ConversationScopeView{ID: knowledgeScope.ID, Name: knowledgeScope.Name, Default: knowledgeScope.ID == knowledgeSettings.DefaultScope})
	}
	return out
}

// setPermissions replaces the conversation's rules by those rules gives,
// from its settings and its ceiling, in one read-modify-write: the
// ceiling is the one of the project the settings name.
func (service *ConversationSettingsService) setPermissions(ctx context.Context, id ports.ConversationID,
	rules func(*ports.ConversationSettings, *policy.Policy) ([]ports.PermissionRule, error),
) error {
	err := service.change(ctx, id, func(set *ports.ConversationSettings, _ bool) error {
		ceiling, err := service.ceilingIn(ctx, set.Project)
		if err != nil {
			return err
		}
		out, err := rules(set, ceiling)
		if err != nil {
			return err
		}
		set.Permissions = out
		return nil
	})
	if err != nil {
		return fail(err)
	}
	if service.dependencies.Forget != nil {
		service.dependencies.Forget(id)
	}
	return nil
}

// update reads the settings, changes them with change and saves them.
func (service *ConversationSettingsService) update(ctx context.Context, id ports.ConversationID, change func(*ports.ConversationSettings)) error {
	if err := service.change(ctx, id, func(set *ports.ConversationSettings, _ bool) error { change(set); return nil }); err != nil {
		return fail(err)
	}
	return nil
}

// change is one read-modify-write of the settings: through the store's
// own serialisation when it has one (the history switch, shared with the
// permissions the user grants from a request, ADR 0079), under this
// service's lock otherwise.
func (service *ConversationSettingsService) change(ctx context.Context, id ports.ConversationID,
	change func(set *ports.ConversationSettings, found bool) error,
) error {
	service.mu.Lock()
	defer service.mu.Unlock()
	if updater, ok := service.dependencies.Store.(ports.ConversationSettingsUpdater); ok {
		return updater.UpdateConversationSettings(ctx, id, change) //nolint:wrapcheck // wrapped by the callers
	}
	set, found, err := service.dependencies.Store.ConversationSettings(ctx, id)
	if err != nil {
		return err //nolint:wrapcheck // wrapped by the callers
	}
	if err := change(&set, found); err != nil {
		return err
	}
	return service.dependencies.Store.SetConversationSettings(ctx, id, set) //nolint:wrapcheck // wrapped by the callers
}
