package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// Étapes de contamination (E2-5, E3-5), d'exécution (E2-6) et du registre
// (E2-7, E2-8). Pour la contamination au fil d'une conversation, un vrai
// agent tourne avec le faux LLM et les outils du cœur.

type flowWorld struct {
	llm   *llmtest.LLM
	agent *agent.Agent
	conv  *ports.Conversation
	calls int
}

var flow *flowWorld

func initFlow(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		flow = &flowWorld{conv: &ports.Conversation{ID: "conversation"}}
		return ctx, nil
	})

	sc.Step(`^une configuration chargée$`, func() {})
	sc.Step(`^le modèle a déjà appelé "([^"]+)" une fois$`, func(ctx context.Context, name string) error {
		if err := world.execute(ctx, name, ""); err != nil {
			return err
		}
		if world.result.Status != command.StatusSuccess {
			return fmt.Errorf("premier appel : %q", world.result.Status)
		}
		return nil
	})
	sc.Step(`^(\d+) validations ont été demandées$`, func(n int) error {
		if got := len(world.approver.Requests()); got != n {
			return fmt.Errorf("%d validation(s) demandée(s), attendu %d", got, n)
		}
		return nil
	})

	// Contamination au fil de la conversation.
	sc.Step(`^l'agent dispose des outils du cœur$`, func() error {
		if err := world.build(); err != nil {
			return err
		}
		flow.llm = llmtest.New()
		a, err := agent.New(flow.llm, world.registry, agent.Config{Model: "modèle"})
		if err != nil {
			return fmt.Errorf("agent : %w", err)
		}
		flow.agent = a
		return nil
	})
	sc.Step(`^une conversation contaminée rouverte depuis le stockage$`, func() {
		flow.conv.Contaminated = true
	})
	sc.Step(`^l'agent traite un message où le modèle appelle "([^"]+)" puis répond$`, func(ctx context.Context, name string) error {
		if flow.agent == nil {
			return errors.New("agent non créé : ajouter « l'agent dispose des outils du cœur »")
		}
		flow.calls++
		id := fmt.Sprintf("appel-%d", flow.calls)
		flow.llm.Push(llmtest.Calls("", llmtest.Call(id, name, `{}`)), llmtest.Text("C'est fait."))
		if err := flow.agent.Send(ctx, flow.conv, "Peux-tu t'en occuper ?"); err != nil {
			return fmt.Errorf("agent : %w", err)
		}
		return nil
	})
	sc.Step(`^la conversation de l'agent est contaminée$`, func() error {
		if !flow.conv.Contaminated {
			return errors.New("conversation non contaminée")
		}
		return nil
	})
	sc.Step(`^le résultat de "([^"]+)" est d'origine externe dans l'historique$`, func(name string) error {
		for i, m := range flow.conv.Messages {
			for _, p := range m.Parts {
				call, ok := p.(ports.ToolCallPart)
				if !ok || call.Name != name || i+1 >= len(flow.conv.Messages) {
					continue
				}
				next := flow.conv.Messages[i+1]
				if next.Origin != ports.OriginExternal {
					return fmt.Errorf("résultat d'origine %q, attendu %q", next.Origin, ports.OriginExternal)
				}
				for _, rp := range next.Parts {
					if r, ok := rp.(ports.ToolResultPart); ok && r.CallID == call.ID && r.Untrusted {
						return nil
					}
				}
				return errors.New("résultat non marqué non fiable")
			}
		}
		return fmt.Errorf("aucun appel de %q dans l'historique", name)
	})

	// Registre.
	sc.Step(`^l'enregistrement d'un second outil "([^"]+)" est refusé$`, func(name string) error {
		if err := world.build(); err != nil {
			return err
		}
		cmd, err := world.core.Wrap(commandtest.NewHandler(name))
		if err != nil {
			return fmt.Errorf("construction : %w", err)
		}
		if err := world.registry.Register(cmd); err == nil {
			return errors.New("doublon accepté")
		}
		return nil
	})
	sc.Step(`^les outils proposés au modèle sont "([^"]*)"$`, func(list string) error {
		if err := world.build(); err != nil {
			return err
		}
		var got []string
		for _, t := range world.registry.Tools() {
			got = append(got, t.Name)
		}
		if want := strings.Split(list, ", "); !slices.Equal(got, want) {
			return fmt.Errorf("outils proposés %q, attendu %q", got, want)
		}
		return nil
	})
	sc.Step(`^chaque outil enregistré suit le déroulé de sa Command$`, everyToolRunsThroughCommand)
}

// everyToolRunsThroughCommand appelle chaque outil enregistré et vérifie les
// étapes observées selon son niveau effectif : rien ne s'exécute sans passer
// par la validation et le journal de la Command.
func everyToolRunsThroughCommand(ctx context.Context) error {
	if err := world.build(); err != nil {
		return err
	}
	inv := command.Invocation{Conversation: "conversation", Contaminated: world.contaminated}
	for _, name := range world.registry.Names() {
		before := len(world.log.Steps())
		if _, err := world.registry.Execute(ctx, inv, ports.ToolCall{ID: name, Name: name, Args: json.RawMessage(`{}`)}); err != nil {
			return fmt.Errorf("%s : %w", name, err)
		}
		h := world.handlers[name]
		level := world.core.Policy().Resolve(policy.Call{
			Tool: name, SideEffect: h.Impact == command.SideEffect, Contaminated: world.contaminated,
		}).Level
		var want []string
		switch level {
		case ports.LevelForbidden:
			want = []string{"journal"}
		case ports.LevelConfirm:
			want = []string{"validation", "exécution de " + name, "journal"}
		case ports.LevelAuto:
			want = []string{"exécution de " + name, "journal"}
		}
		if got := translateSteps(world.log.Steps()[before:]); !slices.Equal(got, want) {
			return fmt.Errorf("%s (%s) : étapes %q, attendu %q", name, level, got, want)
		}
	}
	return nil
}
