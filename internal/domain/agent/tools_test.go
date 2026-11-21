package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// toolEnv relie un vrai registre et un vrai cœur à des handlers espions.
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
		llmtest.Text("Voici le résumé."),
	)
	a, err := agent.New(llm, env.registry, agent.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conv := &ports.Conversation{ID: "conv"}
	if err := a.Send(context.Background(), conv, "Résume a.txt et ma note"); err != nil {
		t.Fatal(err)
	}

	// utilisateur, assistant (texte + 2 appels), résultats, réponse finale.
	if len(conv.Messages) != 4 {
		t.Fatalf("%d messages", len(conv.Messages))
	}
	if calls := conv.Messages[1].Parts; len(calls) != 3 {
		t.Errorf("message assistant : %d parties", len(calls))
	}
	results := toolResults(t, conv.Messages[2])
	if len(results) != 2 || results[0].CallID != "c1" || results[0].Content != "contenu de a.txt" || results[1].CallID != "c2" || results[0].IsError {
		t.Errorf("résultats = %+v", results)
	}
	if conversation.Text(conv.Messages[3]) != "Voici le résumé." {
		t.Errorf("réponse finale = %+v", conv.Messages[3])
	}

	// Les outils sont proposés au modèle et les résultats lui sont renvoyés.
	reqs := llm.Requests()
	if len(reqs) != 2 || len(reqs[0].Tools) != 2 || len(reqs[1].Messages) != 3 {
		t.Fatalf("requêtes = %+v", reqs)
	}
	for name, h := range env.handlers {
		if len(h.Calls()) != 1 {
			t.Errorf("%s exécuté %d fois", name, len(h.Calls()))
		}
	}
	if len(env.Journal.Entries()) != 2 {
		t.Error("les appels ne sont pas passés par les Command")
	}
}

func TestRefusalIsSentBackWithoutStopping(t *testing.T) {
	env := newToolEnv(t, command.Deps{}, []string{"files.delete", "confirm"},
		handler("files.delete", command.SideEffect, command.Trusted, "supprimé"))
	env.Approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		return ports.Decision{Verdict: ports.VerdictRejected, Note: "garde-le, archive-le plutôt"}, nil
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
	if len(results) != 1 || !results[0].IsError || !strings.Contains(results[0].Content, "archive-le plutôt") {
		t.Errorf("résultat = %+v", results)
	}
	if len(env.handlers["files.delete"].Calls()) != 0 {
		t.Error("outil refusé exécuté")
	}
	if llm.Remaining() != 0 || len(conv.Messages) != 4 {
		t.Errorf("la boucle s'est arrêtée après le refus (%d messages)", len(conv.Messages))
	}
}

func TestUnknownAndForbiddenToolsDoNotStopLoop(t *testing.T) {
	env := newToolEnv(t, command.Deps{}, []string{"email.send", "forbidden"},
		handler("email.send", command.SideEffect, command.Trusted, "envoyé"))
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
		t.Errorf("résultats = %+v", results)
	}
	if req, _ := llm.LastRequest(); len(req.Tools) != 0 {
		t.Errorf("outil interdit proposé : %+v", req.Tools)
	}
}

func TestModelWithoutToolsReceivesNoTools(t *testing.T) {
	env := newToolEnv(t, command.Deps{}, []string{"*", "auto"}, handler("files.read", command.ReadOnly, command.Trusted, "x"))
	llm := llmtest.New(llmtest.Text("ok")).WithCapabilities(ports.Capabilities{Tools: false})
	var signaled bool
	hub := agent.NewHub(func(_ ports.ConversationID, e agent.Event) {
		if _, ok := e.(agent.ToolsUnavailable); ok {
			signaled = true
		}
	})
	a, _ := agent.New(llm, env.registry, agent.Config{}, agent.WithHub(hub))
	if err := a.Send(context.Background(), &ports.Conversation{}, "?"); err != nil {
		t.Fatal(err)
	}
	if !signaled {
		t.Error("l'interface n'est pas prévenue que le modèle ne gère pas les outils")
	}
	if req, _ := llm.LastRequest(); req.Tools != nil {
		t.Errorf("outils envoyés à un modèle sans outils : %+v", req.Tools)
	}
}

// The structured result of a successful call reaches the interface and the
// history, never the model; a failed call has none.
func TestResultDataReachesTheInterfaceAndHistory(t *testing.T) {
	ok := commandtest.NewHandler("files.search")
	ok.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
		return command.Output{Text: "a.txt", Data: json.RawMessage(`[{"path":"a.txt"}]`)}, nil
	}
	ko := commandtest.NewHandler("files.read")
	ko.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
		return command.Output{Data: json.RawMessage(`{"partial":true}`)}, errors.New("disk")
	}
	env := newToolEnv(t, command.Deps{}, []string{"*", "auto"}, ok, ko)
	llm := llmtest.New(llmtest.Calls("", llmtest.Call("c1", "files.search", `{}`), llmtest.Call("c2", "files.read", `{}`)), llmtest.Text("Done."))
	var finished []agent.ToolCallFinished
	hub := agent.NewHub(func(_ ports.ConversationID, e agent.Event) {
		if f, isFinished := e.(agent.ToolCallFinished); isFinished {
			finished = append(finished, f)
		}
	})
	a, err := agent.New(llm, env.registry, agent.Config{}, agent.WithHub(hub))
	if err != nil {
		t.Fatal(err)
	}
	conv := &ports.Conversation{ID: "conv"}
	if err := a.Send(context.Background(), conv, "Find a.txt"); err != nil {
		t.Fatal(err)
	}
	results := toolResults(t, conv.Messages[2])
	if len(results) != 2 || string(results[0].Data) != `[{"path":"a.txt"}]` || results[1].Data != nil {
		t.Errorf("results = %+v", results)
	}
	if len(finished) != 2 || string(finished[0].Data) != `[{"path":"a.txt"}]` || finished[1].Data != nil {
		t.Errorf("finished = %+v", finished)
	}
	for _, m := range llm.Requests()[1].Messages {
		for _, p := range m.Parts {
			if r, isResult := p.(ports.ToolResultPart); isResult && strings.Contains(r.Content, "path") {
				t.Errorf("the model received the data: %q", r.Content)
			}
		}
	}
}
