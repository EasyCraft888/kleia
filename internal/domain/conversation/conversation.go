package conversation

import (
	"slices"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// UserMessage creates a user message, followed by its attachments.
// A message holding attachments may have no text (or only spaces): it then
// has no text part (providers refuse an empty one).
func UserMessage(text string, attachments ...ports.Part) ports.Message {
	parts := make([]ports.Part, 0, 1+len(attachments))
	if strings.TrimSpace(text) != "" || len(attachments) == 0 {
		parts = append(parts, ports.TextPart{Text: text})
	}
	parts = append(parts, attachments...)
	return ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: parts}
}

// Append adds a message to the history and updates the modification
// date.
func Append(c *ports.Conversation, m ports.Message, now time.Time) {
	if m.At.IsZero() {
		m.At = now
	}
	c.Messages = append(c.Messages, m)
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	c.UpdatedAt = now
}

// Text returns the text of a message, text parts concatenated.
func Text(m ports.Message) string {
	var b strings.Builder
	for _, p := range m.Parts {
		if t, ok := p.(ports.TextPart); ok {
			b.WriteString(t.Text)
		}
	}
	return b.String()
}

// MarkContaminated marks the conversation as contaminated: it holds
// untrusted content. The mark is permanent: no function lifts it, and it is
// persisted with the conversation.
func MarkContaminated(c *ports.Conversation) {
	c.Contaminated = true
}

// ToolMessage groups the results of a turn of tool calls. The message is of
// external origin as soon as a result is untrusted.
func ToolMessage(results []ports.ToolResultPart) ports.Message {
	m := ports.Message{Role: ports.RoleTool, Origin: ports.OriginTool, Parts: make([]ports.Part, 0, len(results))}
	for _, r := range results {
		if r.Untrusted {
			m.Origin = ports.OriginExternal
		}
		m.Parts = append(m.Parts, r)
	}
	return m
}

// SetLateResult writes back, on the result of the tool call callID, what
// the work it started in the background left once it ended (ADR 0061): its
// model calls join the result's usage and its data replaces the result's.
// It reports whether the result was found; the latest one counts.
func SetLateResult(c *ports.Conversation, callID string, r ports.LateResult) bool {
	for i := len(c.Messages) - 1; i >= 0; i-- {
		parts := c.Messages[i].Parts
		for j, p := range parts {
			res, ok := p.(ports.ToolResultPart)
			if !ok || res.CallID != callID {
				continue
			}
			res.Usage = append(slices.Clone(res.Usage), r.Usage...)
			if len(r.Data) > 0 {
				res.Data = slices.Clone(r.Data)
			}
			parts[j] = res
			return true
		}
	}
	return false
}

// FailureMessage is the message marking a failed turn (ADR 0089): the
// assistant's, holding only the failure part, so it reads as the turn's end.
func FailureMessage(part ports.TurnFailurePart) ports.Message {
	return ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{part}}
}

// FailureOf returns the failure a message marks, false when it is not a
// failure marker.
func FailureOf(message ports.Message) (ports.TurnFailurePart, bool) {
	if len(message.Parts) != 1 {
		return ports.TurnFailurePart{}, false
	}
	part, ok := message.Parts[0].(ports.TurnFailurePart)
	return part, ok
}

// ForModel returns the messages the model reads: the failure markers are
// left out, whatever their place, and so is a failure part found in another
// message (a message left without parts is dropped). messages is not
// modified.
func ForModel(messages []ports.Message) []ports.Message {
	kept := make([]ports.Message, 0, len(messages))
	for _, message := range messages {
		if !slices.ContainsFunc(message.Parts, isFailure) {
			kept = append(kept, message)
			continue
		}
		parts := slices.DeleteFunc(slices.Clone(message.Parts), isFailure)
		if len(parts) > 0 {
			message.Parts = parts
			kept = append(kept, message)
		}
	}
	return kept
}

func isFailure(part ports.Part) bool {
	_, failure := part.(ports.TurnFailurePart)
	return failure
}

