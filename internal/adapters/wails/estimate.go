package wails

import (
	"context"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// MessageEstimate is what the message being written would weigh with the
// model of its conversation (E17-15), shown before sending: the tokens of
// each attachment and of the whole message, the input cost of the message
// for a priced remote model, and whether the message and the conversation
// may exceed the model's context window. Approximate: the usage of the
// answer keeps the provider's counts.
type MessageEstimate struct {
	Tokens      int                  `json:"tokens"`
	Attachments []AttachmentEstimate `json:"attachments"`
	// ContextTokens are what the message is sent with: the conversation as
	// the model reads it, the system prompt and the tools.
	ContextTokens int `json:"contextTokens"`
	// Window is the model's context window, in tokens; zero: unknown.
	Window        int  `json:"window"`
	ExceedsWindow bool `json:"exceedsWindow"`
	// Cost is the input cost of the message alone, in Currency, when
	// Priced and not Local.
	Cost     float64 `json:"cost"`
	Priced   bool    `json:"priced"`
	Local    bool    `json:"local"`
	Currency string  `json:"currency"`
}

// AttachmentEstimate is the estimated tokens of one attachment.
type AttachmentEstimate struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Tokens int    `json:"tokens"`
}

// EstimateMessage estimates the message text with its registered
// attachments, named as Send names them (the choices for texts over the
// budget included), for the conversation id ("" before its first message)
// and its model. Nothing is sent, nor claimed: the composer asks again as
// the message, the choices or the model change. An unknown choice is
// command.invalid_arguments, an attachment registered by no one
// attachment.not_found.
func (s *ChatService) EstimateMessage(ctx context.Context, id, text string, attachments []AttachmentRef) (MessageEstimate, error) {
	if err := s.closed(); err != nil {
		return MessageEstimate{}, err
	}
	refs := make([]ports.AttachmentRef, len(attachments))
	for i, a := range attachments {
		choice, ok := overflowChoices[a.Overflow]
		if !ok {
			return MessageEstimate{}, fail(errcode.New(errcode.CommandInvalidArguments))
		}
		refs[i] = ports.AttachmentRef{ID: a.ID, Name: a.Name, Overflow: choice}
	}
	e, err := s.sessions.EstimateMessage(ctx, ports.ConversationID(id), text, refs)
	if err != nil {
		return MessageEstimate{}, fail(withID(err, id))
	}
	out := MessageEstimate{
		Tokens: e.Tokens, ContextTokens: e.Context, Window: e.Window, ExceedsWindow: e.ExceedsWindow(),
		Cost: e.Cost, Priced: e.Priced, Local: e.Local, Currency: s.currency(),
		Attachments: make([]AttachmentEstimate, len(refs)),
	}
	for i, r := range refs {
		out.Attachments[i] = AttachmentEstimate{ID: r.ID, Name: r.Name, Tokens: e.Attachments[i]}
	}
	return out, nil
}
