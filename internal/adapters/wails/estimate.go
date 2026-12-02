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
func (service *ChatService) EstimateMessage(ctx context.Context, id, text string, attachments []AttachmentRef) (MessageEstimate, error) {
	references := make([]ports.AttachmentRef, len(attachments))
	for i, reference := range attachments {
		choice, ok := overflowChoices[reference.Overflow]
		if !ok {
			return MessageEstimate{}, fail(errcode.New(errcode.CommandInvalidArguments))
		}
		references[i] = ports.AttachmentRef{ID: reference.ID, Name: reference.Name, Overflow: choice}
	}
	estimate, err := service.sessions.EstimateMessage(ctx, ports.ConversationID(id), text, references)
	if err != nil {
		return MessageEstimate{}, fail(withID(err, id))
	}
	out := MessageEstimate{
		Tokens: estimate.Tokens, ContextTokens: estimate.Context, Window: estimate.Window, ExceedsWindow: estimate.ExceedsWindow(),
		Cost: estimate.Cost, Priced: estimate.Priced, Local: estimate.Local, Currency: service.currency(),
		Attachments: make([]AttachmentEstimate, len(references)),
	}
	for i, reference := range references {
		out.Attachments[i] = AttachmentEstimate{ID: reference.ID, Name: reference.Name, Tokens: estimate.Attachments[i]}
	}
	return out, nil
}