// DropFailure removes the last message of the history when it marks a
// failed turn, and reports whether it did.
func DropFailure(conversation *ports.Conversation) bool {
	if len(conversation.Messages) == 0 {
		return false
	}
	if _, failed := FailureOf(conversation.Messages[len(conversation.Messages)-1]); !failed {
		return false
	}
	conversation.Messages = conversation.Messages[:len(conversation.Messages)-1]
	return true
}

// Resumable tells whether the loop can go on from the history as it stands
// (ADR 0089): the last message the model reads, a user message or tool
// results, waits for its answer. The failure marker must have been removed.
func Resumable(conversation ports.Conversation) bool {
	messages := ForModel(conversation.Messages)
	if len(messages) == 0 {
		return false
	}
	role := messages[len(messages)-1].Role
	return role == ports.RoleUser || role == ports.RoleTool
}

// Rewind cuts the history before the message at index, a message the user
// wrote, to send it again edited (ADR 0090): the messages from index on are
// removed, and a summary covering one of them is dropped (the next turn
// summarises again when needed). It returns the parts of that message other
// than its text, its attachments, to send with the new text; false, with
// the history untouched, when index names no message the user wrote.
func Rewind(conversation *ports.Conversation, index int) ([]ports.Part, bool) {
	if index < 0 || index >= len(conversation.Messages) {
		return nil, false
	}
	message := conversation.Messages[index]
	if message.Role != ports.RoleUser || message.Origin != ports.OriginUser {
		return nil, false
	}
	kept := make([]ports.Part, 0, len(message.Parts))
	for _, part := range message.Parts {
		if _, text := part.(ports.TextPart); !text {
			kept = append(kept, part)
		}
	}
	// Clipped: the messages appended next never overwrite the cut ones
	// another copy of the history may still read.
	conversation.Messages = slices.Clip(conversation.Messages[:index])
	if conversation.Summary != nil && conversation.Summary.Covers > index {
		conversation.Summary = nil
	}
	return kept, true
}

// ForkEnd returns the index of the last message of the turn a fork starts
// from (ADR 0091): index must be where an assistant turn opens (the first
// assistant message after a user message), and the turn must end on a final
// answer, an assistant message with text, no tool call and no failure. It
// returns false for anything else: an index out of range, a message the
// user wrote, a turn that stopped on a tool call or on a failure.
func ForkEnd(messages []ports.Message, index int) (int, bool) {
	if index < 0 || index >= len(messages) {
		return 0, false
	}
	if messages[index].Role != ports.RoleAssistant || (index > 0 && messages[index-1].Role != ports.RoleUser) {
		return 0, false
	}
	end := index
	for end+1 < len(messages) && messages[end+1].Role != ports.RoleUser {
		end++
	}
	last := messages[end]
	if last.Role != ports.RoleAssistant || slices.ContainsFunc(last.Parts, isToolCall) {
		return 0, false
	}
	if _, failed := FailureOf(last); failed || strings.TrimSpace(Text(last)) == "" {
		return 0, false
	}
	return end, true
}

func isToolCall(part ports.Part) bool {
	_, call := part.(ports.ToolCallPart)
	return call
}

// Fork returns a copy of the source up to the end of the turn at index
// (ADR 0091), under a new id and title, created now: it keeps the provider,
// the model, the incognito flag and the contamination, whatever the fork
// point; the summary only when it covers no message past the fork point.
// The copy's history never shares its backing array with the source's, but
// the clone is shallow: the messages' parts are shared with the source and
// must never be edited in place. False when index names no turn ending on a final answer (ForkEnd).
func Fork(source ports.Conversation, index int, id ports.ConversationID, title string, now time.Time) (ports.Conversation, bool) {
	end, ok := ForkEnd(source.Messages, index)
	if !ok {
		return ports.Conversation{}, false
	}
	copied := ports.Conversation{
		ID: id, Title: title, Messages: slices.Clone(source.Messages[:end+1]),
		Contaminated: source.Contaminated, Incognito: source.Incognito,
		Provider: source.Provider, Model: source.Model, CreatedAt: now, UpdatedAt: now,
	}
	if source.Summary != nil && source.Summary.Covers <= end+1 {
		summary := *source.Summary
		copied.Summary = &summary
	}
	return copied, true
}
