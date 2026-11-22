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

func (h *handler) silenced() bool {
	if h.mode == nil {
		return false
	}
	st := h.mode.State()
	return st.Active && st.Switches.Logs
}

func (h *handler) Enabled(ctx context.Context, level slog.Level) bool {
	return !h.silenced() && h.next.Enabled(ctx, level)
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	if h.silenced() {
		return nil
	}
	return h.next.Handle(ctx, r) //nolint:wrapcheck // a transparent decorator: the error is the wrapped handler's own
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &handler{next: h.next.WithAttrs(attrs), mode: h.mode}
}

func (h *handler) WithGroup(name string) slog.Handler {
	return &handler{next: h.next.WithGroup(name), mode: h.mode}
}
