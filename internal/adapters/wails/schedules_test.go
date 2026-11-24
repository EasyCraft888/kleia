package wails_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
	_ "time/tzdata" // Europe/Paris on every CI machine

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/schedule"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// fixedClock never moves: the loops are not started.
type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time                     { return c.now }
func (fixedClock) After(time.Duration) <-chan time.Time { return nil }

type quietNotifier struct{}

func (quietNotifier) Notify(context.Context, ports.Notification) error { return nil }

// daily is a next() for "0 9 * * *" in the zone of from.
func daily(expr string, from time.Time) (time.Time, error) {
	if expr != "0 9 * * *" {
		return time.Time{}, fmt.Errorf("unsupported %q", expr)
	}
	next := time.Date(from.Year(), from.Month(), from.Day(), 9, 0, 0, 0, from.Location())
	if !next.After(from) {
		next = next.AddDate(0, 0, 1)
	}
	return next, nil
}

func newSchedulesService(t *testing.T, zone *time.Location, now time.Time) *wails.SchedulesService {
	t.Helper()
	store, err := sqlite.OpenSchedules(context.Background(), filepath.Join(t.TempDir(), "schedules.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	svc, err := schedule.New(schedule.Deps{
		Schedules: store, Jobs: store, Notifier: quietNotifier{}, Next: daily, Clock: fixedClock{now},
	})
	if err != nil {
		t.Fatal(err)
	}
	return wails.NewSchedulesService(svc, zone)
}

func TestSchedulesErrorCodes(t *testing.T) {
	cases := []struct {
		err    error
		code   errcode.Code
		params map[string]string
	}{
		{ports.ErrScheduleState, errcode.ScheduleState, map[string]string{"id": "s1"}},
		{ports.ErrScheduleNotFound, errcode.ScheduleState, map[string]string{"id": "s1"}},
		{fmt.Errorf("run: %w", ports.ErrJobPending), errcode.ScheduleJobPending, map[string]string{"id": "s1"}},
		{schedule.ErrTimeFormat, errcode.ScheduleTimeInvalid, nil},
		{errcode.New(errcode.ScheduleCronInvalid), errcode.ScheduleCronInvalid, nil},
		{errors.New("disk"), errcode.Internal, nil},
	}
	for _, c := range cases {
		got := wails.Classify(wails.SchedulesError(c.err, "s1"))
		if got.Code != c.code || len(got.Params) != len(c.params) || got.Params["id"] != c.params["id"] {
			t.Errorf("%v: %s %v, want %s %v", c.err, got.Code, got.Params, c.code, c.params)
		}
	}
	if wails.SchedulesError(nil, "s1") != nil {
		t.Error("no error got a code")
	}
}

// NextDue is RFC 3339 in the machine's zone, with its offset; a typed time
// is read in that zone.
func TestSchedulesServiceSendsLocalTimesWithTheirOffset(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	s := newSchedulesService(t, paris, time.Date(2026, 11, 23, 9, 0, 0, 0, paris))
	at, err := s.CreateReminderAt("Call the bank", "2026-11-23T10:30")
	if err != nil {
		t.Fatal(err)
	}
	if at.NextDue != "2026-11-23T10:30:00+01:00" || at.Kind != "reminder" || at.Phase != "pending" || at.Cron != "" {
		t.Errorf("at %+v", at)
	}
	cron, err := s.CreateReminderCron("Stand-up", "0 9 * * *")
	if err != nil {
		t.Fatal(err)
	}
	if cron.NextDue != "2026-11-24T09:00:00+01:00" || cron.Cron != "0 9 * * *" {
		t.Errorf("cron %+v", cron)
	}
	list, err := s.List()
	if err != nil || len(list) != 2 {
		t.Fatalf("list %+v, %v", list, err)
	}
	if _, err := s.CreateReminderAt("x", ""); sentCode(t, err) != "schedule.time_invalid" {
		t.Errorf("empty time: %v", err)
	}
	if _, err := s.CreateReminderAt("x", "2026-11-23T10:30+01:00"); sentCode(t, err) != "schedule.time_invalid" {
		t.Errorf("time with an offset: %v", err)
	}
	if _, err := s.CreateReminderAt("x", "2027-03-28T02:30"); sentCode(t, err) != "schedule.time_nonexistent" {
		t.Errorf("skipped time: %v", err)
	}
	if _, err := s.CreateReminderCron("x", "@daily"); sentCode(t, err) != "schedule.cron_invalid" {
		t.Errorf("descriptor: %v", err)
	}
	if err := s.Run(at.ID); sentCode(t, err) != "schedule.state" {
		t.Errorf("run of a pending one: %v", err)
	}
	if err := s.Dismiss(at.ID); sentCode(t, err) != "schedule.state" {
		t.Errorf("dismiss of a pending one: %v", err)
	}
	if err := s.Cancel(at.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel("nope"); sentCode(t, err) != "schedule.state" {
		t.Errorf("unknown cancel: %v", err)
	}
}
