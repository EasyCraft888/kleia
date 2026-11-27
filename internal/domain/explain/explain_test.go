package explain_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/domain/explain"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

type models struct {
	available []session.ModelInfo
	def       *session.Model
	llm       *llmtest.LLM
	asked     []session.Model
}

func (m *models) Available() []session.ModelInfo { return m.available }

func (m *models) LLM(provider, model string) (ports.LLM, error) {
	m.asked = append(m.asked, session.Model{Provider: provider, Model: model})
	if m.llm == nil {
		return nil, errors.New("no provider")
	}
	return m.llm, nil
}

func (m *models) Default() (session.Model, bool) {
	if m.def == nil {
		return session.Model{}, false
	}
	return *m.def, true
}

type usage struct {
	mu    sync.Mutex
	calls int
}

func (u *usage) Price(string, string, ports.Usage) (float64, bool, bool) { return 0, true, false }

func (u *usage) Record(_ context.Context, conv ports.ConversationID, _, _ string, _ ports.Usage) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if conv != "" {
		panic("a summary belongs to no conversation")
	}
	u.calls++
	return nil
}

func request(script string) ports.ApprovalRequest {
	return ports.ApprovalRequest{ID: "a1", Tool: "bash.run", Details: map[string]string{"command": script}}
}

func on() bool { return true }

func lang(l string) func() string { return func() string { return l } }

func TestExplainSummarizesWithTheDefaultModel(t *testing.T) {
	llm := llmtest.New(llmtest.Text("Lists the files\n of ", "`~/Downloads`."))
	m := &models{def: &session.Model{Provider: "anthropic", Model: "claude"}, llm: llm}
	u := &usage{}
	summary, ok := explain.New(m, u, on, lang("en")).Explain(context.Background(), request("ls ~/Downloads"))
	if !ok || summary != "Lists the files of ~/Downloads." {
		t.Fatalf("summary %q, %v", summary, ok)
	}
	reqs := llm.Requests()
	if len(reqs) != 1 || len(reqs[0].Tools) != 0 || !strings.Contains(reqs[0].System, "in English") {
		t.Fatalf("requests %+v", reqs)
	}
	text := reqs[0].Messages[0].Parts[0].(ports.TextPart).Text
	if !strings.Contains(text, "<script>\nls ~/Downloads\n</script>") {
		t.Fatalf("script not sent as data: %q", text)
	}
	if u.calls != 1 {
		t.Fatalf("usage recorded %d times", u.calls)
	}
}

func TestExplainPrefersALocalModelAndTheUsersLanguage(t *testing.T) {
	llm := llmtest.New(llmtest.Text("Liste les fichiers."))
	local := session.ModelInfo{Model: session.Model{Provider: "ollama", Model: "llama"}, Local: true}
	m := &models{available: []session.ModelInfo{{Model: session.Model{Provider: "openai", Model: "gpt"}}, local},
		def: &session.Model{Provider: "openai", Model: "gpt"}, llm: llm}
	if _, ok := explain.New(m, nil, on, lang("fr")).Explain(context.Background(), request("ls")); !ok {
		t.Fatal("no summary")
	}
	if m.asked[0] != local.Model {
		t.Fatalf("model %v, want the local one", m.asked)
	}
	if !strings.Contains(llm.Requests()[0].System, "in French") {
		t.Fatal("not in French")
	}
}

func TestExplainSaysNothing(t *testing.T) {
	def := &session.Model{Provider: "p", Model: "m"}
	for name, c := range map[string]struct {
		models  *models
		enabled func() bool
		script  string
	}{
		"turned off":    {models: &models{def: def, llm: llmtest.New(llmtest.Text("x"))}, enabled: func() bool { return false }, script: "ls"},
		"no command":    {models: &models{def: def, llm: llmtest.New(llmtest.Text("x"))}, enabled: on, script: "  "},
		"no model":      {models: &models{}, enabled: on, script: "ls"},
		"no provider":   {models: &models{def: def}, enabled: on, script: "ls"},
		"refused":       {models: &models{def: def, llm: llmtest.New(llmtest.Refuse(errors.New("down")))}, enabled: on, script: "ls"},
		"stream failed": {models: &models{def: def, llm: llmtest.New(llmtest.Fail(errors.New("down"), false))}, enabled: on, script: "ls"},
		"empty answer":  {models: &models{def: def, llm: llmtest.New(llmtest.Text("  \n"))}, enabled: on, script: "ls"},
	} {
		t.Run(name, func(t *testing.T) {
			if s, ok := explain.New(c.models, nil, c.enabled, lang("en")).Explain(context.Background(), request(c.script)); ok {
				t.Fatalf("summary %q", s)
			}
		})
	}
}

func TestExplainStopsWhenTheUserAnswers(t *testing.T) {
	m := &models{def: &session.Model{Provider: "p", Model: "m"}, llm: llmtest.New(llmtest.Hang())}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := explain.New(m, nil, on, lang("en")).Explain(ctx, request("ls")); ok {
		t.Fatal("summary after the answer")
	}
}

func TestExplainCutsALongSummary(t *testing.T) {
	m := &models{def: &session.Model{Provider: "p", Model: "m"}, llm: llmtest.New(llmtest.Text(strings.Repeat("word ", 200)))}
	summary, ok := explain.New(m, nil, on, lang("en")).Explain(context.Background(), request("ls"))
	if !ok || utf8.RuneCountInString(summary) != explain.MaxSummary || !strings.HasSuffix(summary, "…") {
		t.Fatalf("summary of %d characters: %q", utf8.RuneCountInString(summary), summary)
	}
}
