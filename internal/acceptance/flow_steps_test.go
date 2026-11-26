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

// Steps of the taint (E2-5, E3-5), the run (E2-6) and the registry (E2-7,
// E2-8). For the taint along a conversation, a real agent runs with the fake
// LLM and the core's tools.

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

	step(sc, `^a loaded configuration$`, func() {})
	step(sc, `^the model has already called "([^"]+)" once$`, func(ctx context.Context, name string) error {
		if err := world.execute(ctx, name, ""); err != nil {
			return err
		}
		if world.result.Status != command.StatusSuccess {
			return fmt.Errorf("first call: %q", world.result.Status)
		}
		return nil
	})
	step(sc, `^(\d+) validations have been requested$`, func(n int) error {
		if got := len(world.approver.Requests()); got != n {
			return fmt.Errorf("%d validation(s) requested, expected %d", got, n)
		}
		return nil
	})

	// Taint along the conversation.
	step(sc, `^the agent has the core's tools$`, func() error {
		if err := world.build(); err != nil {
			return err
		}
		flow.llm = llmtest.New()
		a, err := agent.New(flow.llm, world.registry, agent.Config{Model: "model"})
		if err != nil {
			return fmt.Errorf("agent: %w", err)
		}
		flow.agent = a
		return nil
	})
	step(sc, `^a tainted conversation reopened from storage$`, func() {
		flow.conv.Contaminated = true
	})
	step(sc, `^the agent handles a message where the model calls "([^"]+)" then answers$`, func(ctx context.Context, name string) error {
		if flow.agent == nil {
			return errors.New("agent not created: add \"the agent has the core's tools\"")
		}
		flow.calls++
		id := fmt.Sprintf("call-%d", flow.calls)
		flow.llm.Push(llmtest.Calls("", llmtest.Call(id, name, `{}`)), llmtest.Text("Done."))
		if err := flow.agent.Send(ctx, flow.conv, "Can you take care of it?"); err != nil {
			return fmt.Errorf("agent: %w", err)
		}
		return nil
	})
	step(sc, `^the agent's conversation is tainted$`, func() error {
		if !flow.conv.Contaminated {
			return errors.New("conversation not tainted")
		}
		return nil
	})
	step(sc, `^the result of "([^"]+)" has an external origin in the history$`, func(name string) error {
		for i, m := range flow.conv.Messages {
			for _, p := range m.Parts {
				call, ok := p.(ports.ToolCallPart)
				if !ok || call.Name != name || i+1 >= len(flow.conv.Messages) {
					continue
				}
				next := flow.conv.Messages[i+1]
				if next.Origin != ports.OriginExternal {
					return fmt.Errorf("result of origin %q, expected %q", next.Origin, ports.OriginExternal)
				}
				for _, rp := range next.Parts {
					if r, ok := rp.(ports.ToolResultPart); ok && r.CallID == call.ID && r.Untrusted {
						return nil
					}
				}
				return errors.New("result not marked untrusted")
			}
		}
		return fmt.Errorf("no call of %q in the history", name)
	})

	// Registry.
	step(sc, `^registering a second tool "([^"]+)" is refused$`, func(name string) error {
		if err := world.build(); err != nil {
			return err
		}
		cmd, err := world.core.Wrap(commandtest.NewHandler(name))
		if err != nil {
			return fmt.Errorf("build: %w", err)
		}
		if err := world.registry.Register(cmd); err == nil {
			return errors.New("duplicate accepted")
		}
		return nil
	})
	step(sc, `^the tools offered to the model are "([^"]*)"$`, func(list string) error {
		if err := world.build(); err != nil {
			return err
		}
		var got []string
		for _, t := range world.registry.Tools(context.Background(), "") {
			got = append(got, t.Name)
		}
		if want := strings.Split(list, ", "); !slices.Equal(got, want) {
			return fmt.Errorf("tools offered %q, expected %q", got, want)
		}
		return nil
	})
	step(sc, `^every registered tool follows its Command's sequence$`, everyToolRunsThroughCommand)
}

// everyToolRunsThroughCommand calls every registered tool and checks the
// observed steps against its effective level: nothing runs without going
// through the Command's validation and journal.
func everyToolRunsThroughCommand(ctx context.Context) error {
	if err := world.build(); err != nil {
		return err
	}
	inv := command.Invocation{Conversation: "conversation", Contaminated: world.contaminated}
	for _, name := range world.registry.Names() {
		before := len(world.log.Steps())
		if _, err := world.registry.Execute(ctx, inv, ports.ToolCall{ID: name, Name: name, Args: json.RawMessage(`{}`)}); err != nil {
			return fmt.Errorf("%s: %w", name, err)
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
			want = []string{"validation", "run of " + name, "journal"}
		case ports.LevelAuto:
			want = []string{"run of " + name, "journal"}
		}
		if got := translateSteps(world.log.Steps()[before:]); !slices.Equal(got, want) {
			return fmt.Errorf("%s (%s): steps %q, expected %q", name, level, got, want)
		}
	}
	return nil
}
