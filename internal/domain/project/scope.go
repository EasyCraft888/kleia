package project

import (
	"context"
	"strings"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// SetScope names the search scope of the project's conversations (E30-4,
// ADR 0082): a scope id, or "" for the user's default scope. An id no
// scope has is refused with knowledge.scope_not_found {id}. Read at each
// search, it applies at once to every conversation of the project.
func (s *Service) SetScope(ctx context.Context, id ports.ProjectID, scopeID string) (ports.Project, error) {
	scopeID = strings.TrimSpace(scopeID)
	if scopeID != "" {
		var k ports.KnowledgeSettings
		if s.d.Knowledge != nil {
			k = s.d.Knowledge()
		}
		if _, ok := scope.Find(k, scopeID); !ok {
			return ports.Project{}, refuse(errcode.KnowledgeScopeNotFound, "id", scopeID)
		}
	}
	return s.update(ctx, id, func(p *ports.Project) error {
		p.Scope = scopeID
		return nil
	})
}
