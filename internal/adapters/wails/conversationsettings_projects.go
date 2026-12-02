package wails

import (
	"context"
	"fmt"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// SettingsProjects tells the project of a conversation, and a project by
// its id: the ceiling of a change is computed from the project the
// conversation's settings name, inside their read-modify-write.
type SettingsProjects interface {
	ports.ConversationProjects
	// Project returns the project of that id; found false: none (an empty
	// or dangling id).
	Project(ctx context.Context, id ports.ProjectID) (project ports.Project, found bool, err error)
}

// ceilingFor is the ceiling of a conversation's own rules (ADR 0082): the
// user's policy, with its project's rules and dedicated grants folded in
// when it belongs to one. A project that cannot be looked up is
// command.project_unavailable: the save is refused rather than checked
// against a looser ceiling. For display only: a change computes its
// ceiling inside its read-modify-write (ceilingIn).
func (service *ConversationSettingsService) ceilingFor(ctx context.Context, conversation ports.ConversationID) (*policy.Policy, error) {
	if service.dependencies.Projects == nil {
		return service.ceilingOf(nil)
	}
	project, found, err := service.dependencies.Projects.ProjectOf(ctx, conversation)
	if err != nil {
		return nil, fmt.Errorf("conversation settings: %w", errcode.Wrap(errcode.CommandProjectUnavailable, err))
	}
	if !found {
		return service.ceilingOf(nil)
	}
	return service.ceilingOf(&project)
}

// ceilingIn is the ceiling of a conversation in the project of that id
// ("" for none), as the settings being changed name it: a move into a
// stricter project meanwhile cannot let a rule be saved against the old
// ceiling. command.project_unavailable when it cannot be looked up.
func (service *ConversationSettingsService) ceilingIn(ctx context.Context, id ports.ProjectID) (*policy.Policy, error) {
	if service.dependencies.Projects == nil || id == "" {
		return service.ceilingOf(nil)
	}
	project, found, err := service.dependencies.Projects.Project(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("conversation settings: %w", errcode.Wrap(errcode.CommandProjectUnavailable, err))
	}
	if !found {
		return service.ceilingOf(nil)
	}
	return service.ceilingOf(&project)
}

// ceilingOf is the user's policy with the project folded in (nil: none).
func (service *ConversationSettingsService) ceilingOf(project *ports.Project) (*policy.Policy, error) {
	var user *policy.Policy // no ceiling given: the default levels
	if service.dependencies.Ceiling != nil {
		user = service.dependencies.Ceiling()
	}
	if project == nil {
		return user, nil
	}
	ceiling, err := user.WithProject(project.Permissions, project.ContaminatedGrants)
	if err != nil {
		return nil, fmt.Errorf("conversation settings: %w", errcode.Wrap(errcode.CommandProjectUnavailable, err))
	}
	return ceiling, nil
}
