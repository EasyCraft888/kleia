// Package applog is the logs switch of the incognito mode (ADR 0036): a
// slog.Handler that discards every record while incognito is on with the
// Logs switch in effect.
package applog

import (
	"context"
	"log/slog"

	"github.com/easycraft/kleia/internal/ports"
)

type handler struct {
	next slog.Handler
	mode ports.Incognito
}

// NewHandler wraps next. The mode is read on every call, so a change of
// incognito is in effect as soon as Activate or Deactivate returns, for
// derived handlers too. The frozen switches of the state are used, never the
// live settings. A nil mode never silences.
func NewHandler(next slog.Handler, mode ports.Incognito) slog.Handler {
	return &handler{next: next, mode: mode}
}

func (wrapper *handler) silenced() bool {
	if wrapper.mode == nil {
		return false
	}
	state := wrapper.mode.State()
	return state.Active && state.Switches.Logs
}

func (wrapper *handler) Enabled(ctx context.Context, level slog.Level) bool {
	return !wrapper.silenced() && wrapper.next.Enabled(ctx, level)
}

func (wrapper *handler) Handle(ctx context.Context, record slog.Record) error {
	if wrapper.silenced() {
		return nil
	}
	return wrapper.next.Handle(ctx, record) //nolint:wrapcheck // a transparent decorator: the error is the wrapped handler's own
}

func (wrapper *handler) WithAttrs(attributes []slog.Attr) slog.Handler {
	return &handler{next: wrapper.next.WithAttrs(attributes), mode: wrapper.mode}
}

func (wrapper *handler) WithGroup(name string) slog.Handler {
	return &handler{next: wrapper.next.WithGroup(name), mode: wrapper.mode}
}
