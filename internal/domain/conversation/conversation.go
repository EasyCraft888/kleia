package conversation

import (
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// UserMessage crée un message de l'utilisateur.
func UserMessage(text string) ports.Message {
	return ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: text}}}
}

// Append ajoute un message à l'historique et met à jour la date de
// modification.
func Append(c *ports.Conversation, m ports.Message, now time.Time) {
	c.Messages = append(c.Messages, m)
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	c.UpdatedAt = now
}

// Text renvoie le texte d'un message, parties texte concaténées.
func Text(m ports.Message) string {
	var b strings.Builder
	for _, p := range m.Parts {
		if t, ok := p.(ports.TextPart); ok {
			b.WriteString(t.Text)
		}
	}
	return b.String()
}
