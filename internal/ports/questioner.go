package ports

import (
	"context"
	"encoding/json"
)

// Questioner is the port that asks the user for structured input in the
// middle of a task (ask_user, ADR 0009). Ask blocks until the user answers
// or ctx ends.
type Questioner interface {
	Ask(ctx context.Context, q Question) (QuestionAnswer, error)
}

// Question is a question from the agent, shown as a generated form.
type Question struct {
	ID           string
	Conversation ConversationID
	// Chain says who asks: the agent, or a sub-agent it delegated to.
	Chain []Caller
	// Contaminated: the question may come from external content.
	Contaminated bool
	// Message is the model's text, shown as is.
	Message string
	// Schema is a form of the shared subset (ADR 0009, ADR 0050), no secret.
	Schema json.RawMessage
	// UI holds optional presentation hints (schemaform.CheckUI): field order,
	// widget, placeholder. Empty: the defaults.
	UI json.RawMessage
}

// QuestionAction is the outcome of a question.
type QuestionAction string

// Outcomes of a question, returned to the model.
const (
	QuestionAccept  QuestionAction = "accept"
	QuestionDecline QuestionAction = "decline"
	QuestionCancel  QuestionAction = "cancel"
)

// QuestionAnswer is the user's answer. Content is set for accept only.
type QuestionAnswer struct {
	Action  QuestionAction
	Content json.RawMessage
}
