package subagent_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/domain/agentprofile"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/subagent"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// draftModels offers "anthropic/claude", the default one unless none is.
type draftModels struct {
	llm     *llmtest.LLM
	none    bool
	llmFail error
}

func (m draftModels) Available() []session.ModelInfo {
	return []session.ModelInfo{{Model: session.Model{Provider: "anthropic", Model: "claude"}}}
}

func (m draftModels) LLM(string, string) (ports.LLM, error) {
	if m.llmFail != nil {
		return nil, m.llmFail
	}
	return m.llm, nil
}

func (m draftModels) Default() (session.Model, bool) {
	return session.Model{Provider: "anthropic", Model: "claude"}, !m.none
}

func draftTools() []ports.ToolSpec {
	return []ports.ToolSpec{
		{Name: "notes.read", Description: "Reads a note."},
		{Name: "memory.save", Description: "Saves a memory."},
	}
}

func codeOf(t *testing.T, err error) errcode.Code {
	t.Helper()
	coded, ok := errcode.As(err)
	if !ok {
		t.Fatalf("uncoded error %v", err)
	}
	return coded.Code
}

// A draft is cleaned but not validated: a taken or empty field stays for
// the save to report; the usage is recorded with no conversation.
func TestDraftCleansTheAnswer(t *testing.T) {
	llm := llmtest.New(llmtest.Text("```json\n" + `{"name": "Résumé Writer — Pro!", "description": "` + strings.Repeat("d", 250) +
		`", "tools": ["notes.read", "notes.read", "memory.save", "web.search"], "model": "anthropic/claude", "prompt": "` +
		strings.Repeat("p", agentprofile.MaxPrompt+10) + `"}` + "\n```"))
	usage := newTracker(nil)
	d := subagent.NewDrafter(draftModels{llm: llm}, usage, draftTools)
	p, err := d.Draft(context.Background(), "  A writer of summaries  ")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "resume-writer-pro" || len([]rune(p.Description)) != agentprofile.MaxDescription ||
		len([]rune(p.Prompt)) != agentprofile.MaxPrompt || p.Model != "anthropic/claude" ||
		!reflect.DeepEqual(p.Tools, []string{"notes.read"}) {
		t.Fatalf("draft %+v", p)
	}
	req, _ := llm.LastRequest()
	if len(req.Tools) != 0 || req.Model != "claude" || conversationText(req) != "A writer of summaries" {
		t.Fatalf("request %+v", req)
	}
	if strings.Contains(req.System, "memory.save") || !strings.Contains(req.System, "Reads a note.") {
		t.Fatalf("system %q", req.System)
	}
	if rec := usage.records(); len(rec) != 1 || rec[0].conv != "" || rec[0].provider != "anthropic" {
		t.Fatalf("records %+v", rec)
	}
}

func conversationText(req ports.Request) string {
	if len(req.Messages) != 1 || req.Messages[0].Role != ports.RoleUser {
		return ""
	}
	var b strings.Builder
	for _, p := range req.Messages[0].Parts {
		if tp, ok := p.(ports.TextPart); ok {
			b.WriteString(tp.Text)
		}
	}
	return b.String()
}

// A name made of no letter, a long name, an unoffered model and no tool.
func TestDraftLeavesWhatTheSaveRefuses(t *testing.T) {
	llm := llmtest.New(
		llmtest.Text(`{"name": "!!!", "description": "", "tools": [], "model": "mistral/large", "prompt": "Go."}`),
		llmtest.Text(`{"name": "`+strings.Repeat("ab-", 20)+`", "description": "x", "tools": null, "model": "", "prompt": ""}`),
	)
	d := subagent.NewDrafter(draftModels{llm: llm}, nil, draftTools)
	p, err := d.Draft(context.Background(), "x")
	if err != nil || p.Name != "" || p.Model != "" || p.Tools == nil || len(p.Tools) != 0 {
		t.Fatalf("draft %+v %v", p, err)
	}
	p, err = d.Draft(context.Background(), "x")
	if err != nil || len(p.Name) > 32 || strings.HasSuffix(p.Name, "-") || !agentprofile.ValidName(p.Name) {
		t.Fatalf("draft %+v %v", p, err)
	}
}

// The refusals, each with its code; a refused description calls no model.
func TestDraftRefusals(t *testing.T) {
	boom := errors.New("boom")
	cases := []struct {
		name        string
		models      draftModels
		description string
		code        errcode.Code
	}{
		{"blank", draftModels{llm: llmtest.New()}, " \n ", errcode.CommandInvalidArguments},
		{"too long", draftModels{llm: llmtest.New()}, strings.Repeat("é", subagent.MaxDraftDescription+1), errcode.CommandInvalidArguments},
		{"no default model", draftModels{llm: llmtest.New(), none: true}, "x", errcode.ModelNotConfigured},
		{"no provider", draftModels{llmFail: boom}, "x", errcode.ModelFailed},
		{"refused call", draftModels{llm: llmtest.New(llmtest.Refuse(boom))}, "x", errcode.ModelFailed},
		{"failed stream", draftModels{llm: llmtest.New(llmtest.Fail(boom, false))}, "x", errcode.ModelFailed},
		{"prose", draftModels{llm: llmtest.New(llmtest.Text("Sure! Here it is."))}, "x", errcode.SubagentDraftFailed},
		{"unknown key", draftModels{llm: llmtest.New(llmtest.Text(`{"name": "a", "why": "b"}`))}, "x", errcode.SubagentDraftFailed},
		{"trailing text", draftModels{llm: llmtest.New(llmtest.Text(`{"name": "a"} and more`))}, "x", errcode.SubagentDraftFailed},
		{"empty object", draftModels{llm: llmtest.New(llmtest.Text(`{}`))}, "x", errcode.SubagentDraftFailed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := subagent.NewDrafter(c.models, nil, draftTools).Draft(context.Background(), c.description)
			if got := codeOf(t, err); got != c.code {
				t.Fatalf("code %s, expected %s", got, c.code)
			}
			if c.code == errcode.CommandInvalidArguments && len(c.models.llm.Requests()) != 0 {
				t.Fatal("the model was called")
			}
		})
	}
}

// A description at the limit is drafted; a cancelled draft is the
// cancellation.
func TestDraftLimitAndCancel(t *testing.T) {
	llm := llmtest.New(llmtest.Text(`{"name": "a", "description": "b", "tools": ["notes.read"], "model": "", "prompt": "c"}`))
	d := subagent.NewDrafter(draftModels{llm: llm}, nil, draftTools)
	if _, err := d.Draft(context.Background(), strings.Repeat("é", subagent.MaxDraftDescription)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	llm.Push(llmtest.Text(`{"name": "a"}`))
	if _, err := d.Draft(ctx, "x"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
}
