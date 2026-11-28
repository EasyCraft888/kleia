package files

import (
	"context"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/ports"
)

// ProjectRoots is the Roots of Deps that follows the project of the call's
// conversation (E30-5, ADR 0082): in a conversation of a project with
// working folders, those of its folders still inside the user's allowed
// folders, recomputed at each call (none left: no folder is allowed, never
// the user's folders); otherwise, the user's allowed folders. A call
// outside any conversation, a conversation in no project and a project
// without folders are not narrowed. A sub-agent's calls carry their
// parent's conversation, so they follow its project.
//
// A project that cannot be read refuses the call, with
// command.project_unavailable: falling back to the user's folders could
// reach more than the project gives.
func ProjectRoots(settings func() ports.Settings, projects ports.ConversationProjects) func(context.Context) ([]string, error) {
	return func(ctx context.Context) ([]string, error) {
		allowed := settings().AllowedFolders
		inv, ok := command.InvocationFrom(ctx)
		if !ok || inv.Conversation == "" || projects == nil {
			return allowed, nil
		}
		p, found, err := projects.ProjectOf(ctx, inv.Conversation)
		if err != nil {
			return nil, errcode.Wrap(errcode.CommandProjectUnavailable, err)
		}
		if !found || len(p.Folders) == 0 {
			return allowed, nil
		}
		return fsguard.Within(p.Folders, allowed), nil
	}
}
