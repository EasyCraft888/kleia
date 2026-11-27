package session

import (
	"context"
	"fmt"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

// ProjectInstructionsHeading introduces the project's instructions in the
// system prompt (ADR 0082).
const ProjectInstructionsHeading = "The user's instructions for this project:"

// projectInstructions adds to the system prompt the instructions of the
// conversation's project (ADR 0082), under ProjectInstructionsHeading,
// before the conversation's own. They are read at each message, so a
// change of the project applies from the next one. No project, blank
// instructions or a failed lookup add nothing: the prompt is not a
// security boundary, the core refuses the calls. The project's name is
// never sent.
func (m *Manager) projectInstructions(ctx context.Context, system string, id ports.ConversationID) string {
	if m.d.Projects == nil {
		return system
	}
	p, found, err := m.d.Projects.ProjectOf(ctx, id)
	text := strings.TrimSpace(p.Instructions)
	if err != nil || !found || text == "" {
		return system
	}
	return system + "\n\n" + ProjectInstructionsHeading + "\n" + text
}

// ModelSwitch is the model side of the projects (E30-6): the check of a
// project's model and the switch of a conversation moved into a project.
type ModelSwitch struct{ m *Manager }

// NewModelSwitch returns the model switch of the manager's conversations.
func NewModelSwitch(m *Manager) ModelSwitch { return ModelSwitch{m: m} }

// Offered tells a model the settings offer: what SetModel accepts.
func (s ModelSwitch) Offered(provider, model string) bool {
	want := Model{Provider: provider, Model: model}
	for _, a := range s.m.d.Models.Available() {
		if a.Model == want {
			return true
		}
	}
	return false
}

// Usable tells a model that can serve a conversation now: offered, or the
// default one.
func (s ModelSwitch) Usable(provider, model string) bool {
	return s.m.usable(Model{Provider: provider, Model: model})
}

// Switch puts a conversation on the model (SetModel); changed is false
// when it already ran on it.
func (s ModelSwitch) Switch(ctx context.Context, id ports.ConversationID, provider, model string) (bool, error) {
	want := Model{Provider: provider, Model: model}
	conv, err := s.m.d.Store.Load(ctx, id)
	if err != nil {
		return false, fmt.Errorf("session: %w", err)
	}
	own := Model{Provider: conv.Provider, Model: conv.Model}
	if own == want {
		return false, nil
	}
	before, _, err := s.m.Selection(ctx, id)
	if err != nil {
		return false, err
	}
	if err := s.m.SetModel(ctx, id, want); err != nil {
		return false, err
	}
	return before.Model != want, nil
}
