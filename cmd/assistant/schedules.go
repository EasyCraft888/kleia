package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/robfig/cron/v3"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/domain/schedule"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// cronNext is the next(expr, from) of the schedules (ADR 0043): robfig/cron
// only computes the next occurrence, in the machine's time zone; it runs
// no clock. An expression that never occurs again ("0 0 30 2 *") is an
// error.
func cronNext(expr string, from time.Time) (time.Time, error) {
	s, err := cron.ParseStandard(expr)
	if err != nil {
		return time.Time{}, fmt.Errorf("cron: %w", err)
	}
	next := s.Next(from)
	if next.IsZero() {
		return time.Time{}, fmt.Errorf("cron %q has no next occurrence", expr)
	}
	return next, nil
}

// startFunc is a schedule.Runner bound late: the session manager is built
// after the schedules service (its tools include schedules.create).
type startFunc func(ctx context.Context, id ports.ConversationID, text string, refs ...ports.AttachmentRef) (<-chan error, error)

// Start implements schedule.Runner.
func (f startFunc) Start(ctx context.Context, id ports.ConversationID, text string, refs ...ports.AttachmentRef) (<-chan error, error) {
	return f(ctx, id, text, refs...)
}

// newSchedules opens schedules.db and builds the schedules service over
// it; the caller starts the loops, and stops them before closing the store.
// changed is called after each committed write of a schedule; isIncognito
// tells the conversations created incognito, where no agent schedule goes;
// runner starts the turn of an agent job (the session manager).
func newSchedules(
	ctx context.Context, dirs appdirs.Dirs, notifier ports.Notifier, changed func(),
	isIncognito func(ports.ConversationID) bool, runner schedule.Runner,
) (*sqlite.Schedules, *schedule.Service, error) {
	store, err := sqlite.OpenSchedules(ctx, dirs.Schedules)
	if err != nil {
		return nil, nil, fmt.Errorf("schedules: %w", err)
	}
	svc, err := schedule.New(schedule.Deps{
		Schedules: store, Jobs: store, Notifier: notifier, Next: cronNext, Changed: changed,
		IsIncognito: isIncognito, Runner: runner,
	})
	if err != nil {
		_ = store.Close()
		return nil, nil, fmt.Errorf("schedules: %w", err)
	}
	return store, svc, nil
}

// cancelSchedulesOf is the Keeper's hook once a conversation is deleted:
// its agent schedules are cancelled, best effort (D19). A failure logs its
// code only; a job of that conversation then fails on its own.
func cancelSchedulesOf(svc *schedule.Service) func(context.Context, ports.ConversationID) {
	return func(ctx context.Context, id ports.ConversationID) {
		if err := svc.CancelByConversation(ctx, id); err != nil {
			code := errcode.Internal
			if c, ok := errcode.As(err); ok {
				code = c.Code
			}
			slog.Warn("schedules: cancel the schedules of a deleted conversation", "code", code)
		}
	}
}
