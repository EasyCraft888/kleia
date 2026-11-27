package project

import (
	"context"

	"github.com/easycraft/kleia/internal/ports"
)

// Grants is the ports.PermissionGrants of the security core with the
// project scope (ADR 0082): what the user grants "this project" goes to
// the project of the conversation through the project service; every
// other grant goes to the conversation's settings or the user's defaults,
// as before.
type Grants struct {
	ports.PermissionGrants
	projects ports.ConversationProjects
	service  func() *Service
}

var _ ports.PermissionGrants = (*Grants)(nil)

// NewGrants wraps base (history.History.Grants). service is read at each
// grant: the composition root builds the project service after the core.
func NewGrants(base ports.PermissionGrants, projects ports.ConversationProjects, service func() *Service) *Grants {
	return &Grants{PermissionGrants: base, projects: projects, service: service}
}

// GrantProjectRule implements ports.PermissionGrants.
func (g *Grants) GrantProjectRule(ctx context.Context, conv ports.ConversationID, rule ports.PermissionRule) error {
	id, svc, err := g.projectOf(ctx, conv)
	if err != nil {
		return err
	}
	return svc.GrantRule(ctx, id, rule)
}

// GrantContaminated implements ports.PermissionGrants: ScopeProject goes to
// the conversation's project, any other scope to base.
func (g *Grants) GrantContaminated(ctx context.Context, conv ports.ConversationID, grant ports.Grant, scope ports.Scope) error {
	if scope != ports.ScopeProject {
		return g.PermissionGrants.GrantContaminated(ctx, conv, grant, scope) //nolint:wrapcheck // base's own error
	}
	id, svc, err := g.projectOf(ctx, conv)
	if err != nil {
		return err
	}
	return svc.GrantContaminated(ctx, id, grant)
}

// projectOf is the project of the conversation and the service that saves
// it; a conversation in no project, or no service yet, is an error.
func (g *Grants) projectOf(ctx context.Context, conv ports.ConversationID) (ports.ProjectID, *Service, error) {
	p, found, err := g.projects.ProjectOf(ctx, conv)
	if err != nil {
		return "", nil, err //nolint:wrapcheck // the resolver's own error
	}
	svc := g.service()
	if !found || svc == nil {
		return "", nil, refuseIn(conv)
	}
	return p.ID, svc, nil
}
