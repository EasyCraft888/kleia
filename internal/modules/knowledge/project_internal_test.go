package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

type projectLookup struct {
	id  ports.ProjectID
	err error
}

func (l projectLookup) ProjectOf(context.Context, ports.ConversationID) (ports.Project, bool, error) {
	return ports.Project{ID: l.id}, l.id != "", l.err
}

// probe is a tool that narrows a filter as the search does.
type probe struct {
	projects ports.ConversationProjects
	got      *ports.KnowledgeFilter
}

func (p *probe) Spec() command.Spec {
	return command.Spec{Name: "probe.run", InputSchema: json.RawMessage(`{"type":"object"}`)}
}

func (p *probe) Effects() command.Effects {
	return command.Effects{Impact: command.ReadOnly, Output: command.Trusted}
}

func (p *probe) Run(ctx context.Context, _ json.RawMessage) (command.Output, error) {
	f := &ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{
		{Kind: ports.KnowledgeNote}, {Kind: ports.KnowledgeMemory}, {Kind: ports.KnowledgeConversation}, {Kind: ports.KnowledgeFile},
	}}
	got, err := ownProject(ctx, p.projects, f)
	p.got = got
	return command.Output{Text: "ok"}, err
}

func TestOwnProjectNarrowsNotesAndMemories(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "probe.*", "auto")
	run := func(projects ports.ConversationProjects) (*ports.KnowledgeFilter, command.Result) {
		t.Helper()
		p := &probe{projects: projects}
		res, _ := env.Wrap(t, p).Execute(context.Background(), command.Invocation{Conversation: "c1"}, json.RawMessage(`{}`))
		return p.got, res
	}
	f, _ := run(projectLookup{id: "reno"})
	note := ports.KnowledgeMeta{Project: "reno"}
	for _, tc := range []struct {
		ref  ports.KnowledgeRef
		meta ports.KnowledgeMeta
		want bool
	}{
		{ports.KnowledgeRef{Kind: ports.KnowledgeNote, Ref: "n1"}, note, true},
		{ports.KnowledgeRef{Kind: ports.KnowledgeNote, Ref: "n2"}, ports.KnowledgeMeta{Project: "other"}, false},
		{ports.KnowledgeRef{Kind: ports.KnowledgeMemory, Ref: "1"}, ports.KnowledgeMeta{}, false},
		{ports.KnowledgeRef{Kind: ports.KnowledgeConversation, Ref: "c2"}, ports.KnowledgeMeta{}, true},
		{ports.KnowledgeRef{Kind: ports.KnowledgeFile, Ref: "/a"}, ports.KnowledgeMeta{}, true},
	} {
		if got := f.Matches(tc.ref, tc.meta); got != tc.want {
			t.Errorf("%+v %+v: %v", tc.ref, tc.meta, got)
		}
	}
	if f, _ := run(projectLookup{}); slices.ContainsFunc(f.Clauses, func(c ports.KnowledgeClause) bool { return len(c.Meta) > 0 }) {
		t.Errorf("outside a project: %+v", f)
	}
	if _, res := run(projectLookup{err: errors.New("disk")}); res.Error == nil || res.Error.Code != errcode.CommandProjectUnavailable {
		t.Errorf("a failed lookup: %s", res.Text())
	}
}

func TestFingerprintTellsTheProject(t *testing.T) {
	plain := Fingerprint("text")
	if withProject(plain, "") != plain || withProject(plain, "a") == plain || withProject(plain, "a") == withProject(plain, "b") {
		t.Error("withProject")
	}
}
