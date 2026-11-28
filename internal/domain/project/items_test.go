package project_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/project"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

type lookup struct {
	p     ports.Project
	found bool
	err   error
}

func (l lookup) ProjectOf(context.Context, ports.ConversationID) (ports.Project, bool, error) {
	return l.p, l.found, l.err
}

// itemsTool is a tool that tells the filter of its call.
type itemsTool struct {
	projects ports.ConversationProjects
	got      ports.ProjectFilter
}

func (h *itemsTool) Spec() command.Spec {
	return command.Spec{Name: "items.probe", InputSchema: json.RawMessage(`{"type":"object"}`)}
}

func (h *itemsTool) Effects() command.Effects {
	return command.Effects{Impact: command.ReadOnly, Output: command.Trusted}
}

func (h *itemsTool) Run(ctx context.Context, _ json.RawMessage) (command.Output, error) {
	f, err := project.Items(ctx, h.projects)
	h.got = f
	return command.Output{Text: "ok"}, err
}

func TestItemsFilterOfACall(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "items.*", "auto")
	run := func(conv ports.ConversationID, projects ports.ConversationProjects) (ports.ProjectFilter, command.Result) {
		t.Helper()
		h := &itemsTool{projects: projects}
		res, _ := env.Wrap(t, h).Execute(context.Background(), command.Invocation{Conversation: conv}, json.RawMessage(`{}`))
		return h.got, res
	}
	in := lookup{found: true, p: ports.Project{ID: "p"}}
	for _, tc := range []struct {
		name     string
		conv     ports.ConversationID
		projects ports.ConversationProjects
		want     ports.ProjectFilter
	}{
		{"no conversation", "", in, ports.AnyProject},
		{"no projects", "c1", nil, ports.AnyProject},
		{"no project", "c1", lookup{}, ports.AnyProject},
		{"a project", "c1", in, ports.ProjectFilter{Project: "p"}},
	} {
		if got, res := run(tc.conv, tc.projects); got != tc.want || res.Status != command.StatusSuccess {
			t.Errorf("%s: %+v, %s", tc.name, got, res.Text())
		}
	}
	if _, res := run("c1", lookup{err: errors.New("disk")}); res.Error == nil || res.Error.Code != errcode.CommandProjectUnavailable {
		t.Errorf("a failed lookup: %s %+v", res.Text(), res.Error)
	}
	_, err := project.Items(context.Background(), in)
	if err != nil {
		t.Error(err)
	}
	if project.Of(ports.AnyProject) != "" || project.Of(ports.ProjectFilter{Project: "p"}) != "p" {
		t.Error("Of")
	}
}
