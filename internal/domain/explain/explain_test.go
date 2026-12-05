package explain_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/domain/explain"
	"github.com/easycraft/kleia/internal/domain/lightmodel"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// models serve the light model for every provider and record which were
// asked.
type models struct {
	mu    sync.Mutex
	llm   *llmtest.LLM
	asked []string
}

func (fake *models) LLM(provider, model string) (ports.LLM, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.asked = append(fake.asked, provider+"/"+model)
	if fake.llm == nil {
		return nil, errors.New("no provider")
	}
	return fake.llm, nil
}

type usage struct {
	mu    sync.Mutex
	calls int
}

func (fake *usage) Price(string, string, ports.Usage) (float64, bool, bool) { return 0, true, false }

func (fake *usage) Record(_ context.Context, conversation ports.ConversationID, _, _ string, _ ports.Usage) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if conversation != "" {
		panic("a summary belongs to no conversation")
	}
	fake.calls++
	return nil
}

func request(script string) ports.ApprovalRequest {
	return ports.ApprovalRequest{ID: "a1", Tool: "demo.run", Details: map[string]string{"command": script}}
}

func language(code string) func() string { return func() string { return code } }

// lightModel is the settings of a chosen light model, its command
// summaries switch set to summaries (nil: absent).
func lightModel(summaries *bool) ports.Settings {
	return ports.Settings{
		DefaultModel: "anthropic/claude",
		Providers:    []ports.ProviderConfig{{ID: "lmstudio", Kind: "openai"}},
		LightModel: ports.LightModelSettings{
			CapabilityChoice: ports.CapabilityChoice{Provider: "lmstudio", Model: "qwen3-4b"},
			CommandSummaries: summaries,
		},
	}
}

func turned(on bool) *bool { return &on }

func explainer(settings ports.Settings, fake *models, recorded *usage, code string) *explain.Explainer {
	deps := lightmodel.Deps{Settings: func() ports.Settings { return settings }, Models: fake}
	if recorded != nil {
		deps.Usage = recorded
	}
	return explain.New(lightmodel.New(deps), language(code))
}

func TestExplainSummarizesWithTheLightModel(t *testing.T) {
	llm := llmtest.New(llmtest.Text("Lists the files\n of ", "`~/Downloads`."))
	fake := &models{llm: llm}
	recorded := &usage{}
	summary, ok := explainer(lightModel(turned(true)), fake, recorded, "en").Explain(context.Background(), request("ls ~/Downloads"))
	if !ok || summary != "Lists the files of ~/Downloads." {
		t.Fatalf("summary %q, %v", summary, ok)
	}
	if len(fake.asked) != 1 || fake.asked[0] != "lmstudio/qwen3-4b" {
		t.Fatalf("models asked %v, want the light model alone", fake.asked)
	}
	requests := llm.Requests()
	if len(requests) != 1 || len(requests[0].Tools) != 0 || !strings.Contains(requests[0].System, "in English") ||
		requests[0].MaxTokens != lightmodel.MaxAnswerTokens {
		t.Fatalf("requests %+v", requests)
	}
	text := requests[0].Messages[0].Parts[0].(ports.TextPart).Text
	if text != "<script>\nls ~/Downloads\n</script>" {
		t.Fatalf("script not sent as data: %q", text)
	}
	if recorded.calls != 1 {
		t.Fatalf("usage recorded %d times, want once", recorded.calls)
	}
}

func TestExplainSpeaksTheUsersLanguage(t *testing.T) {
	llm := llmtest.New(llmtest.Text("Liste les fichiers."))
	if _, ok := explainer(lightModel(turned(true)), &models{llm: llm}, nil, "fr").Explain(context.Background(), request("ls")); !ok {
		t.Fatal("no summary")
	}
	if !strings.Contains(llm.Requests()[0].System, "in French") {
		t.Fatal("not in French")
	}
}

func TestExplainsFollowsTheLightModelSwitch(t *testing.T) {
	for name, testCase := range map[string]struct {
		settings ports.Settings
		script   string
		want     bool
	}{
		"switched on":       {lightModel(turned(true)), "ls", true},
		"switched off":      {lightModel(turned(false)), "ls", false},
		"switch absent":     {lightModel(nil), "ls", false},
		"no light model":    {ports.Settings{DefaultModel: "anthropic/claude", LightModel: ports.LightModelSettings{CommandSummaries: turned(true)}}, "ls", false},
		"no command":        {lightModel(turned(true)), "  ", false},
		"no command detail": {lightModel(turned(true)), "", false},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &models{llm: llmtest.New(llmtest.Text("x"))}
			if got := explainer(testCase.settings, fake, nil, "en").Explains(request(testCase.script)); got != testCase.want {
				t.Fatalf("Explains = %v, want %v", got, testCase.want)
			}
		})
	}
}

func TestExplainSaysNothing(t *testing.T) {
	for name, testCase := range map[string]struct {
		settings ports.Settings
		models   *models
		script   string
	}{
		"turned off":     {lightModel(turned(false)), &models{llm: llmtest.New(llmtest.Text("x"))}, "ls"},
		"no light model": {ports.Settings{DefaultModel: "anthropic/claude"}, &models{llm: llmtest.New(llmtest.Text("x"))}, "ls"},
		"no command":     {lightModel(turned(true)), &models{llm: llmtest.New(llmtest.Text("x"))}, "  "},
		"no provider":    {lightModel(turned(true)), &models{}, "ls"},
		"refused":        {lightModel(turned(true)), &models{llm: llmtest.New(llmtest.Refuse(errors.New("down")))}, "ls"},
		"stream failed":  {lightModel(turned(true)), &models{llm: llmtest.New(llmtest.Fail(errors.New("down"), false))}, "ls"},
		"empty answer":   {lightModel(turned(true)), &models{llm: llmtest.New(llmtest.Text("  \n"))}, "ls"},
	} {
		t.Run(name, func(t *testing.T) {
			if summary, ok := explainer(testCase.settings, testCase.models, nil, "en").Explain(context.Background(), request(testCase.script)); ok {
				t.Fatalf("summary %q", summary)
			}
		})
	}
}

func TestExplainStopsWhenTheUserAnswers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	fake := &models{llm: llmtest.New(llmtest.Hang())}
	if _, ok := explainer(lightModel(turned(true)), fake, nil, "en").Explain(ctx, request("ls")); ok {
		t.Fatal("summary after the answer")
	}
}

func TestExplainCutsALongSummary(t *testing.T) {
	fake := &models{llm: llmtest.New(llmtest.Text(strings.Repeat("word ", 200)))}
	summary, ok := explainer(lightModel(turned(true)), fake, nil, "en").Explain(context.Background(), request("ls"))
	if !ok || utf8.RuneCountInString(summary) != explain.MaxSummary || !strings.HasSuffix(summary, "…") {
		t.Fatalf("summary of %d characters: %q", utf8.RuneCountInString(summary), summary)
	}
}
