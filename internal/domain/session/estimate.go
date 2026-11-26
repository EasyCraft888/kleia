package session

import (
	"context"
	"fmt"

	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/domain/summary"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// MessageEstimate is what a message to come would weigh with the model of
// its conversation (E17-15): approximate, computed before sending, never
// in place of the provider's counts.
type MessageEstimate struct {
	Model ModelInfo
	// Attachments are the tokens of each attachment, in the order of the
	// refs.
	Attachments []int
	// Tokens are the tokens of the message: its text and its attachments.
	Tokens int
	// Context are the tokens the message is sent with: the conversation as
	// the model reads it (after its summary), the system prompt and the
	// tools.
	Context int
	// Window is the model's context window in tokens; zero: unknown.
	Window int
	// Cost is the input cost of the message alone; Priced: the model is in
	// the price grid, or local (free).
	Cost   float64
	Priced bool
	Local  bool
}

// ExceedsWindow tells whether the message and its context may not fit in
// the model's context window; never when the window is unknown.
func (e MessageEstimate) ExceedsWindow() bool {
	return e.Window > 0 && e.Context+e.Tokens > e.Window
}

// EstimateMessage estimates the message text, with the registered
// attachments of refs and the user's choices for texts over the budget,
// for the conversation conv ("" for a new one) and its model, by the
// estimator of the model (attachment.Estimator): nothing is claimed nor
// sent. A ref registered by no one is attachment.not_found.
func (m *Manager) EstimateMessage(ctx context.Context, conv ports.ConversationID, text string, refs []ports.AttachmentRef) (MessageEstimate, error) {
	var c ports.Conversation
	if conv != "" {
		var err error
		if c, err = m.d.Store.Load(ctx, conv); err != nil {
			return MessageEstimate{}, fmt.Errorf("session: %w", err)
		}
	}
	model, err := m.model(&c)
	if err != nil {
		return MessageEstimate{}, err
	}
	llm, err := m.d.Models.LLM(model.Provider, model.Model)
	if err != nil {
		return MessageEstimate{}, fmt.Errorf("session: %w", errcode.Wrap(errcode.ModelNotConfigured, err))
	}
	parts, err := m.peek(refs)
	if err != nil {
		return MessageEstimate{}, err
	}
	caps := llm.Capabilities()
	est := attachment.Estimator{Caps: caps, Limits: m.limits()}
	msg := ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser}
	if text != "" {
		msg.Parts = append(msg.Parts, ports.TextPart{Text: text})
	}
	e := MessageEstimate{Model: m.info(model), Window: caps.ContextWindow, Attachments: make([]int, len(parts))}
	for i, p := range parts {
		msg.Parts = append(msg.Parts, p)
		e.Attachments[i] = est.Tokens(p)
	}
	e.Tokens = summary.Estimate([]ports.Message{msg}, est)
	// The prompt and the tools as the agent gets them: the skill index
	// included (E18).
	system, tools, _ := m.skills(ctx)
	e.Context = summary.Estimate(summary.Context(&c), est) + summary.Overhead(system, toolSpecs(ctx, tools, conv, caps))
	e.Priced, e.Local = e.Model.Local, e.Model.Local
	if m.d.Usage != nil {
		var priced bool
		e.Cost, priced, e.Local = m.d.Usage.Price(model.Provider, model.Model, ports.Usage{InputTokens: e.Tokens})
		e.Priced = priced || e.Local
	}
	return e, nil
}

func (m *Manager) peek(refs []ports.AttachmentRef) ([]ports.AttachmentPart, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	if m.d.Attachments == nil {
		return nil, fmt.Errorf("session: %w", errcode.New(errcode.AttachmentNotFound, "id", refs[0].ID))
	}
	parts, err := m.d.Attachments.Peek(refs)
	if err != nil {
		return nil, fmt.Errorf("session: %w", err)
	}
	return parts, nil
}

// toolSpecs are the tools sent with a request to a model of caps in the
// conversation conv: none to a model without tools, as the agent does.
func toolSpecs(ctx context.Context, tools agent.Tools, conv ports.ConversationID, caps ports.Capabilities) []ports.ToolSpec {
	if tools == nil || !caps.Tools {
		return nil
	}
	return tools.Tools(ctx, conv)
}
