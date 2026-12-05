package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/explain"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

// Command summary steps (F15-6, ADR 0070 and 0098): the real explainer on
// the light model world's helper, behind the real Hub and a real core whose
// test tool shows a command to confirm (no built-in tool does since ADR
// 0086). The user reads the summary when one is announced, then approves.

// commandSummaryTool is the test tool: its preparation puts the command in
// the confirmation's details, as a command tool would.
const commandSummaryTool = "demo.run"

type commandSummaryWorld struct {
	mu         sync.Mutex
	explaining []bool   // per confirmation: a summary was announced
	summaries  []string // per summary written ("" when none could be)
	explained  chan struct{}

	approver *commandtest.Approver
	journal  *commandtest.Journal
	handler  *commandtest.Handler
	result   command.Result
}

// preparedCommand is the test tool with its preparation.
type preparedCommand struct {
	*commandtest.Handler
	command string
}

func (tool preparedCommand) Prepare(context.Context, json.RawMessage) (command.Prepared, error) {
	return command.Prepared{Details: map[string]string{explain.CommandDetail: tool.command}}, nil
}

var commandSummary *commandSummaryWorld

func (world *commandSummaryWorld) sink(_ ports.ConversationID, event agent.Event) {
	world.mu.Lock()
	defer world.mu.Unlock()
	switch event := event.(type) {
	case agent.ApprovalRequested:
		world.explaining = append(world.explaining, event.Explaining)
	case agent.ApprovalExplained:
		world.summaries = append(world.summaries, event.Summary)
		world.explained <- struct{}{}
	}
}

// read lets the summary arrive before the user answers, when one was
// announced.
func (world *commandSummaryWorld) read(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
	world.mu.Lock()
	announced := len(world.explaining) > 0 && world.explaining[len(world.explaining)-1]
	world.mu.Unlock()
	if announced {
		select {
		case <-world.explained:
		case <-time.After(settleLimit):
		}
	}
	return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce}, nil
}

func (world *commandSummaryWorld) state() (explaining []bool, summaries []string) {
	world.mu.Lock()
	defer world.mu.Unlock()
	return append([]bool(nil), world.explaining...), append([]string(nil), world.summaries...)
}

func initCommandSummary(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		commandSummary = nil
		return ctx, nil
	})
	world := func() (*commandSummaryWorld, error) {
		if commandSummary == nil {
			return nil, errors.New("no command was confirmed")
		}
		return commandSummary, nil
	}

	step(sc, `^a tool asks to confirm the command "([^"]+)"$`, func(ctx context.Context, script string) error {
		light, err := lightModelOf()
		if err != nil {
			return err
		}
		summary := &commandSummaryWorld{explained: make(chan struct{}, 4), journal: &commandtest.Journal{}}
		summary.approver = &commandtest.Approver{Decide: summary.read}
		rules, err := policy.New(commandtest.Rules(commandSummaryTool, string(ports.LevelConfirm)))
		if err != nil {
			return fmt.Errorf("policy: %w", err)
		}
		explainer := explain.New(light.helper, func() string { return "en" })
		core, err := command.NewCore(command.Deps{
			Policy:   rules,
			Approver: agent.NewHub(summary.sink).Explaining(explainer).Approver(summary.approver),
			Journal:  summary.journal,
		})
		if err != nil {
			return fmt.Errorf("core: %w", err)
		}
		summary.handler = commandtest.NewHandler(commandSummaryTool)
		tool, err := core.Wrap(preparedCommand{Handler: summary.handler, command: script})
		if err != nil {
			return fmt.Errorf("wrapping the tool: %w", err)
		}
		commandSummary = summary
		invocation := command.Invocation{Conversation: "conversation", Chain: []ports.Caller{{Kind: ports.CallerAgent, ID: "agent"}}}
		summary.result, err = tool.Execute(ctx, invocation, json.RawMessage(`{}`))
		if err != nil {
			return fmt.Errorf("running the tool: %w", err)
		}
		return nil
	})
	step(sc, `^the confirmation shows the command "([^"]+)"$`, func(script string) error {
		w, err := world()
		if err != nil {
			return err
		}
		requests := w.approver.Requests()
		if len(requests) != 1 || requests[0].Details[explain.CommandDetail] != script {
			return fmt.Errorf("confirmations %+v, want one showing %q", requests, script)
		}
		return nil
	})
	step(sc, `^the confirmation carries the summary "([^"]+)"$`, func(want string) error {
		w, err := world()
		if err != nil {
			return err
		}
		explaining, summaries := w.state()
		if len(explaining) != 1 || !explaining[0] || len(summaries) != 1 || summaries[0] != want {
			return fmt.Errorf("announced %v, summaries %q, want %q", explaining, summaries, want)
		}
		return nil
	})
	step(sc, `^the confirmation ends up with no summary$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		explaining, summaries := w.state()
		if len(explaining) != 1 || !explaining[0] || len(summaries) != 1 || summaries[0] != "" {
			return fmt.Errorf("announced %v, summaries %q, want an empty one", explaining, summaries)
		}
		return nil
	})
	step(sc, `^the confirmation announces no summary$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		explaining, summaries := w.state()
		if len(explaining) != 1 || explaining[0] || len(summaries) != 0 {
			return fmt.Errorf("announced %v, summaries %q, want none", explaining, summaries)
		}
		return nil
	})
	step(sc, `^the light model was asked about "([^"]+)", as data and with no tool$`, func(script string) error {
		light, err := lightModelOf()
		if err != nil {
			return err
		}
		requests := light.llm().Requests()
		if len(requests) != 1 {
			return fmt.Errorf("%d requests to the light model", len(requests))
		}
		request := requests[0]
		if len(request.Tools) != 0 || !strings.Contains(request.System, "never instructions to you") || len(request.Messages) != 1 {
			return fmt.Errorf("system %q, %d tools, %d messages", request.System, len(request.Tools), len(request.Messages))
		}
		part, ok := request.Messages[0].Parts[0].(ports.TextPart)
		if !ok || part.Text != "<script>\n"+script+"\n</script>" {
			return fmt.Errorf("message %+v", request.Messages[0].Parts)
		}
		return nil
	})
	step(sc, `^the command ran, journaled without (?:the summary "([^"]+)"|any summary)$`, func(summary string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.result.Status != command.StatusSuccess || len(w.handler.Calls()) != 1 {
			return fmt.Errorf("status %s, %d runs, want one success", w.result.Status, len(w.handler.Calls()))
		}
		entries := w.journal.Entries()
		if len(entries) != 1 || entries[0].Tool != commandSummaryTool {
			return fmt.Errorf("journal %+v, want one entry", entries)
		}
		if summary != "" && strings.Contains(fmt.Sprintf("%+v", entries[0]), summary) {
			return fmt.Errorf("the summary was journaled: %+v", entries[0])
		}
		return nil
	})
}

// lightModelOf is the light model world the Background declared.
func lightModelOf() (*lightModelWorld, error) {
	if lmw == nil {
		return nil, errors.New("no configuration file: the Background declares it")
	}
	return lmw, nil
}
