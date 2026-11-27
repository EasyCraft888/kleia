package project

import (
	"context"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Items is the filter of the notes, tasks and memories a tool call sees
// (ADR 0082 § Notes, tasks and memory): inside a project conversation,
// exactly that project's; outside one, or outside any conversation, every
// item. Its Project is also the project an item the call creates gets ("" when
// All). The call's conversation comes from command.InvocationFrom, so a
// sub-agent follows its parent's project. A nil projects sees everything.
//
// A lookup that fails refuses, with command.project_unavailable: falling
// back to every item would show the model what the project hides.
func Items(ctx context.Context, projects ports.ConversationProjects) (ports.ProjectFilter, error) {
	inv, ok := command.InvocationFrom(ctx)
	if !ok || inv.Conversation == "" || projects == nil {
		return ports.AnyProject, nil
	}
	p, found, err := projects.ProjectOf(ctx, inv.Conversation)
	if err != nil {
		return ports.ProjectFilter{}, errcode.Wrap(errcode.CommandProjectUnavailable, err)
	}
	if !found {
		return ports.AnyProject, nil
	}
	return ports.ProjectFilter{Project: p.ID}, nil
}

// Of is the project an item created under the filter gets: "" for every
// item.
func Of(f ports.ProjectFilter) ports.ProjectID {
	if f.All {
		return ""
	}
	return f.Project
}
