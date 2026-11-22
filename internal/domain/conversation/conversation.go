package conversation

import (
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// UserMessage crée un message de l'utilisateur, suivi de ses pièces jointes.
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

// Append ajoute un message à l'historique et met à jour la date de
// modification.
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

// MarkContaminated marque la conversation contaminée : elle contient du
// contenu non fiable. Le marquage est définitif : aucune fonction ne le lève,
// et il est persisté avec la conversation.
func MarkContaminated(c *ports.Conversation) {
	c.Contaminated = true
}

// ToolMessage regroupe les résultats d'un tour d'appels d'outils. Le message
// est d'origine externe dès qu'un résultat est non fiable.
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
