package project

import (
	"context"
	"fmt"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Models are the models a project may name and the switch of a
// conversation's model (E30-6, session.ModelSwitch).
type Models interface {
	// Offered tells a model the user may choose now: the check of a
	// conversation's model change.
	Offered(provider, model string) bool
	// Usable tells a model that can serve a conversation now.
	Usable(provider, model string) bool
	// Switch changes the model of a conversation; changed is false when
	// it already ran on it.
	Switch(ctx context.Context, conv ports.ConversationID, provider, model string) (changed bool, err error)
}

// SetInstructions replaces the project's instructions (E30-6, ADR 0082):
// added to the system prompt of every conversation of the project, read
// at each message, so a change applies from the next one.
func (s *Service) SetInstructions(ctx context.Context, id ports.ProjectID, text string) (ports.Project, error) {
	return s.update(ctx, id, func(p *ports.Project) error {
		p.Instructions = text
		return nil
	})
}

// SetModel names the model the project's new conversations start on,
// provider and model both "" for none. It is checked like a
// conversation's model change: a model the settings do not offer is
// model.not_configured.
func (s *Service) SetModel(ctx context.Context, id ports.ProjectID, provider, model string) (ports.Project, error) {
	provider, model = strings.TrimSpace(provider), strings.TrimSpace(model)
	if provider != "" || model != "" {
		if provider == "" || model == "" || s.d.Models == nil || !s.d.Models.Offered(provider, model) {
			return ports.Project{}, refuse(errcode.ModelNotConfigured)
		}
	}
	return s.update(ctx, id, func(p *ports.Project) error {
		p.Provider, p.Model = provider, model
		return nil
	})
}

// usableModel tells the project p names a model that can serve a
// conversation now.
func (s *Service) usableModel(p *ports.Project) bool {
	return p != nil && p.Provider != "" && p.Model != "" && s.d.Models != nil && s.d.Models.Usable(p.Provider, p.Model)
}

// startOn puts a conversation created in the project p on its model, when
// it has one that is usable; else the conversation keeps the default, as
// any conversation.
func (s *Service) startOn(conv *ports.Conversation, p *ports.Project) {
	if s.usableModel(p) {
		conv.Provider, conv.Model = p.Provider, p.Model
	}
}

// applyModel switches a conversation moved into the project p (nil: out
// of any) to the project's model, when the settings offer it: the switch
// is a conversation's model change, which accepts only those (the default
// model alone is not enough, unlike at creation). changed tells it did.
// Moving out leaves the conversation's model.
func (s *Service) applyModel(ctx context.Context, conv ports.ConversationID, p *ports.Project) (changed bool, err error) {
	if p == nil || p.Provider == "" || p.Model == "" || s.d.Models == nil || !s.d.Models.Offered(p.Provider, p.Model) {
		return false, nil
	}
	changed, err = s.d.Models.Switch(ctx, conv, p.Provider, p.Model)
	if err != nil {
		return false, fmt.Errorf("project: %w", err)
	}
	return changed, nil
}
