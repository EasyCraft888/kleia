package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/modules/builtin"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Steps of the readable tool activity (F1-8).
//
// The conversation is the one of the failed-turn steps (recovery world): the
// chat service of the Wails boundary over a session Manager, the real SQLite
// store, the fake LLM of the agent steps and the shared world's core. The
// tools are the shared world's (commandtest handlers); a built-in one
// declares its object through command.Spec.Activity.
//
// The checks read what crosses the Wails boundary, as JSON: the events
// built by wails.NewAgentEvent and the conversation returned by
// ChatService.Open. That JSON is the contract the interface reads.

// activityCall is a tool call as the interface receives it: in the
// tool_call_started event, or in a reopened answer.
type activityCall struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Known  bool   `json:"known"`
	Object string `json:"object"`
}

// activityPart is a piece of a reopened answer, in the order it happened: a
// text, or a tool call named by its id.
type activityPart struct {
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	CallID string `json:"callId"`
}

// activityEvent is an event of the conversation as the interface receives
// it.
type activityEvent struct {
	Kind     string        `json:"kind"`
	ToolCall *activityCall `json:"toolCall"`
	Notice   *struct {
		Code   string            `json:"code"`
		Params map[string]string `json:"params"`
	} `json:"notice"`
}

// activityMessage is a message of a reopened conversation.
type activityMessage struct {
	Role      string         `json:"role"`
	ToolCalls []activityCall `json:"toolCalls"`
	Parts     []activityPart `json:"parts"`
}

// activityState is the reopened conversation of the scenario, as JSON.
var activityState struct {
	opened []activityMessage
}

// activityEvents decodes the events the interface received.
func activityEvents() ([]activityEvent, error) {
	events := recoveryState.received()
	decoded := make([]activityEvent, 0, len(events))
	for _, event := range events {
		encoded, err := json.Marshal(event)
		if err != nil {
			return nil, fmt.Errorf("encoding the event %+v: %w", event, err)
		}
		var read activityEvent
		if err := json.Unmarshal(encoded, &read); err != nil {
			return nil, fmt.Errorf("decoding the event %s: %w", encoded, err)
		}
		decoded = append(decoded, read)
	}
	return decoded, nil
}

// startedCall is the tool_call_started event of the call to name, as JSON.
func startedCall(name string) (activityCall, error) {
	events, err := activityEvents()
	if err != nil {
		return activityCall{}, err
	}
	for _, event := range events {
		if event.Kind == "tool_call_started" && event.ToolCall != nil && event.ToolCall.Name == name {
			return *event.ToolCall, nil
		}
	}
	return activityCall{}, fmt.Errorf("the interface was told of no call to %q", name)
}

// expectStartedOn checks that the call to name started as a tool Kleia knows,
// on this object.
func expectStartedOn(name, object string) error {
	call, err := startedCall(name)
	if err != nil {
		return err
	}
	if !call.Known || call.Object != object {
		return fmt.Errorf("the call to %q started with known %v and the object %q, expected a known tool on the object %q",
			name, call.Known, call.Object, object)
	}
	return nil
}

// describePart writes a part of a reopened answer as the scenarios do:
// "text | …", "tool | <name>, on "<object>"", "tool | <name>, with no object"
// or "tool | <name>, a tool Kleia does not know".
func describePart(part activityPart, calls map[string]activityCall) string {
	if part.Kind != "tool" {
		return part.Kind + " | " + part.Text
	}
	call, ok := calls[part.CallID]
	switch {
	case !ok:
		return fmt.Sprintf("tool | the unknown call %q", part.CallID)
	case !call.Known:
		return "tool | " + call.Name + ", a tool Kleia does not know"
	case call.Object == "":
		return "tool | " + call.Name + ", with no object"
	default:
		return fmt.Sprintf("tool | %s, on %q", call.Name, call.Object)
	}
}

