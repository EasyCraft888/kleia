package schedule_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // Europe/Paris on every CI machine

	"github.com/easycraft/kleia/internal/domain/schedule"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

var t0 = time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC)

// everyMinute is a next() for "* * * * *" only; anything else fails.
func everyMinute(expr string, from time.Time) (time.Time, error) {
	if expr != "* * * * *" {
		return time.Time{}, errors.New("unsupported")
	}
	return from.Truncate(time.Minute).Add(time.Minute), nil
}

type rig struct {
	store *memStore
	clock *fakeClock
	notes *notes
	svc   *schedule.Service
}

func newRig(t *testing.T, next func(string, time.Time) (time.Time, error)) *rig {
	t.Helper()
	r := &rig{store: newMemStore(), clock: &fakeClock{now: t0}, notes: &notes{}}
	n := 0
	svc, err := schedule.New(schedule.Deps{
		Schedules: r.store, Jobs: r.store, Notifier: r.notes, Next: next, Clock: r.clock,
		NewID: func() ports.ScheduleID {
			n++
			return ports.ScheduleID(strings.Repeat("s", n))
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	r.svc = svc
	t.Cleanup(svc.Stop)
	return r
}

// start launches the loops and waits for both to sleep on the clock.
func (r *rig) start(t *testing.T) {
	t.Helper()
	mark := r.clock.arms()
	r.svc.Start(context.Background())
	if err := waitFor(func() bool { return r.clock.arms() >= mark+2 }); err != nil {
		t.Fatal("the loops did not sleep")
	}
}

func codeOf(err error) errcode.Code {
	if c, ok := errcode.As(err); ok {
		return c.Code
	}
	return ""
}

func TestNewNeedsItsPorts(t *testing.T) {
	if _, err := schedule.New(schedule.Deps{}); err == nil {
		t.Fatal("built without ports")
	}
	s := newMemStore()
	svc, err := schedule.New(schedule.Deps{Schedules: s, Jobs: s, Notifier: &notes{}, Next: everyMinute})
	if err != nil {
		t.Fatal(err)
	}
	svc.Stop() // never started
	id, err := svc.Create(context.Background(), schedule.Draft{
		Kind: ports.ScheduleReminder, Text: "x", At: time.Now().Add(time.Hour),
	})
	if err != nil || len(id) != 24 {
		t.Errorf("default id %q, %v", id, err)
	}
}

func TestCreateValidates(t *testing.T) {
	r := newRig(t, everyMinute)
	ctx := context.Background()
	soon := t0.Add(time.Hour)
	cases := []struct {
		name string
		d    schedule.Draft
		code errcode.Code
	}{
		{"unknown kind", schedule.Draft{Kind: "alarm", Text: "x", At: soon}, ""},
		{"agent without conversation", schedule.Draft{Kind: ports.ScheduleAgentTurn, Text: "x", At: soon}, ""},
		{"time and cron", schedule.Draft{Kind: ports.ScheduleReminder, Text: "x", At: soon, Cron: "* * * * *"}, ""},
		{"no time", schedule.Draft{Kind: ports.ScheduleReminder, Text: "x"}, errcode.ScheduleTimePast},
		{"now", schedule.Draft{Kind: ports.ScheduleReminder, Text: "x", At: t0}, errcode.ScheduleTimePast},
		{"descriptor", schedule.Draft{Kind: ports.ScheduleReminder, Text: "x", Cron: "@daily"}, errcode.ScheduleCronInvalid},
		{"six fields", schedule.Draft{Kind: ports.ScheduleReminder, Text: "x", Cron: "* * * * * *"}, errcode.ScheduleCronInvalid},
		{"zone", schedule.Draft{Kind: ports.ScheduleReminder, Text: "x", Cron: "CRON_TZ=UTC * * * *"}, errcode.ScheduleCronInvalid},
		{"at field", schedule.Draft{Kind: ports.ScheduleReminder, Text: "x", Cron: "@hourly * * * *"}, errcode.ScheduleCronInvalid},
		{"no text", schedule.Draft{Kind: ports.ScheduleReminder, At: soon}, errcode.ScheduleTextEmpty},
		{"blank text", schedule.Draft{Kind: ports.ScheduleReminder, Text: " \t\n", At: soon}, errcode.ScheduleTextEmpty},
		{"rejected by next", schedule.Draft{Kind: ports.ScheduleReminder, Text: "x", Cron: "0 9 * * 1"}, errcode.ScheduleCronInvalid},
	}
	for _, c := range cases {
		_, err := r.svc.Create(ctx, c.d)
		if err == nil || codeOf(err) != c.code {
			t.Errorf("%s: %v, want code %q", c.name, err, c.code)
		}
	}
	if len(r.store.schedules) != 0 {
		t.Errorf("refused drafts were stored: %+v", r.store.schedules)
	}
	never := newRig(t, func(string, time.Time) (time.Time, error) { return time.Time{}, nil })
	if _, err := never.svc.Create(ctx, schedule.Draft{Kind: ports.ScheduleReminder, Text: "x", Cron: "0 0 30 2 *"}); codeOf(err) != errcode.ScheduleCronInvalid {
		t.Errorf("a cron without a next occurrence: %v", err)
	}

	id, err := r.svc.Create(ctx, schedule.Draft{Kind: ports.ScheduleReminder, Conversation: "c", Text: "x", Cron: "* * * * *"})
	if err != nil {
		t.Fatal(err)
	}
	sc, _ := r.store.schedule(id)
	if !sc.NextDue.Equal(t0.Add(time.Minute)) || sc.Conversation != "" || sc.Phase != ports.SchedulePending {
		t.Errorf("stored %+v", sc)
	}
	r.store.putErr = errors.New("disk full")
	if _, err := r.svc.Create(ctx, schedule.Draft{Kind: ports.ScheduleReminder, Text: "x", At: soon}); err == nil {
		t.Error("a store failure was swallowed")
	}
	if err := r.svc.Cancel(ctx, "nope"); !errors.Is(err, ports.ErrScheduleNotFound) {
		t.Errorf("cancel unknown: %v", err)
	}
}

func TestParseLocal(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	got, err := schedule.ParseLocal("2026-11-24T09:00", paris)
	if err != nil || !got.Equal(time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("winter time: %v %v", got, err)
	}
	if got, err := schedule.ParseLocal("2026-07-01T09:30:15", paris); err != nil || got.Second() != 15 {
		t.Errorf("with seconds: %v %v", got, err)
	}
	// 29 March 2026: the clocks go from 02:00 to 03:00.
	if _, err := schedule.ParseLocal("2026-03-29T02:30", paris); codeOf(err) != errcode.ScheduleTimeNonexistent {
		t.Errorf("gap: %v", err)
	}
	// 25 October 2026: 02:30 happens twice; one of them is accepted.
	got, err = schedule.ParseLocal("2026-10-25T02:30", paris)
	if err != nil || got.Hour() != 2 || got.Minute() != 30 {
		t.Errorf("overlap: %v %v", got, err)
	}
	if _, off := got.Zone(); off != 3600 && off != 7200 {
		t.Errorf("overlap offset %d", off)
	}
	for _, s := range []string{"2026-11-24T09:00+01:00", "2026-11-24T09:00Z", "2026-11-24 09:00", "tomorrow", ""} {
		if _, err := schedule.ParseLocal(s, paris); !errors.Is(err, schedule.ErrTimeFormat) {
			t.Errorf("%q: %v, want ErrTimeFormat", s, err)
		}
	}
}

// Stop waits for a job goroutine blocked in the Notifier, whose step runs
// on a context the shutdown does not cancel.
func TestStopWaitsForTheJobInFlight(t *testing.T) {
	r := newRig(t, everyMinute)
	r.notes.block = make(chan struct{})
	r.notes.entered = make(chan struct{}, 8)
	r.store.queue("s", ports.ScheduleReminder, t0)
	r.svc.Start(context.Background())
	r.svc.Start(context.Background()) // a second Start does nothing
	<-r.notes.entered
	stopped := make(chan struct{})
	go func() {
		r.svc.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
		t.Fatal("Stop returned while a job was being delivered")
	case <-time.After(50 * time.Millisecond):
	}
	r.notes.mu.Lock()
	ctx := r.notes.ctxs[0]
	r.notes.mu.Unlock()
	if ctx.Err() != nil {
		t.Errorf("the job's context was cancelled by Stop: %v", ctx.Err())
	}
	close(r.notes.block)
	<-stopped
	if got := r.store.states(); got[ports.JobSucceeded] != 1 {
		t.Errorf("job states %v, want one succeeded", got)
	}
}

// A stopped service starts again: its loops run and deliver a job queued
// while it was stopped.
func TestStartAfterStop(t *testing.T) {
	r := newRig(t, everyMinute)
	r.start(t)
	r.svc.Stop()
	r.store.queue("s", ports.ScheduleReminder, t0)
	r.start(t)
	if err := waitFor(func() bool { return r.store.states()[ports.JobSucceeded] == 1 }); err != nil {
		t.Fatalf("job states %v, want one succeeded after the restart", r.store.states())
	}
	if got := r.notes.codes(); !slices.Equal(got, []string{ports.NotifyScheduleDue}) {
		t.Errorf("notified %v, want one %s", got, ports.NotifyScheduleDue)
	}
}

// At most four jobs run at once; a finishing one lets the next start.
func TestFourJobsAtOnce(t *testing.T) {
	r := newRig(t, everyMinute)
	r.notes.block = make(chan struct{})
	r.notes.entered = make(chan struct{}, 8)
	for _, id := range []ports.ScheduleID{"a", "b", "c", "d", "e", "f"} {
		r.store.queue(id, ports.ScheduleReminder, t0)
	}
	r.svc.Start(context.Background())
	for range 4 {
		<-r.notes.entered
	}
	select {
	case <-r.notes.entered:
		t.Fatal("a fifth job ran at once")
	case <-time.After(50 * time.Millisecond):
	}
	if got := r.store.states(); got[ports.JobRunning] != 4 || got[ports.JobQueued] != 2 {
		t.Errorf("job states %v, want 4 running and 2 queued", got)
	}
	close(r.notes.block)
	if err := waitFor(func() bool { return r.store.states()[ports.JobSucceeded] == 6 }); err != nil {
		t.Fatalf("job states %v, want 6 succeeded", r.store.states())
	}
}

// The cron loop dispatches a cron in time and advances it; a pending job
// leaves it unchanged; a late wake marks it missed.
func TestCronDispatch(t *testing.T) {
	r := newRig(t, everyMinute)
	ctx := context.Background()
	id, err := r.svc.Create(ctx, schedule.Draft{Kind: ports.ScheduleReminder, Text: "tick", Cron: "* * * * *"})
	if err != nil {
		t.Fatal(err)
	}
	r.notes.block = make(chan struct{}) // the first job stays running
	r.notes.entered = make(chan struct{}, 8)
	r.start(t)
	r.clock.set(t0.Add(time.Minute))
	<-r.notes.entered
	if err := waitFor(func() bool {
		sc, _ := r.store.schedule(id)
		return sc.NextDue.Equal(t0.Add(2 * time.Minute))
	}); err != nil {
		t.Fatal("the cron did not advance")
	}
	// Due again while its job is running: unchanged, then missed once late.
	mark := r.clock.arms()
	r.clock.set(t0.Add(2 * time.Minute))
	if err := waitFor(func() bool { return r.clock.arms() >= mark+2 }); err != nil {
		t.Fatal("the loops did not sleep again")
	}
	if sc, _ := r.store.schedule(id); sc.Phase != ports.SchedulePending || !sc.NextDue.Equal(t0.Add(2*time.Minute)) {
		t.Errorf("with a running job the schedule became %+v", sc)
	}
	r.clock.set(t0.Add(4 * time.Minute))
	if err := waitFor(func() bool {
		sc, _ := r.store.schedule(id)
		return sc.Phase == ports.ScheduleMissed
	}); err != nil {
		t.Fatal("the late occurrence was not missed")
	}
	close(r.notes.block)
	if err := waitFor(func() bool { return slices.Contains(r.notes.codes(), ports.NotifyScheduleMissed) }); err != nil {
		t.Errorf("notifications %v, want schedule.missed", r.notes.codes())
	}
}

// A cron whose next occurrence fails when it fires is missed.
func TestCronWithoutNextIsMissed(t *testing.T) {
	calls := 0
	r := newRig(t, func(string, time.Time) (time.Time, error) {
		calls++
		if calls > 1 {
			return time.Time{}, errors.New("broken")
		}
		return t0.Add(time.Minute), nil
	})
	ctx := context.Background()
	id, err := r.svc.Create(ctx, schedule.Draft{Kind: ports.ScheduleReminder, Text: "x", Cron: "* * * * *"})
	if err != nil {
		t.Fatal(err)
	}
	r.start(t)
	r.clock.set(t0.Add(time.Minute))
	if err := waitFor(func() bool {
		sc, _ := r.store.schedule(id)
		return sc.Phase == ports.ScheduleMissed
	}); err != nil {
		t.Fatal("not missed")
	}
}

// A reminder the Notifier refuses fails its job and says so.
func TestUndeliveredReminderFails(t *testing.T) {
	r := newRig(t, everyMinute)
	r.notes.err = errors.New("muted")
	r.store.queue("s", ports.ScheduleReminder, t0)
	r.store.queue("a", ports.ScheduleAgentTurn, t0)
	r.store.mu.Lock()
	r.store.jobs[1].Conversation = "conv-1"
	r.store.mu.Unlock()
	r.svc.Start(context.Background())
	if err := waitFor(func() bool { return r.store.states()[ports.JobFailed] == 2 }); err != nil {
		t.Fatalf("job states %v", r.store.states())
	}
	r.svc.Stop()
	var failed []ports.Notification
	for _, n := range r.notes.list() {
		if n.Code == ports.NotifyScheduleFailed {
			failed = append(failed, n)
		}
	}
	if len(failed) != 2 {
		t.Fatalf("failed notifications %+v", failed)
	}
	for _, n := range failed {
		want := ports.NotificationTarget{View: "schedules"}
		if n.Params["schedule"] == "a" {
			want = ports.NotificationTarget{Conversation: "conv-1"}
		}
		if n.Target != want || n.Source != "schedules" {
			t.Errorf("%+v, want target %+v", n, want)
		}
	}
}

// A store that cannot list keeps the loop alive on its 30 s wait.
func TestDueFailureWaits(t *testing.T) {
	r := newRig(t, everyMinute)
	r.store.dueErr = errors.New("locked")
	r.svc.Start(context.Background())
	if err := waitFor(func() bool { return r.clock.arms() >= 2 }); err != nil {
		t.Fatal("the loops did not sleep")
	}
	r.clock.set(t0.Add(29 * time.Second))
	time.Sleep(20 * time.Millisecond)
	if r.clock.arms() != 2 {
		t.Errorf("woke before 30 s: %d waits", r.clock.arms())
	}
}

// Validate holds the rules of Create and writes nothing; an agent_turn on
// a conversation created incognito is refused, a reminder from it is not
// (D17); a past time tells the current local time and its weekday (D18).
func TestValidateAndIncognito(t *testing.T) {
	store := newMemStore()
	svc, err := schedule.New(schedule.Deps{
		Schedules: store, Jobs: store, Notifier: &notes{}, Next: everyMinute, Clock: &fakeClock{now: t0},
		IsIncognito: func(id ports.ConversationID) bool { return id == "secret" },
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	soon := t0.Add(time.Hour)
	agent := schedule.Draft{Kind: ports.ScheduleAgentTurn, Conversation: "secret", Text: "x", At: soon}
	if err := svc.Validate(ctx, agent); codeOf(err) != errcode.ScheduleIncognito {
		t.Errorf("validate an agent_turn in incognito: %v", err)
	}
	if _, err := svc.Create(ctx, agent); codeOf(err) != errcode.ScheduleIncognito {
		t.Errorf("create an agent_turn in incognito: %v", err)
	}
	reminder := schedule.Draft{Kind: ports.ScheduleReminder, Conversation: "secret", Text: "x", At: soon}
	if err := svc.Validate(ctx, reminder); err != nil {
		t.Errorf("validate a reminder from an incognito conversation: %v", err)
	}
	clean := schedule.Draft{Kind: ports.ScheduleAgentTurn, Conversation: "open", Text: "x", At: soon}
	if err := svc.Validate(ctx, clean); err != nil {
		t.Errorf("validate an agent_turn: %v", err)
	}
	if len(store.schedules) != 0 {
		t.Errorf("Validate wrote: %+v", store.schedules)
	}
	err = svc.Validate(ctx, schedule.Draft{Kind: ports.ScheduleReminder, Text: "x", At: t0.Add(-time.Minute)})
	c, ok := errcode.As(err)
	local := t0.Local()
	if !ok || c.Code != errcode.ScheduleTimePast ||
		c.Params["now"] != local.Format(time.RFC3339) || c.Params["weekday"] != local.Weekday().String() {
		t.Errorf("a past time: %v, want time_past now=%s weekday=%s", err, local.Format(time.RFC3339), local.Weekday())
	}
	// Without IsIncognito, no conversation is incognito.
	if err := newRig(t, everyMinute).svc.Validate(ctx, agent); err != nil {
		t.Errorf("no incognito predicate: %v", err)
	}
}
