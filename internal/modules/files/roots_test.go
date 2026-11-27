package files

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// projectsOf is a ports.ConversationProjects of one conversation.
type projectsOf struct {
	conv    ports.ConversationID
	project ports.Project
	err     error
}

func (p projectsOf) ProjectOf(_ context.Context, id ports.ConversationID) (ports.Project, bool, error) {
	return p.project, id == p.conv && p.err == nil, p.err
}

// inConversation is the context a handler of the conversation runs in,
// as the security core gives it.
func inConversation(t *testing.T, id ports.ConversationID) context.Context {
	t.Helper()
	env := commandtest.NewEnv(t, command.Deps{}, "test.*", "auto")
	var got context.Context
	h := commandtest.NewHandler("test.ctx")
	h.Fn = func(ctx context.Context, _ json.RawMessage) (command.Output, error) {
		got = ctx
		return command.Output{}, nil
	}
	cmd, err := env.Core.Wrap(h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cmd.Execute(context.Background(), command.Invocation{Conversation: id}, json.RawMessage(`{}`)); err != nil || got == nil {
		t.Fatal(err)
	}
	return got
}

func TestProjectRoots(t *testing.T) {
	home := t.TempDir()
	work, personal := filepath.Join(home, "Work"), filepath.Join(home, "Personal")
	for _, d := range []string{filepath.Join(work, "acme"), filepath.Join(personal, "acme")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	settings := func() ports.Settings { return ports.Settings{AllowedFolders: []string{work}} }
	acme := ports.Project{ID: "p", Folders: []string{filepath.Join(work, "acme"), filepath.Join(personal, "acme")}}
	ctx := inConversation(t, "c")

	roots := ProjectRoots(settings, projectsOf{conv: "c", project: acme})
	if got, err := roots(ctx); err != nil || !slices.Equal(got, []string{filepath.Join(work, "acme")}) {
		t.Fatalf("narrowed to %q, %v", got, err)
	}
	if got, err := roots(context.Background()); err != nil || !slices.Equal(got, []string{work}) {
		t.Fatalf("outside a conversation: %q, %v", got, err)
	}
	other := inConversation(t, "other")
	if got, _ := roots(other); !slices.Equal(got, []string{work}) {
		t.Fatalf("a conversation in no project: %q", got)
	}
	if got, _ := ProjectRoots(settings, projectsOf{conv: "c", project: ports.Project{ID: "p"}})(ctx); !slices.Equal(got, []string{work}) {
		t.Fatalf("a project without folders: %q", got)
	}
	none := ProjectRoots(settings, projectsOf{conv: "c", project: ports.Project{ID: "p", Folders: []string{personal}}})
	if got, err := none(ctx); err != nil || len(got) != 0 {
		t.Fatalf("no folder left: %q, %v", got, err)
	}
	if got, _ := ProjectRoots(settings, nil)(ctx); !slices.Equal(got, []string{work}) {
		t.Fatalf("no projects: %q", got)
	}
	_, err := ProjectRoots(settings, projectsOf{conv: "c", err: errors.New("disk")})(ctx)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.CommandProjectUnavailable {
		t.Fatalf("an unreadable project: %v", err)
	}
}
