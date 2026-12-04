package subagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
)

// WaitTimeout is how long a wait may last: a sub-agent's lifetime and a
// margin.
const WaitTimeout = Timeout + 30*time.Second

const waitSchema = `{
  "type": "object",
  "properties": {
    "names": {"type": "array", "items": {"type": "string", "pattern": "^[a-z0-9][a-z0-9-]{0,31}$"}, "description": "The sub-agents to wait for, by name; every sub-agent whose answer you have not read yet otherwise."}
  },
  "additionalProperties": false
}`

const stopSchema = `{
  "type": "object",
  "required": ["name"],
  "properties": {
    "name": {"type": "string", "pattern": "^[a-z0-9][a-z0-9-]{0,31}$", "description": "The sub-agent to stop, by name."}
  },
  "additionalProperties": false
}`

// waitHandler is core.subagent_wait: it blocks until the sub-agents ended
// and returns their answers. Through it, a sub-agent's answer reaches the
// assistant, and taints the conversation when it may carry external
// content.
type waitHandler struct{ h *Handler }

// Spec implements command.Handler.
func (w *waitHandler) Spec() command.Spec {
	return command.Spec{
		Name: WaitName,
		Description: "Wait until sub-agents started with core.delegate ended, and read their answers: the named ones, " +
			"or every one whose answer you have not read yet. Each sub-agent comes as a section \"<name> (done)\", " +
			"\"<name> (failed: <code>)\" or \"<name> (stopped: <code>)\", followed by its answer. " +
			"Wait for or stop every sub-agent before you answer.",
		InputSchema: json.RawMessage(waitSchema),
		Activity:    &command.Activity{Object: "names"},
		// A margin over a sub-agent's lifetime: a sub-agent that runs out of
		// it is reported "stopped: tool.timeout" before the wait itself
		// could time out.
		Timeout: WaitTimeout,
	}
}

// Effects implements command.Handler: waiting changes nothing; the result
// is marked external when a sub-agent read untrusted content.
func (w *waitHandler) Effects() command.Effects {
	return command.Effects{Impact: command.ReadOnly, Output: command.Trusted}
}

// waited is a sub-agent in the data of a wait.
type waited struct {
	Name   string `json:"name"`
	CallID string `json:"callId"`
	State  string `json:"state"`
}

// Run implements command.Handler.
func (w *waitHandler) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	inv, ok := command.InvocationFrom(ctx)
	if !ok || inv.Conversation == "" {
		return command.Output{}, errors.New("subagent: no conversation to wait in")
	}
	var in struct {
		Names []string `json:"names"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("subagent: %w", command.ErrInvalidArgs)
	}
	list, err := w.h.reg.pick(inv.Conversation, in.Names)
	if err != nil {
		return command.Output{}, err
	}
	for _, r := range list {
		select {
		case <-r.done:
		case <-ctx.Done():
			return command.Output{}, fmt.Errorf("subagent: %w", ctx.Err())
		}
	}
	w.h.reg.markRead(list)
	out := command.Output{Text: "No sub-agent to wait for."}
	sections := make([]string, 0, len(list))
	data := make([]waited, 0, len(list))
	for _, r := range list {
		sections = append(sections, section(r.name, r.end))
		data = append(data, waited{Name: r.name, CallID: r.callID, State: r.end.state})
		out.External = out.External || r.end.untrusted
		if r.end.unrecorded && len(out.Warnings) == 0 {
			out.Warnings = []string{WarnUsageNotRecorded}
		}
	}
	if len(sections) > 0 {
		out.Text = strings.Join(sections, "\n\n")
	}
	raw, err := json.Marshal(struct {
		SubAgents []waited `json:"subagents"`
	}{data})
	if err != nil {
		return command.Output{}, fmt.Errorf("subagent: %w", err)
	}
	out.Data = raw
	return out, nil
}

// section is a sub-agent's part of the wait: its head, then its answer.
func section(name string, end ending) string {
	switch end.state {
	case StateDone:
		return name + " (done)\n" + end.text
	default:
		return fmt.Sprintf("%s (%s: %s)", name, end.state, end.code)
	}
}

// stopHandler is core.subagent_stop: it stops one sub-agent and returns
// once it ended.
type stopHandler struct{ h *Handler }

// Spec implements command.Handler.
func (s *stopHandler) Spec() command.Spec {
	return command.Spec{
		Name: StopName,
		Description: "Stop a sub-agent started with core.delegate, by its name, when its answer is no longer needed. " +
			"The other sub-agents keep working.",
		InputSchema: json.RawMessage(stopSchema),
		Activity:    &command.Activity{Object: "name"},
	}
}

// Effects implements command.Handler.
func (s *stopHandler) Effects() command.Effects {
	return command.Effects{Impact: command.ReadOnly, Output: command.Trusted}
}

// Run implements command.Handler.
func (s *stopHandler) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	inv, ok := command.InvocationFrom(ctx)
	if !ok || inv.Conversation == "" {
		return command.Output{}, errors.New("subagent: no conversation to stop a sub-agent in")
	}
	var in struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("subagent: %w", command.ErrInvalidArgs)
	}
	r, ok := s.h.reg.lookup(inv.Conversation, in.Name)
	if !ok {
		return command.Output{}, fmt.Errorf("subagent: no sub-agent named %s in this conversation: %w", in.Name, command.ErrInvalidArgs)
	}
	// Asked already (by the user) or ended: the stop reports how it ended.
	asked := s.h.reg.stop(r, errcode.SubagentStopped)
	select {
	case <-r.done:
	case <-ctx.Done():
		return command.Output{}, fmt.Errorf("subagent: %w", ctx.Err())
	}
	if !asked || r.end.code != errcode.SubagentStopped {
		return command.Output{Text: "already ended: " + r.end.state}, nil
	}
	return command.Output{Text: "stopped"}, nil
}
