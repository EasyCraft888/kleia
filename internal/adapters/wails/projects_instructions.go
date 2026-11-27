package wails

import (
	"context"

	"github.com/easycraft/kleia/internal/ports"
)

// SetInstructions replaces the project's instructions (E30-6): added to
// the system prompt of every conversation of the project, between the
// global prompt and the conversation's own, from its next message.
func (s *ProjectService) SetInstructions(ctx context.Context, id, text string) error {
	if _, err := s.projects.SetInstructions(ctx, ports.ProjectID(id), text); err != nil {
		return fail(err)
	}
	s.changed(false)
	return nil
}

// SetModel names the model the project's new conversations start on (and
// a conversation moved into it switches to), provider and model both ""
// for the default one; model.not_configured for a model the settings do
// not offer (ModelService.List).
func (s *ProjectService) SetModel(ctx context.Context, id, provider, model string) error {
	if _, err := s.projects.SetModel(ctx, ports.ProjectID(id), provider, model); err != nil {
		return fail(err)
	}
	s.changed(false)
	return nil
}
