package wails

import (
	"context"

	"github.com/easycraft/kleia/internal/ports"
)

// SetScope names the search scope of the project's conversations (E30-4):
// a scope id, or "" for the user's default scope; knowledge.scope_not_found
// {id} for an id no scope has. The scopes are those of Settings › Search
// (ConversationSettingsService.Scopes); "Create a scope" creates one there
// (KnowledgeService.CreateScope) before naming it here.
func (s *ProjectService) SetScope(ctx context.Context, id, scopeID string) error {
	if _, err := s.projects.SetScope(ctx, ports.ProjectID(id), scopeID); err != nil {
		return fail(err)
	}
	s.changed(false)
	return nil
}
