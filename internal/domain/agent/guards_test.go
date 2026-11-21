package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

func TestTurnLimitStopsLoop(t *testing.T) {
	env := newToolEnv(t, command.Deps{}, []string{"*", "auto"}, handler("files.read", command.ReadOnly, command.Trusted, "x"))
	llm := llmtest.New()
	for range 10 {
		llm.Push(llmtest.Calls("", llmtest.Call("c", "files.read", `{}`)))
	}
	a, _ := agent.New(llm, env.registry, agent.Config{MaxTurns: 3})
	conv := &ports.Conversation{}
	err := a.Send(context.Background(), conv, "boucle")
	var limit *agent.TurnLimitError
	if !errors.Is(err, agent.ErrTurnLimit) || !errors.As(err, &limit) || limit.Max != 3 {
		t.Fatalf("erreur = %v", err)
	}
	if !strings.Contains(err.Error(), "3 tours") {
		t.Errorf("message peu clair : %q", err)
	}
	if n := len(llm.Requests()); n != 3 {
		t.Errorf("%d appels au modèle, attendu 3", n)
	}
	// L'historique reste valide : chaque appel d'outil a son résultat.
	if last := conv.Messages[len(conv.Messages)-1]; last.Role != ports.RoleTool {
		t.Errorf("dernier message : %s", last.Role)
	}
}

func TestDefaultTurnLimit(t *testing.T) {
	env := newToolEnv(t, command.Deps{}, []string{"*", "auto"}, handler("files.read", command.ReadOnly, command.Trusted, "x"))
	llm := llmtest.New()
	for range agent.DefaultMaxTurns + 5 {
		llm.Push(llmtest.Calls("", llmtest.Call("c", "files.read", `{}`)))
	}
	a, _ := agent.New(llm, env.registry, agent.Config{})
	if err := a.Send(context.Background(), &ports.Conversation{}, "boucle"); !errors.Is(err, agent.ErrTurnLimit) {
		t.Fatalf("erreur = %v", err)
	}
	if n := len(llm.Requests()); n != agent.DefaultMaxTurns {
		t.Errorf("%d appels", n)
	}
}

func TestCancellationInterruptsModelCall(t *testing.T) {
	llm := llmtest.New(llmtest.Hang(ports.TextDelta{Text: "Je réfléch"}))
	a, _ := agent.New(llm, nil, agent.Config{})
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	conv := &ports.Conversation{}

	start := time.Now()
	err := a.Send(ctx, conv, "?")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("erreur = %v", err)
	}
	if time.Since(start) > time.Second {
		t.Error("annulation trop lente")
	}
	if len(conv.Messages) != 1 {
		t.Errorf("une réponse interrompue ne doit pas être ajoutée : %d messages", len(conv.Messages))
	}
}

func TestCancellationInterruptsRunningTool(t *testing.T) {
	slow := handler("files.search", command.ReadOnly, command.Trusted, "")
	started := make(chan struct{})
	slow.Fn = func(ctx context.Context, _ json.RawMessage) (command.Output, error) {
		close(started)
		<-ctx.Done()
		return command.Output{}, ctx.Err()
	}
	never := handler("files.read", command.ReadOnly, command.Trusted, "x")
	env := newToolEnv(t, command.Deps{}, []string{"*", "auto"}, slow, never)
	llm := llmtest.New(llmtest.Calls("", llmtest.Call("c1", "files.search", `{}`), llmtest.Call("c2", "files.read", `{}`)))
	a, _ := agent.New(llm, env.registry, agent.Config{})
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-started; cancel() }()

	conv := &ports.Conversation{ID: "c"}
	if err := a.Send(ctx, conv, "cherche"); !errors.Is(err, context.Canceled) {
		t.Fatalf("erreur = %v", err)
	}
	if len(never.Calls()) != 0 {
		t.Error("un outil a été lancé après l'annulation")
	}
	results := toolResults(t, conv.Messages[len(conv.Messages)-1])
	if len(results) != 2 || !results[0].IsError || !results[1].IsError {
		t.Errorf("résultats = %+v", results)
	}
	if entries := env.Journal.Entries(); len(entries) != 1 || entries[0].Outcome != ports.OutcomeCancelled {
		t.Errorf("journal = %+v", entries)
	}
}
