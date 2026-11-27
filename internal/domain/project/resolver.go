package project

import (
	"context"
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/ports"
)

// Resolver finds the project of a conversation, live, at each call (ADR
// 0082): through the conversation's settings, where the link is kept, then
// the store of the projects. It is the ports.ConversationProjects the
// security core, the knowledge search, the files tools and the session
// read.
type Resolver struct {
	settings ports.ConversationSettingsStore
	store    ports.ProjectStore
}

var _ ports.ConversationProjects = (*Resolver)(nil)

// NewResolver creates a Resolver over the settings that follow the
// conversations (history.History.Settings) and the projects' store.
func NewResolver(settings ports.ConversationSettingsStore, store ports.ProjectStore) *Resolver {
	return &Resolver{settings: settings, store: store}
}

// ProjectOf implements ports.ConversationProjects. An unknown or discarded
// conversation, one without settings of its own, one in no project and one
// whose project no longer exists are in none; any other failure is an
// error, never "no project".
func (r *Resolver) ProjectOf(ctx context.Context, id ports.ConversationID) (ports.Project, bool, error) {
	set, found, err := r.settings.ConversationSettings(ctx, id)
	switch {
	case errors.Is(err, ports.ErrConversationNotFound):
		return ports.Project{}, false, nil
	case err != nil:
		return ports.Project{}, false, fmt.Errorf("project: settings of %s: %w", id, err)
	case !found || set.Project == "":
		return ports.Project{}, false, nil
	}
	p, err := r.store.Project(ctx, set.Project)
	switch {
	case errors.Is(err, ports.ErrProjectNotFound):
		return ports.Project{}, false, nil
	case err != nil:
		return ports.Project{}, false, fmt.Errorf("project: %w", err)
	}
	return p, true, nil
}

// Project returns the project of that id; found false: none (an empty id,
// or a dangling one). An error is a lookup that failed.
func (r *Resolver) Project(ctx context.Context, id ports.ProjectID) (ports.Project, bool, error) {
	if id == "" {
		return ports.Project{}, false, nil
	}
	p, err := r.store.Project(ctx, id)
	switch {
	case errors.Is(err, ports.ErrProjectNotFound):
		return ports.Project{}, false, nil
	case err != nil:
		return ports.Project{}, false, fmt.Errorf("project: %w", err)
	}
	return p, true, nil
}
