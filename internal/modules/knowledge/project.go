package knowledge

import (
	"context"
	"slices"

	"github.com/easycraft/kleia/internal/domain/project"
	"github.com/easycraft/kleia/internal/ports"
)

// ownProject narrows the notes and memory clauses of a filter to the
// project of the conversation the search runs in (ADR 0082): inside a
// project, only its notes and memories; the other kinds follow the scope
// alone, and conversation chunks are not filtered by project. Outside a
// project, the filter is unchanged. A lookup that fails refuses the
// search (command.project_unavailable).
func ownProject(ctx context.Context, projects ports.ConversationProjects, f *ports.KnowledgeFilter) (*ports.KnowledgeFilter, error) {
	within, err := project.Items(ctx, projects)
	if err != nil {
		return nil, err //nolint:wrapcheck // a coded refusal, wrapped by the caller
	}
	if within.All || f == nil {
		return f, nil
	}
	only := ports.KnowledgeMatch{Field: ports.KnowledgeFieldProject, Values: []string{string(within.Project)}}
	for i := range f.Clauses {
		if k := f.Clauses[i].Kind; k == ports.KnowledgeNote || k == ports.KnowledgeMemory {
			f.Clauses[i].Meta = append(slices.Clone(f.Clauses[i].Meta), only)
		}
	}
	return f, nil
}
