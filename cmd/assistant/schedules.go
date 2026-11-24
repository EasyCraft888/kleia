package main

import (
	"context"
	"fmt"
	"time"

	"github.com/robfig/cron/v3"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/domain/schedule"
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

// newSchedules opens schedules.db and builds the schedules service over
// it; the caller starts the loops, and stops them before closing the store.
// changed is called after each committed write of a schedule; isIncognito
// tells the conversations created incognito, where no agent schedule goes.
func newSchedules(
	ctx context.Context, dirs appdirs.Dirs, notifier ports.Notifier, changed func(),
	isIncognito func(ports.ConversationID) bool,
) (*sqlite.Schedules, *schedule.Service, error) {
	store, err := sqlite.OpenSchedules(ctx, dirs.Schedules)
	if err != nil {
		return nil, nil, fmt.Errorf("schedules: %w", err)
	}
	svc, err := schedule.New(schedule.Deps{
		Schedules: store, Jobs: store, Notifier: notifier, Next: cronNext, Changed: changed,
		IsIncognito: isIncognito,
	})
	if err != nil {
		_ = store.Close()
		return nil, nil, fmt.Errorf("schedules: %w", err)
	}
	return store, svc, nil
}