func initToolActivity(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		activityState.opened = nil
		return ctx, nil
	})

	// The tools.
	step(sc, `^the tool "([^"]+)" reads its argument "([^"]+)" as its object$`, func(name, argument string) error {
		handler, err := world.handler(name)
		if err != nil {
			return err
		}
		handler.Activity = &command.Activity{Object: argument}
		if handler.Schema == "" {
			// The object is one of the tool's own arguments: a string.
			handler.Schema = fmt.Sprintf(`{"type":"object","properties":{%q:{"type":"string"}}}`, argument)
		}
		return nil
	})
	// A tool of an MCP server, a plugin or the toolkit: it declares no object.
	step(sc, `^a tool "([^"]+)" Kleia does not know$`, func(name string) error {
		if _, exists := world.handlers[name]; exists {
			return fmt.Errorf("tool %q declared twice", name)
		}
		world.handlers[name] = commandtest.NewHandler(name)
		world.order = append(world.order, name)
		return nil
	})

	// The model.
	step(sc, `^the model calls "([^"]+)" with the subject "([^"]+)" written (\d+) times, then answers "([^"]*)"$`,
		func(name, piece string, count int, answer string) error {
			arguments, err := json.Marshal(map[string]string{"to": "claire@example.com", "subject": strings.Repeat(piece, count)})
			if err != nil {
				return fmt.Errorf("arguments: %w", err)
			}
			agentState.turns = []llmtest.Turn{
				llmtest.Calls("", llmtest.Call("call-1-1", name, string(arguments))),
				llmtest.Text(answer),
			}
			return nil
		})
	step(sc, `^the conversation talks to the model "([^"]+)", which cannot use tools$`, func(model string) error {
		if recoveryState.service != nil {
			return errors.New("the conversation was already sent a message")
		}
		recoveryState.provider, recoveryState.model, recoveryState.toolsOff = "anthropic", model, true
		return nil
	})

	// A restart: a new registry, where the module is switched off, and a new
	// chat service over the same conversations.
	step(sc, `^Kleia was restarted with the module "([^"]+)" switched off$`, func(id string) error {
		recovery := recoveryState
		if recovery.service == nil || world.core == nil {
			return errors.New("no message sent")
		}
		var commands []*command.Command
		for _, name := range world.order {
			if !strings.HasPrefix(name, id+".") {
				continue
			}
			wrapped, err := world.core.Wrap(world.handlers[name])
			if err != nil {
				return fmt.Errorf("tool %s: %w", name, err)
			}
			commands = append(commands, wrapped)
		}
		restarted := registry.New()
		manifest := module.Manifest{ID: id, ConfigSchema: json.RawMessage(`{"type":"object"}`), EnabledByDefault: true}
		settings := ports.Settings{Modules: map[string]ports.ModuleConfig{id: {Enabled: false}}}
		if err := builtin.New(restarted, builtin.Module{Manifest: manifest, Commands: commands}).Apply(settings); err != nil {
			return fmt.Errorf("switching the module %s off: %w", id, err)
		}
		if names := restarted.Names(); len(names) > 0 {
			return fmt.Errorf("the module %s is switched off, yet the tools %v are registered", id, names)
		}
		recovery.service = wails.NewChatService(recovery.manager, recovery.store, nil, nil, nil, wails.WithToolActivities(restarted))
		return nil
	})

	step(sc, `^the user reopens the conversation$`, func(ctx context.Context) error {
		recovery := recoveryState
		if recovery.service == nil {
			return errors.New("no message sent")
		}
		opened, err := recovery.service.Open(ctx, recoveryID)
		if err != nil {
			return fmt.Errorf("reopening: %w", err)
		}
		encoded, err := json.Marshal(opened.Messages)
		if err != nil {
			return fmt.Errorf("encoding the conversation: %w", err)
		}
		if err := json.Unmarshal(encoded, &activityState.opened); err != nil {
			return fmt.Errorf("decoding the conversation %s: %w", encoded, err)
		}
		return nil
	})

	// Checks: the events.
	step(sc, `^the interface was told that the call to "([^"]+)" started on the object "([^"]*)"$`, expectStartedOn)
	step(sc, `^the interface was told that the call to "([^"]+)" started on the object "([^"]+)" written (\d+) times, then "([^"]*)"$`,
		func(name, piece string, count int, end string) error {
			return expectStartedOn(name, strings.Repeat(piece, count)+end)
		})
	step(sc, `^the interface was told that the call to "([^"]+)" started, as a tool Kleia does not know$`, func(name string) error {
		call, err := startedCall(name)
		if err != nil {
			return err
		}
		if call.Known || call.Object != "" {
			return fmt.Errorf("the call to %q started with known %v and the object %q, expected an unknown tool with no object",
				name, call.Known, call.Object)
		}
		// The other calls of the scenario must read as known: an interface
		// told nothing would pass this check alone.
		events, err := activityEvents()
		if err != nil {
			return err
		}
		for _, event := range events {
			if event.Kind == "tool_call_started" && event.ToolCall != nil && event.ToolCall.Name != name && !event.ToolCall.Known {
				return fmt.Errorf("the call to %q also started as a tool Kleia does not know", event.ToolCall.Name)
			}
		}
		return nil
	})
	step(sc, `^the interface was told the notice "([^"]+)"$`, func(want string) error {
		events, err := activityEvents()
		if err != nil {
			return err
		}
		var notices []string
		for _, event := range events {
			if event.Kind == "notice" && event.Notice != nil {
				notices = append(notices, failureText(event.Notice.Code, event.Notice.Params))
			}
		}
		if !slices.Contains(notices, want) {
			return fmt.Errorf("the interface was told the notices %q, expected %q", notices, want)
		}
		return nil
	})

	// Checks: the reopened conversation.
	step(sc, `^the answer shows, in order:$`, func(table *godog.Table) error {
		var answer *activityMessage
		for index := range activityState.opened {
			if activityState.opened[index].Role == "assistant" {
				answer = &activityState.opened[index]
			}
		}
		if answer == nil {
			return errors.New("the reopened conversation shows no answer")
		}
		calls := make(map[string]activityCall, len(answer.ToolCalls))
		for _, call := range answer.ToolCalls {
			calls[call.ID] = call
		}
		got := make([]string, 0, len(answer.Parts))
		for _, part := range answer.Parts {
			got = append(got, describePart(part, calls))
		}
		want := make([]string, 0, len(table.Rows)-1)
		for _, row := range table.Rows[1:] {
			want = append(want, row.Cells[0].Value+" | "+row.Cells[1].Value)
		}
		if !slices.Equal(got, want) {
			return fmt.Errorf("the answer shows:\n  %s\nexpected:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
		}
		return nil
	})
}
