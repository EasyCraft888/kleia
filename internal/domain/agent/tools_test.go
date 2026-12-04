package agent_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// toolEnv links a real registry and a real core to spy handlers.
type toolEnv struct {
	*commandtest.Env
	registry *registry.Registry
	handlers map[string]*commandtest.Handler
}

func newToolEnv(t *testing.T, deps command.Deps, rules []string, tools ...*commandtest.Handler) *toolEnv {
	t.Helper()
	e := &toolEnv{Env: commandtest.NewEnv(t, deps, rules...), registry: registry.New(), handlers: map[string]*commandtest.Handler{}}
	for _, h := range tools {
		e.handlers[h.Name] = h
		if err := e.registry.Register(e.Wrap(t, h)); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func handler(name string, impact command.Impact, trust command.Trust, text string) *commandtest.Handler {
	h := commandtest.NewHandler(name)
	h.Impact, h.Trust, h.Text = impact, trust, text
	return h
}

func toolResults(t *testing.T, m ports.Message) []ports.ToolResultPart {
	t.Helper()
	if m.Role != ports.RoleTool {
		t.Fatalf("message %s, attendu tool", m.Role)
	}
	var out []ports.ToolResultPart
	for _, p := range m.Parts {
		r, ok := p.(ports.ToolResultPart)
		if !ok {
			t.Fatalf("partie inattendue %#v", p)
		}
		out = append(out, r)
	}
	return out
}

func TestToolCallsAreExecutedAndResultsReinjected(t *testing.T) {
	env := newToolEnv(t, command.Deps{}, []string{"*", "auto"},
		handler("files.read", command.ReadOnly, command.Trusted, "contenu de a.txt"),
		handler("notes.read", command.ReadOnly, command.Trusted, "note du jour"),
	)
	llm := llmtest.New(
		llmtest.Calls("Je regarde.", llmtest.Call("c1", "files.read", `{"path":"a.txt"}`), llmtest.Call("c2", "notes.read", `{}`)),
		llmtest.Text("Here is the summary."),
	)
	a, err := agent.New(llm, env.registry, agent.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conv := &ports.Conversation{ID: "conv"}
	if err := a.Send(context.Background(), conv, "Summarise a.txt and my note"); err != nil {
		t.Fatal(err)
	}

	// user, assistant (text + 2 calls), results, final answer.
	if len(conv.Messages) != 4 {
		t.Fatalf("%d messages", len(conv.Messages))
	}
	if calls := conv.Messages[1].Parts; len(calls) != 3 {
		t.Errorf("message assistant: %d parties", len(calls))
	}
	results := toolResults(t, conv.Messages[2])
	if len(results) != 2 || results[0].CallID != "c1" || results[0].Content != "contenu de a.txt" || results[1].CallID != "c2" || results[0].IsError {
		t.Errorf("results = %+v", results)
	}
	if conversation.Text(conv.Messages[3]) != "Here is the summary." {
		t.Errorf("final answer = %+v", conv.Messages[3])
	}

	// The tools are offered to the model and the results are sent back to it.
	reqs := llm.Requests()
	if len(reqs) != 2 || len(reqs[0].Tools) != 2 || len(reqs[1].Messages) != 3 {
		t.Fatalf("requests = %+v", reqs)
	}
	for name, h := range env.handlers {
		if len(h.Calls()) != 1 {
			t.Errorf("%s run %d times", name, len(h.Calls()))
		}
	}
	if len(env.Journal.Entries()) != 2 {
		t.Error("the calls did not go through the Commands")
	}
}

func TestRefusalIsSentBackWithoutStopping(t *testing.T) {
	env := newToolEnv(t, command.Deps{}, []string{"files.delete", "confirm"},
		handler("files.delete", command.SideEffect, command.Trusted, "deleted"))
	env.Approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		return ports.Decision{Verdict: ports.VerdictRejected, Note: "keep it, archive it instead"}, nil
	}
	llm := llmtest.New(
		llmtest.Calls("", llmtest.Call("c1", "files.delete", `{"path":"a.txt"}`)),
		llmtest.Text("D'accord, je ne le supprime pas."),
	)
	a, _ := agent.New(llm, env.registry, agent.Config{})
	conv := &ports.Conversation{ID: "conv"}
	if err := a.Send(context.Background(), conv, "Supprime a.txt"); err != nil {
		t.Fatal(err)
	}
	results := toolResults(t, conv.Messages[2])
	if len(results) != 1 || !results[0].IsError || !strings.Contains(results[0].Content, "archive it instead") {
		t.Errorf("result = %+v", results)
	}
	if len(env.handlers["files.delete"].Calls()) != 0 {
		t.Error("refused tool was run")
	}
	if llm.Remaining() != 0 || len(conv.Messages) != 4 {
		t.Errorf("the loop stopped after the refusal (%d messages)", len(conv.Messages))
	}
}

func TestUnknownAndForbiddenToolsDoNotStopLoop(t *testing.T) {
	env := newToolEnv(t, command.Deps{}, []string{"email.send", "forbidden"},
		handler("email.send", command.SideEffect, command.Trusted, "sent"))
	llm := llmtest.New(
		llmtest.Calls("", llmtest.Call("c1", "email.send", `{}`), llmtest.Call("c2", "web.hack", `{}`)),
		llmtest.Text("Impossible."),
	)
	a, _ := agent.New(llm, env.registry, agent.Config{})
	conv := &ports.Conversation{ID: "conv"}
	if err := a.Send(context.Background(), conv, "Envoie"); err != nil {
		t.Fatal(err)
	}
	results := toolResults(t, conv.Messages[2])
	if len(results) != 2 || !results[0].IsError || !results[1].IsError {
		t.Errorf("results = %+v", results)
	}
	if req, _ := llm.LastRequest(); len(req.Tools) != 0 {
		t.Errorf("forbidden tool offered: %+v", req.Tools)
	}
}

func TestModelWithoutToolsReceivesNoTools(t *testing.T) {
	env := newToolEnv(t, command.Deps{}, []string{"*", "auto"}, handler("files.read", command.ReadOnly, command.Trusted, "x"))
	llm := llmtest.New(llmtest.Text("ok")).WithCapabilities(ports.Capabilities{Tools: false})
	var signaled bool
	hub := agent.NewHub(func(_ ports.ConversationID, e agent.Event) {
		// The thread's notice names the model (F1-8).
		if notice, ok := e.(agent.Notice); ok && notice.Code == errcode.AgentToolsUnavailable && notice.Params["model"] == "qwen3-8b" {
			signaled = true
		}
	})
	a, _ := agent.New(llm, env.registry, agent.Config{Model: "qwen3-8b"}, agent.WithHub(hub))
	if err := a.Send(context.Background(), &ports.Conversation{}, "?"); err != nil {
		t.Fatal(err)
	}
	if !signaled {
		t.Error("the interface was not told that the model does not handle tools")
	}
	if req, _ := llm.LastRequest(); req.Tools != nil {
		t.Errorf("tools sent to a model without tools: %+v", req.Tools)
	}
}

// A successful result carries its view data to the event and the history;
// a refused one carries none (ADR 0011).
func TestViewDataTravelsOnSuccessOnly(t *testing.T) {
	for name, tc := range map[string]struct {
		rules []string
		want  string
	}{
		"success": {[]string{"*", "auto"}, `{"results":[]}`},
		"refused": {[]string{"*", "forbidden"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			h := handler("websearch.search", command.ReadOnly, command.Untrusted, "No results for go.")
			h.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
				return command.Output{Text: "No results for go.", Data: json.RawMessage(`{"results":[]}`)}, nil
			}
			env := newToolEnv(t, command.Deps{}, tc.rules, h)
			llm := llmtest.New(llmtest.Calls("", llmtest.Call("c1", "websearch.search", `{}`)), llmtest.Text("Done."))
			var finished []agent.ToolCallFinished
			sink := func(_ ports.ConversationID, e agent.Event) {
				if f, ok := e.(agent.ToolCallFinished); ok {
					finished = append(finished, f)
				}
			}
			a, _ := agent.New(llm, env.registry, agent.Config{}, agent.WithHub(agent.NewHub(sink)))
			conv := &ports.Conversation{ID: "conv"}
			if err := a.Send(context.Background(), conv, "Search"); err != nil {
				t.Fatal(err)
			}
			results := toolResults(t, conv.Messages[2])
			if len(finished) != 1 || string(finished[0].Data) != tc.want || string(results[0].Data) != tc.want {
				t.Fatalf("event %+v, result %+v, want data %q", finished, results, tc.want)
			}
		})
	}
}
