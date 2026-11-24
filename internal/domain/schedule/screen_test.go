package schedule_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/schedule"
	"github.com/easycraft/kleia/internal/ports"
)

// changedRig is a rig whose service counts its Changed calls.
func changedRig(t *testing.T) (*rig, *atomic.Int32) {
	t.Helper()
	r := &rig{store: newMemStore(), clock: &fakeClock{now: t0}, notes: &notes{}}
	var changed atomic.Int32
	svc, err := schedule.New(schedule.Deps{
		Schedules: r.store, Jobs: r.store, Notifier: r.notes, Next: everyMinute, Clock: r.clock,
		Changed: func() { changed.Add(1) },
	})
	if err != nil {
		t.Fatal(err)
	}
	r.svc = svc
	t.Cleanup(svc.Stop)
	return r, &changed
}

func putMissed(t *testing.T, r *rig, sc ports.Schedule) {
	t.Helper()
	sc.Phase = ports.ScheduleMissed
	if err := r.store.Put(context.Background(), sc); err != nil {
		t.Fatal(err)
	}
}

func TestRunAMissedReminderInsertsOneJobAndChangesOnce(t *testing.T) {
	r, changed := changedRig(t)
	ctx := context.Background()
	putMissed(t, r, ports.Schedule{ID: "r", Kind: ports.ScheduleReminder, NextDue: t0.Add(-time.Hour)})
	if err := r.svc.Run(ctx, "r"); err != nil {
		t.Fatal(err)
	}
	if sc, _ := r.store.schedule("r"); sc.Phase != ports.ScheduleFired || !sc.NextDue.Equal(t0.Add(-time.Hour)) {
		t.Errorf("after run %+v, want fired at its due time", sc)
	}
	if got := r.store.states()[ports.JobQueued]; got != 1 {
		t.Errorf("%d queued jobs, want 1", got)
	}
	if changed.Load() != 1 {
		t.Errorf("%d changes, want 1", changed.Load())
	}
	if err := r.svc.Run(ctx, "r"); !errors.Is(err, ports.ErrScheduleState) {
		t.Errorf("second run: %v, want ErrScheduleState", err)
	}
	if err := r.svc.Run(ctx, "nope"); !errors.Is(err, ports.ErrScheduleNotFound) {
		t.Errorf("unknown run: %v", err)
	}
	if changed.Load() != 1 {
		t.Errorf("a refusal changed: %d", changed.Load())
	}
}

func TestRunAMissedCronGoesBackToPendingAtTheNextFutureOccurrence(t *testing.T) {
	r, _ := changedRig(t)
	ctx := context.Background()
	putMissed(t, r, ports.Schedule{ID: "c", Kind: ports.ScheduleReminder, Cron: "* * * * *", NextDue: t0.Add(-time.Hour)})
	if err := r.svc.Run(ctx, "c"); err != nil {
		t.Fatal(err)
	}
	if sc, _ := r.store.schedule("c"); sc.Phase != ports.SchedulePending || !sc.NextDue.Equal(t0.Add(time.Minute)) {
		t.Errorf("after run %+v, want pending at %v", sc, t0.Add(time.Minute))
	}
	// Missed again while its job is still queued: refused, unchanged.
	putMissed(t, r, ports.Schedule{ID: "c", Kind: ports.ScheduleReminder, Cron: "* * * * *", NextDue: t0.Add(time.Minute)})
	if err := r.svc.Run(ctx, "c"); !errors.Is(err, ports.ErrJobPending) {
		t.Errorf("run with a queued job: %v, want ErrJobPending", err)
	}
	putMissed(t, r, ports.Schedule{ID: "bad", Kind: ports.ScheduleReminder, Cron: "0 9 * * 1", NextDue: t0})
	if err := r.svc.Run(ctx, "bad"); err == nil {
		t.Error("a cron without a next occurrence was run")
	}
}

