package conversation

import (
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
