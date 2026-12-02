package knowledge_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// convSettings is a ConversationSettingsStore holding a scope choice per
// conversation.
type convSettings struct {
	scopes map[ports.ConversationID]string
	err    error
}

func (c convSettings) ConversationSettings(_ context.Context, id ports.ConversationID) (ports.ConversationSettings, bool, error) {
	if c.err != nil {
		return ports.ConversationSettings{}, false, c.err
	}
	s, ok := c.scopes[id]
	return ports.ConversationSettings{Scope: s}, ok, nil
}

func (c convSettings) SetConversationSettings(context.Context, ports.ConversationID, ports.ConversationSettings) error {
	return nil
}

// twoScopes is a default scope on /notes and a project scope on /work.
func twoScopes() ports.KnowledgeSettings {
	return ports.KnowledgeSettings{DefaultScope: "default", Scopes: []ports.KnowledgeScope{
		{ID: "default", Name: "Default", Sources: []ports.KnowledgeScopeSource{{Kind: ports.KnowledgeFile, Ref: "/notes"}}},
		{ID: "project", Name: "Project", Sources: []ports.KnowledgeScopeSource{{Kind: ports.KnowledgeFile, Ref: "/work"}}},
	}}
}

// Each conversation searches the scope it chose, or the default one.
func TestSearchFollowsTheConversationScope(t *testing.T) {
	idx := newMemIndex()
	emb := embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 32})
	ctx := context.Background()
	_, _ = idx.SetModel(ctx, emb.Model())
	for _, ref := range []string{"/notes/plan.md", "/work/plan.md"} {
		vectors, _ := emb.Embed(ctx, ports.EmbedDocument, []string{"the plan"})
		_ = idx.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeFile, Ref: ref}},
			[]ports.KnowledgeChunk{{Text: "the plan", Vector: vectors[0]}})
	}
	k := twoScopes()
	settings := convSettings{scopes: map[ports.ConversationID]string{"chosen": "project", "none": "", "deleted": "gone"}}
	h := knowledge.NewSearch(knowledge.SearchDeps{
		Index: idx, Embedder: func() (ports.Embedder, error) { return emb, nil },
		Scope: knowledge.ConversationScope(func() ports.KnowledgeSettings { return k }, settings),
	})
	var rules []string
	for _, r := range knowledge.Defaults() {
		rules = append(rules, r.Pattern, string(r.Level))
	}
	env := commandtest.NewEnv(t, command.Deps{}, rules...)
	cmd := env.Wrap(t, h)
	for conv, want := range map[ports.ConversationID]string{
		"chosen": "/work/plan.md", "none": "/notes/plan.md", "deleted": "/notes/plan.md", "before-e26": "/notes/plan.md",
	} {
		res, err := cmd.Execute(ctx, command.Invocation{Conversation: conv}, json.RawMessage(`{"query":"the plan"}`))
		if err != nil {
			t.Fatal(err)
		}
		var data knowledge.Results
		if err := json.Unmarshal(res.Output.Data, &data); err != nil {
			t.Fatalf("%s: %v (%s)", conv, err, res.Note)
		}
		if len(data.Results) != 1 || data.Results[0].Source != want {
			t.Errorf("%s: %+v", conv, data.Results)
		}
	}
	// Outside any conversation: the default scope.
	out, err := h.Run(ctx, json.RawMessage(`{"query":"the plan"}`))
	var data knowledge.Results
	if err != nil || json.Unmarshal(out.Data, &data) != nil || len(data.Results) != 1 || data.Results[0].Source != "/notes/plan.md" {
		t.Fatalf("no conversation: %+v, %v", data, err)
	}
}

// Settings that cannot be read refuse the search rather than widen it.
func TestSearchRefusedWhenTheConversationScopeIsUnreadable(t *testing.T) {
	idx, emb := indexed(t)
	scopeOf := knowledge.ConversationScope(twoScopes, convSettings{err: errors.New("disk")})
	h := knowledge.NewSearch(knowledge.SearchDeps{Index: idx, Embedder: func() (ports.Embedder, error) { return emb, nil }, Scope: scopeOf})
	env := commandtest.NewEnv(t, command.Deps{}, knowledge.SearchName, string(ports.LevelAuto))
	res, err := env.Wrap(t, h).Execute(context.Background(), command.Invocation{Conversation: "c1"}, json.RawMessage(`{"query":"budget"}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != command.StatusFailed || res.Error == nil || res.Error.Code != errcode.CommandConversationSettingsUnavailable {
		t.Fatalf("result %+v", res)
	}
	// Without a settings store: the default scope.
	if s, err := knowledge.ConversationScope(twoScopes, nil)(context.Background()); err != nil || s.ID != "default" {
		t.Fatalf("no store: %+v, %v", s, err)
	}
}
