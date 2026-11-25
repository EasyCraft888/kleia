package ports

import (
	"context"
	"encoding/json"
)

// LateResult is what a tool call started in the background (a sub-agent,
// E37-3) writes back on its result once it ended, before the conversation
// is saved: the model calls it made, priced at the time of the exchange,
// and the final structured data of its view (ADR 0059).
type LateResult struct {
	Usage []MessageUsage
	Data  json.RawMessage
}

// TurnScope is the scope of the user's message being answered (ADR 0059): a
// tool starts work in it that outlives the tool call but not the message.
// The session closes the scope once the agent loop returned: it cancels the
// work still running, waits for it, and writes each LateResult back on the
// result of the tool call that started it.
type TurnScope interface {
	// Go runs f in the background on a context that carries the values of
	// ctx and is cancelled when the message ends (or is cancelled); what f
	// returns is written back on the result of the tool call callID. Once
	// the message ended, it refuses: f is not run and Go returns false.
	Go(ctx context.Context, callID string, f func(context.Context) LateResult) bool
}

type turnScopeKey struct{}

// WithTurnScope returns a context carrying the scope of the message.
func WithTurnScope(ctx context.Context, s TurnScope) context.Context {
	return context.WithValue(ctx, turnScopeKey{}, s)
}

// TurnScopeFrom returns the scope of the message, false outside one: a tool
// that needs it fails closed.
func TurnScopeFrom(ctx context.Context) (TurnScope, bool) {
	s, ok := ctx.Value(turnScopeKey{}).(TurnScope)
	return s, ok && s != nil
}