func TestRunRefusesAPendingSchedule(t *testing.T) {
	r, _ := changedRig(t)
	if err := r.store.Put(context.Background(), ports.Schedule{
		ID: "p", Kind: ports.ScheduleReminder, NextDue: t0.Add(time.Hour), Phase: ports.SchedulePending,
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Run(context.Background(), "p"); !errors.Is(err, ports.ErrScheduleState) {
		t.Errorf("pending run: %v, want ErrScheduleState", err)
	}
}

func TestDismiss(t *testing.T) {
	r, changed := changedRig(t)
	ctx := context.Background()
	putMissed(t, r, ports.Schedule{ID: "m", Kind: ports.ScheduleReminder, NextDue: t0.Add(-time.Hour)})
	putMissed(t, r, ports.Schedule{ID: "c", Kind: ports.ScheduleReminder, Cron: "* * * * *", NextDue: t0.Add(-time.Hour)})
	putMissed(t, r, ports.Schedule{ID: "bad", Kind: ports.ScheduleReminder, Cron: "0 9 * * 1", NextDue: t0})
	for _, id := range []ports.ScheduleID{"m", "c"} {
		if err := r.svc.Dismiss(ctx, id); err != nil {
			t.Fatalf("dismiss %s: %v", id, err)
		}
	}
	if _, ok := r.store.schedule("m"); ok {
		t.Error("a dismissed one-shot is still stored")
	}
	if sc, _ := r.store.schedule("c"); sc.Phase != ports.SchedulePending || !sc.NextDue.Equal(t0.Add(time.Minute)) {
		t.Errorf("dismissed cron %+v, want pending at the next minute", sc)
	}
	if err := r.svc.Dismiss(ctx, "c"); !errors.Is(err, ports.ErrScheduleState) {
		t.Errorf("pending dismiss: %v, want ErrScheduleState", err)
	}
	if err := r.svc.Dismiss(ctx, "nope"); !errors.Is(err, ports.ErrScheduleNotFound) {
		t.Errorf("unknown dismiss: %v", err)
	}
	if err := r.svc.Dismiss(ctx, "bad"); err == nil {
		t.Error("a cron without a next occurrence was dismissed")
	}
	if changed.Load() != 2 {
		t.Errorf("%d changes, want 2", changed.Load())
	}
}

func TestListAndTheChangesOfCreateAndCancel(t *testing.T) {
	r, changed := changedRig(t)
	ctx := context.Background()
	id, err := r.svc.Create(ctx, schedule.Draft{Kind: ports.ScheduleReminder, Text: "x", At: t0.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if list, err := r.svc.List(ctx); err != nil || len(list) != 1 || list[0].ID != id {
		t.Fatalf("list %+v, %v", list, err)
	}
	if err := r.svc.Cancel(ctx, id); err != nil {
		t.Fatal(err)
	}
	if list, err := r.svc.List(ctx); err != nil || len(list) != 0 {
		t.Fatalf("list after cancel %+v, %v", list, err)
	}
	if changed.Load() != 2 {
		t.Errorf("%d changes, want 2", changed.Load())
	}
	r.store.listErr = errors.New("disk")
	if _, err := r.svc.List(ctx); err == nil {
		t.Error("a list error was swallowed")
	}
	if err := r.svc.Run(ctx, id); err == nil {
		t.Error("a list error was swallowed by run")
	}
}

func TestTheLoopsSignalTheirWrites(t *testing.T) {
	r, changed := changedRig(t)
	ctx := context.Background()
	for _, id := range []ports.ScheduleID{"a", "b"} {
		if err := r.store.Put(ctx, ports.Schedule{
			ID: id, Kind: ports.ScheduleReminder, NextDue: t0.Add(time.Minute), Phase: ports.SchedulePending,
		}); err != nil {
			t.Fatal(err)
		}
	}
	r.start(t)
	r.clock.set(t0.Add(time.Minute))
	if err := waitFor(func() bool { return changed.Load() == 2 }); err != nil {
		t.Fatalf("%d changes after two dispatches, want 2", changed.Load())
	}
	if err := r.store.Put(ctx, ports.Schedule{
		ID: "late", Kind: ports.ScheduleReminder, NextDue: t0, Phase: ports.SchedulePending,
	}); err != nil {
		t.Fatal(err)
	}
	r.clock.set(t0.Add(10 * time.Minute))
	if err := waitFor(func() bool { return changed.Load() == 3 }); err != nil {
		t.Fatalf("%d changes after a missed one, want 3", changed.Load())
	}
}
