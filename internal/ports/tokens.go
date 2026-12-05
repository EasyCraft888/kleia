package ports

// CharsPerToken is the rough estimate of the text a token holds, in bytes:
// enough for a threshold, never a provider's count.
const CharsPerToken = 4

// TextTokens estimates the tokens of a text of size bytes, rounded up. The
// desktop and the toolkit gateway share it: the light model's input is cut
// by the rule the gateway checks it with (ADR 0098), and the attachments'
// text is counted with it (E17-15).
func TextTokens(size int64) int {
	return int((size + CharsPerToken - 1) / CharsPerToken)
}

// The caps of a light model call (ADR 0098), the desktop's helper's and
// the toolkit gateway's.
const (
	// LightModelMaxInputTokens bounds the input, the system prompt
	// included, estimated with TextTokens per text.
	LightModelMaxInputTokens = 2000
	// LightModelMaxAnswerTokens bounds the answer, whatever is asked.
	LightModelMaxAnswerTokens = 150
)
