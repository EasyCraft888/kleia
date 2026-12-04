package subagent

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/ports"
)

// scoped are the tools of a sub-agent: the agent's own, restricted to the
// delegated subset, each call run on the user's conversation with the
// sub-agent in its chain and the delegate call's id (its confirmations land
// on that call's block). It remembers whether a result was untrusted. One
// sub-agent's loop calls it, one call at a time.
type scoped struct {
	tools   agent.Tools
	allowed map[string]bool
	conv    *ports.Conversation // the sub-agent's conversation
	chain   []ports.Caller      // the parent's chain, then the sub-agent
	callID  string              // the delegate call, never the sub-agent's own calls
	// step tells the interface the tool the sub-agent runs, "" once the
	// call returned (E37-4); nil: no one.
	step func(tool string)

	sawUntrusted bool
}

// Tools offers the delegated tools the agent still has in the user's
// conversation, whose rules the sub-agent's calls run under.
func (s *scoped) Tools(ctx context.Context, _ ports.ConversationID) []ports.ToolSpec {
	all := s.tools.Tools(ctx, s.conv.ID)
	out := make([]ports.ToolSpec, 0, len(s.allowed))
	for _, t := range all {
		if s.allowed[t.Name] {
			out = append(out, t)
		}
	}
	return out
}

// Execute runs a delegated tool through the agent's tools; any other is
// unknown to the sub-agent.
func (s *scoped) Execute(ctx context.Context, inv command.Invocation, call ports.ToolCall) (command.Result, error) {
	if !s.allowed[call.Name] {
		return command.Result{Status: command.StatusUnknownTool, Decision: ports.DecisionNone, Note: "unknown tool: " + call.Name}, nil
	}
	if s.step != nil {
		s.step(call.Name)
		defer s.step("")
	}
	res, err := s.tools.Execute(ctx, command.Invocation{
		Conversation: s.conv.ID,
		Chain:        slices.Clone(s.chain),
		Contaminated: inv.Contaminated || s.conv.Contaminated,
		CallID:       s.callID,
	}, call)
	if res.Untrusted {
		s.sawUntrusted = true
	}
	if err != nil {
		return res, fmt.Errorf("subagent: %w", err)
	}
	return res, nil
}

// Describe reads a call as the agent's tools do (F1-8).
func (s *scoped) Describe(name string, arguments json.RawMessage) (string, bool) {
	return s.tools.Describe(name, arguments)
}

// untrusted: a result of the sub-agent's calls was untrusted.
func (s *scoped) untrusted() bool { return s.sawUntrusted }

// pad is a sub-agent's own scratchpad, in memory: one per delegation,
// dropped with it.
type pad struct {
	mu sync.Mutex
	p  ports.Scratchpad
}

// Scratchpad implements ports.ScratchpadStore.
func (d *pad) Scratchpad(context.Context, ports.ConversationID) (ports.Scratchpad, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.p, nil
}

// SetScratchpad implements ports.ScratchpadStore.
func (d *pad) SetScratchpad(_ context.Context, _ ports.ConversationID, content string, at time.Time) (ports.Scratchpad, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.p = ports.Scratchpad{Content: content, UpdatedAt: at}
	return d.p, nil
}
