package skill

import "context"

// charsPerToken is the rough estimate of the context (the summary's): four
// characters per token.
const charsPerToken = 4

// Tokens estimates the tokens of a text in the context window.
func Tokens(s string) int { return (len(s) + charsPerToken - 1) / charsPerToken }

type budgetKey struct{}

// WithBudget gives a tool call the tokens that remain in the model's context
// window (E18-9).
func WithBudget(ctx context.Context, tokens int) context.Context {
	return context.WithValue(ctx, budgetKey{}, tokens)
}

// Budget returns the tokens that remain in the context window, false when
// the window is unknown.
func Budget(ctx context.Context) (int, bool) {
	n, ok := ctx.Value(budgetKey{}).(int)
	return n, ok
}
