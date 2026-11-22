package sdk

import (
	"context"
	"encoding/json"
)

// Caller is the module bridge a generated client calls.
// The SDK does not know about Command or the registry. A test implements
// Caller; the host will too, when a guest is loaded.
type Caller interface {
	Call(ctx context.Context, name string, args json.RawMessage) (string, error)
}

type callerKey struct{}

// WithCaller stores the module bridge on ctx for generated clients.
func WithCaller(ctx context.Context, caller Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, caller)
}

// CallerFrom returns the bridge stored by WithCaller.
func CallerFrom(ctx context.Context) (Caller, bool) {
	caller, ok := ctx.Value(callerKey{}).(Caller)
	return caller, ok
}
