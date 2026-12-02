package wails

import (
	"context"
	"strings"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

// ProjectPermissionsDeps are what the Permissions section of the project
// page needs beyond the project service (E30-3, ADR 0082).
type ProjectPermissionsDeps struct {
	// Defaults are the rules the user wrote: the constraints the project's
	// rules sit under.
	Defaults func() []ports.PermissionRule
	// Grantable tells the tools a dedicated grant of contaminated
	// conversations may name: registered, not once-only, not forbidden by
	// the user's rules (ADR 0079). Nil: any tool.
	Grantable func(tool string) bool
	// Kinds are the kinds of constraints each registered tool declares
	// (ADR 0079); nil: none offered, none checked.
	Kinds ToolKinds
}

// WithProjectPermissions gives the project service what its Permissions
// section needs. A function, not a method: Wails would bind a method.
func WithProjectPermissions(service *ProjectService, dependencies ProjectPermissionsDeps) *ProjectService {
	service.permissions = dependencies
	return service
}

// Tools lists every registered tool, forbidden ones included, with its
// level in the project (the user's rules under the project's) and under
// the user's rules: a project can only restrict them (ADR 0082). Its
// accounts and folder pickers are the conversation panel's
// (ConversationSettingsService.Accounts, PickFolder).
func (service *ProjectService) Tools(ctx context.Context, id string) ([]ConversationToolView, error) {
	levels, project, err := service.projects.ToolLevels(ctx, ports.ProjectID(id))
	if err != nil {
		return nil, fail(err)
	}
	kinds := service.projectKinds()
	var defaults []ports.PermissionRule
	if service.permissions.Defaults != nil {
		defaults = service.permissions.Defaults()
	}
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
			Constraints: constraintsOf(project.Permissions, level.Tool, kinds[level.Tool]), CeilingConstraints: constraintsOf(defaults, level.Tool, kinds[level.Tool]),
			Kinds:     kinds[level.Tool],
			Grantable: level.Level != ports.LevelForbidden && (service.permissions.Grantable == nil || service.permissions.Grantable(level.Tool)),
		})
	}
	return out, nil
}

// ContaminatedGrants are the project's dedicated grants (ADR 0079): the
// tools that run without asking in its conversations, even once
// contaminated.
func (service *ProjectService) ContaminatedGrants(ctx context.Context, id string) ([]GrantView, error) {
	project, err := service.projects.Get(ctx, ports.ProjectID(id))
	if err != nil {
		return nil, fail(err)
	}
	return grantViews(project.ContaminatedGrants), nil
}

// SetPermissions replaces the project's rules: a rule looser than the
// user's is refused with settings.above_ceiling {pattern, tool}, an
// invalid one with settings.invalid_pattern or settings.invalid_constraint.
// Its conversations' session approvals are forgotten.
func (service *ProjectService) SetPermissions(ctx context.Context, id string, rules []PermissionView) error {
	out := permissionRules(rules)
	project, err := service.projects.Get(ctx, ports.ProjectID(id))
	if err != nil {
		return fail(err)
	}
	if err := checkKinds(out, project.Permissions, service.projectKinds()); err != nil {
		return fail(err)
	}
	return service.permissionsChanged(service.projects.SetPermissions(ctx, ports.ProjectID(id), out))
}

// SetToolLevel gives one tool a level in the project, checked as
// SetPermissions.
func (service *ProjectService) SetToolLevel(ctx context.Context, id, tool, level string) error {
	return service.permissionsChanged(service.projects.SetToolLevel(ctx, ports.ProjectID(id), tool, ports.PermissionLevel(level)))
}

// SetToolConstraints gives one tool constraints in the project (ADR 0079),
// nil to remove them, checked as SetPermissions.
func (service *ProjectService) SetToolConstraints(ctx context.Context, id, tool string, constraints *ConstraintsView) error {
	tool = strings.TrimSpace(tool)
	projected := permissionRules([]PermissionView{{Pattern: tool, Constraints: constraints}})[0].Constraints
	project, err := service.projects.Get(ctx, ports.ProjectID(id))
	if err != nil {
		return fail(err)
	}
	next := policy.WithRule(project.Permissions, ports.PermissionRule{Pattern: tool, Level: ports.LevelConfirm, Constraints: projected})
	if err := checkKinds(next, project.Permissions, service.projectKinds()); err != nil {
		return fail(err)
	}
	return service.permissionsChanged(service.projects.SetToolConstraints(ctx, ports.ProjectID(id), tool, projected))
}

// SetContaminatedGrants replaces the project's dedicated grants: an
// invalid one is settings.invalid_grant {tool}, so is a new one of a tool
// the user's or the project's rules forbid, or a once-only one.
func (service *ProjectService) SetContaminatedGrants(ctx context.Context, id string, grants []GrantView) error {
	out, err := grantsOf(grants)
	if err != nil {
		return err
	}
	tools, err := service.Tools(ctx, id)
	if err != nil {
		return err
	}
	grantable := make(map[string]bool, len(tools))
	for _, tool := range tools {
		grantable[tool.Tool] = tool.Grantable
	}
	held, err := service.ContaminatedGrants(ctx, id)
	if err != nil {
		return err
	}
	kept, err := grantsOf(held)
	if err != nil {
		return err
	}
	if err := refuseUngrantable(out, kept, func(tool string) bool { return grantable[tool] }); err != nil {
		return err
	}
	return service.permissionsChanged(service.projects.SetContaminatedGrants(ctx, ports.ProjectID(id), out))
}

// permissionsChanged tells the frontend the project changed after a save of
// its permissions; err is the save's.
func (service *ProjectService) permissionsChanged(err error) error {
	if err != nil {
		return fail(err)
	}
	service.changed(false)
	return nil
}

// projectKinds are the kinds of the registered tools; nil without them.
func (service *ProjectService) projectKinds() map[string][]string {
	if service.permissions.Kinds == nil {
		return nil
	}
	return service.permissions.Kinds()
}
