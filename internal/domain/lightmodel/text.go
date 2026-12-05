package lightmodel

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/ports"
)

// Cut keeps of messages what fits in MaxInputTokens beside the system
// prompt, estimated per text with ports.TextTokens, the rule the toolkit
// gateway checks the input with (so a cut input is never refused there):
// the most recent text whole, the oldest dropped, and the message at the
// limit cut to its end. Only the text of a message is sent; a message with
// none is left out.
func Cut(system string, messages []ports.Message) []ports.Message {
	budget := MaxInputTokens - ports.TextTokens(int64(len(system)))
	var kept []ports.Message
	for index := len(messages) - 1; index >= 0 && budget > 0; index-- {
		text := textOf(messages[index])
		if text == "" {
			continue
		}
		tokens := ports.TextTokens(int64(len(text)))
		if tokens > budget {
			text = tail(text, budget*ports.CharsPerToken)
			tokens = budget
		}
		budget -= tokens
		message := messages[index]
		kept = append(kept, ports.Message{Role: message.Role, Origin: message.Origin, Parts: []ports.Part{ports.TextPart{Text: text}}})
	}
	slices.Reverse(kept)
	return kept
}

// textOf is the text of a message, its text parts joined.
func textOf(message ports.Message) string {
	var texts []string
	for _, part := range message.Parts {
		if text, ok := part.(ports.TextPart); ok && strings.TrimSpace(text.Text) != "" {
			texts = append(texts, text.Text)
		}
	}
	return strings.Join(texts, "\n")
}

// tail is the end of text, at most size bytes, starting on a whole
// character.
func tail(text string, size int) string {
	if len(text) <= size {
		return text
	}
	start := len(text) - size
	for start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	return text[start:]
}

// Plain is a model's answer as plain text: code fences and backticks
// dropped, whitespace folded into single spaces.
func Plain(text string) string {
	text = strings.ReplaceAll(text, "```", "")
	text = strings.ReplaceAll(text, "`", "")
	return strings.Join(strings.Fields(text), " ")
}
