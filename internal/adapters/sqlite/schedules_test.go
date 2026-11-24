package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

var scheduleT0 = time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC)

func openSchedules(t *testing.T) (*Schedules, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data", "schedules.db")
	s, err := OpenSchedules(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

func putSchedule(t *testing.T, s *Schedules, sc ports.Schedule) {
	t.Helper()
	if err := s.Put(context.Background(), sc); err != nil {
		t.Fatal(err)
	}
}

func dueOne(t *testing.T, s *Schedules, id ports.ScheduleID) (ports.Schedule, bool) {
	t.Helper()
	list, err := s.Due(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, sc := range list {
		if sc.ID == id {
			return sc, true
		}
	}
	return ports.Schedule{}, false
}

func scheduleRow(t *testing.T, s *Schedules, id ports.ScheduleID) (ports.Schedule, bool) {
	t.Helper()
	sc, err := scanSchedule(s.db.QueryRowContext(context.Background(),
		`SELECT id, kind, conversation, text, cron, next_due, phase, cancelled FROM schedules WHERE id = ?`, string(id)))
	if errors.Is(err, sql.ErrNoRows) {
		return ports.Schedule{}, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return sc, true
}

func jobCount(t *testing.T, s *Schedules) int {
	t.Helper()
	var n int
	if err := s.db.QueryRowContext(context.Background(), `SELECT count(*) FROM jobs`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Dispatch is one transaction: a second job while one is queued is
// ErrJobPending and the schedule's next due time does not move.
func TestDispatchIsAtomic(t *testing.T) {
	ctx := context.Background()
	s, _ := openSchedules(t)
	cron := ports.Schedule{ID: "c", Kind: ports.ScheduleReminder, Text: "Weekly", Cron: "0 9 * * 1",
		NextDue: scheduleT0, Phase: ports.SchedulePending}
	putSchedule(t, s, cron)
	week := scheduleT0.Add(7 * 24 * time.Hour)
	if err := s.Dispatch(ctx, "c", scheduleT0, week); err != nil {
		t.Fatal(err)
	}
	if sc, _ := dueOne(t, s, "c"); !sc.NextDue.Equal(week) {
		t.Fatalf("next due %v, want %v", sc.NextDue, week)
	}
	err := s.Dispatch(ctx, "c", week, week.Add(7*24*time.Hour))
	if !errors.Is(err, ports.ErrJobPending) {
		t.Fatalf("second dispatch: %v, want ErrJobPending", err)
	}
	if sc, _ := dueOne(t, s, "c"); !sc.NextDue.Equal(week) {
		t.Errorf("rolled back dispatch moved next due to %v", sc.NextDue)
	}
	if n := jobCount(t, s); n != 1 {
		t.Errorf("%d jobs, want 1", n)
	}
	// A stale occurrence is refused.
	if err := s.Dispatch(ctx, "c", scheduleT0, week); !errors.Is(err, ports.ErrScheduleState) {
		t.Errorf("stale due: %v, want ErrScheduleState", err)
	}
	if err := s.Dispatch(ctx, "nope", scheduleT0, time.Time{}); !errors.Is(err, ports.ErrScheduleNotFound) {
		t.Errorf("unknown: %v", err)
	}
	// A cron needs a next occurrence after its due time.
	putSchedule(t, s, ports.Schedule{ID: "c2", Kind: ports.ScheduleReminder, Text: "x", Cron: "* * * * *",
		NextDue: scheduleT0, Phase: ports.SchedulePending})
	if err := s.Dispatch(ctx, "c2", scheduleT0, time.Time{}); err == nil {
		t.Error("a cron dispatched without a next occurrence")
	}
	if _, ok := dueOne(t, s, "c2"); !ok {
		t.Error("the refused cron left the due list")
	}
}

// A one-shot reminder is fired, a one-shot agent_turn is deleted; both
// leave one job copied from the schedule.
func TestDispatchConsumesOneShots(t *testing.T) {
	ctx := context.Background()
	s, _ := openSchedules(t)
	putSchedule(t, s, ports.Schedule{ID: "r", Kind: ports.ScheduleReminder, Text: "Call", NextDue: scheduleT0})
	putSchedule(t, s, ports.Schedule{ID: "a", Kind: ports.ScheduleAgentTurn, Conversation: "conv-1",
		Text: "Summarise", NextDue: scheduleT0, Phase: ports.SchedulePending})
	for _, id := range []ports.ScheduleID{"r", "a"} {
		if err := s.Dispatch(ctx, id, scheduleT0, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	if sc, ok := scheduleRow(t, s, "r"); !ok || sc.Phase != ports.ScheduleFired {
		t.Errorf("reminder %+v (found %v), want fired", sc, ok)
	}
	if _, ok := scheduleRow(t, s, "a"); ok {
		t.Error("the one-shot agent_turn is still stored")
	}
	if err := s.Dispatch(ctx, "r", scheduleT0, time.Time{}); !errors.Is(err, ports.ErrScheduleState) {
		t.Errorf("fired dispatch: %v", err)
	}
	first, ok, err := s.Claim(ctx, scheduleT0)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	second, ok, err := s.Claim(ctx, scheduleT0)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if first.Schedule != "r" || first.Kind != ports.ScheduleReminder || first.Text != "Call" ||
		first.State != ports.JobRunning || !first.NotBefore.Equal(scheduleT0) {
		t.Errorf("first claim %+v", first)
	}
	if second.Schedule != "a" || second.Conversation != "conv-1" || second.Kind != ports.ScheduleAgentTurn {
		t.Errorf("second claim %+v", second)
	}
}

func TestScheduleCancelAndMissed(t *testing.T) {
	ctx := context.Background()
	s, _ := openSchedules(t)
	putSchedule(t, s, ports.Schedule{ID: "r", Kind: ports.ScheduleReminder, Text: "Call", NextDue: scheduleT0})
	putSchedule(t, s, ports.Schedule{ID: "m", Kind: ports.ScheduleReminder, Text: "Water", NextDue: scheduleT0})
	if err := s.Put(ctx, ports.Schedule{Kind: ports.ScheduleReminder}); err == nil {
		t.Error("a schedule without an id was stored")
	}
	if err := s.Put(ctx, ports.Schedule{ID: "r", Kind: ports.ScheduleReminder, NextDue: scheduleT0}); err == nil {
		t.Error("a duplicate id was stored")
	}
	if err := s.Cancel(ctx, "r"); err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(ctx, "r"); err != nil {
		t.Errorf("second cancel: %v", err)
	}
	if err := s.Cancel(ctx, "nope"); !errors.Is(err, ports.ErrScheduleNotFound) {
		t.Errorf("unknown cancel: %v", err)
	}
	if _, ok := dueOne(t, s, "r"); ok {
		t.Error("a cancelled schedule is due")
	}
	if err := s.Dispatch(ctx, "r", scheduleT0, time.Time{}); !errors.Is(err, ports.ErrScheduleState) {
		t.Errorf("cancelled dispatch: %v", err)
	}
	if err := s.MarkMissed(ctx, "r", scheduleT0); !errors.Is(err, ports.ErrScheduleState) {
		t.Errorf("cancelled missed: %v", err)
	}
	if err := s.MarkMissed(ctx, "m", scheduleT0.Add(time.Minute)); !errors.Is(err, ports.ErrScheduleState) {
		t.Errorf("other occurrence missed: %v", err)
	}
	if err := s.MarkMissed(ctx, "m", scheduleT0); err != nil {
		t.Fatal(err)
	}
	if sc, _ := scheduleRow(t, s, "m"); sc.Phase != ports.ScheduleMissed {
		t.Errorf("phase %s, want missed", sc.Phase)
	}
	// A missed one-shot is run once: fired, then never again.
	if err := s.Dispatch(ctx, "m", scheduleT0, time.Time{}); err != nil {
		t.Errorf("missed dispatch: %v", err)
	}
	if sc, _ := scheduleRow(t, s, "m"); sc.Phase != ports.ScheduleFired {
		t.Errorf("phase %s, want fired", sc.Phase)
	}
	if err := s.Dispatch(ctx, "m", scheduleT0, time.Time{}); !errors.Is(err, ports.ErrScheduleState) {
		t.Errorf("fired dispatch: %v", err)
	}
}

// List shows every phase but the cancelled; Dismiss deletes a missed
// one-shot and a fired reminder, moves a missed cron to next, and refuses
// a pending or cancelled one.
func TestListAndDismiss(t *testing.T) {
	ctx := context.Background()
	s, _ := openSchedules(t)
	next := scheduleT0.Add(24 * time.Hour)
	putSchedule(t, s, ports.Schedule{ID: "p", Kind: ports.ScheduleReminder, NextDue: scheduleT0.Add(time.Hour)})
	putSchedule(t, s, ports.Schedule{ID: "m", Kind: ports.ScheduleReminder, NextDue: scheduleT0,
		Phase: ports.ScheduleMissed})
	putSchedule(t, s, ports.Schedule{ID: "f", Kind: ports.ScheduleReminder, NextDue: scheduleT0.Add(-time.Hour),
		Phase: ports.ScheduleFired})
	putSchedule(t, s, ports.Schedule{ID: "c", Kind: ports.ScheduleReminder, Cron: "0 9 * * *", NextDue: scheduleT0,
		Phase: ports.ScheduleMissed})
	putSchedule(t, s, ports.Schedule{ID: "x", Kind: ports.ScheduleReminder, NextDue: scheduleT0,
		Phase: ports.ScheduleMissed, Cancelled: true})
	list, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ids []ports.ScheduleID
	for _, sc := range list {
		ids = append(ids, sc.ID)
	}
	if want := []ports.ScheduleID{"f", "c", "m", "p"}; !slices.Equal(ids, want) {
		t.Fatalf("listed %v, want %v", ids, want)
	}
	for _, id := range []ports.ScheduleID{"p", "x"} {
		if err := s.Dismiss(ctx, id, next); !errors.Is(err, ports.ErrScheduleState) {
			t.Errorf("dismiss %s: %v, want ErrScheduleState", id, err)
		}
	}
	if err := s.Dismiss(ctx, "nope", next); !errors.Is(err, ports.ErrScheduleNotFound) {
		t.Errorf("dismiss unknown: %v", err)
	}
	if err := s.Dismiss(ctx, "c", scheduleT0); err == nil {
		t.Error("a cron dismissed to a next not after its due time")
	}
	for _, id := range []ports.ScheduleID{"m", "f", "c"} {
		if err := s.Dismiss(ctx, id, next); err != nil {
			t.Fatalf("dismiss %s: %v", id, err)
		}
	}
	for _, id := range []ports.ScheduleID{"m", "f"} {
		if _, ok := scheduleRow(t, s, id); ok {
			t.Errorf("%s is still stored", id)
		}
	}
	if sc, _ := scheduleRow(t, s, "c"); sc.Phase != ports.SchedulePending || !sc.NextDue.Equal(next) {
		t.Errorf("cron %+v, want pending at %v", sc, next)
	}
}

// Run on a missed cron: one job, the schedule pending at next.
func TestDispatchOnAMissedCron(t *testing.T) {
	ctx := context.Background()
	s, _ := openSchedules(t)
	next := scheduleT0.Add(24 * time.Hour)
	putSchedule(t, s, ports.Schedule{ID: "c", Kind: ports.ScheduleReminder, Cron: "0 9 * * *", NextDue: scheduleT0,
		Phase: ports.ScheduleMissed})
	if err := s.Dispatch(ctx, "c", scheduleT0, next); err != nil {
		t.Fatal(err)
	}
	if sc, _ := scheduleRow(t, s, "c"); sc.Phase != ports.SchedulePending || !sc.NextDue.Equal(next) {
		t.Errorf("cron %+v, want pending at %v", sc, next)
	}
	if n := jobCount(t, s); n != 1 {
		t.Errorf("%d jobs, want 1", n)
	}
}

// Claim honours not_before and order; ended jobs are terminal; a running
// job found at startup is failed and returned, never claimed again.
func TestJobLifecycle(t *testing.T) {
	ctx := context.Background()
	s, path := openSchedules(t)
	for i, id := range []ports.ScheduleID{"b", "a", "c"} {
		putSchedule(t, s, ports.Schedule{ID: id, Kind: ports.ScheduleReminder, Text: string(id),
			NextDue: scheduleT0.Add(time.Duration(i) * time.Minute)})
		if err := s.Dispatch(ctx, id, scheduleT0.Add(time.Duration(i)*time.Minute), time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok, err := s.Claim(ctx, scheduleT0.Add(-time.Second)); err != nil || ok {
		t.Fatalf("claimed before not_before: %v %v", ok, err)
	}
	j1, ok, err := s.Claim(ctx, scheduleT0.Add(time.Hour))
	if err != nil || !ok || j1.Schedule != "b" {
		t.Fatalf("first claim %+v %v %v", j1, ok, err)
	}
	j2, _, _ := s.Claim(ctx, scheduleT0.Add(time.Hour))
	if err := s.Succeed(ctx, j1.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Succeed(ctx, j1.ID); !errors.Is(err, ports.ErrJobState) {
		t.Errorf("second succeed: %v", err)
	}
	if err := s.Fail(ctx, j1.ID); !errors.Is(err, ports.ErrJobState) {
		t.Errorf("fail after succeed: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = OpenSchedules(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	failed, err := s.FailRunning(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(failed) != 1 || failed[0].ID != j2.ID || failed[0].State != ports.JobFailed {
		t.Fatalf("failed running %+v, want job %d", failed, j2.ID)
	}
	j3, ok, err := s.Claim(ctx, scheduleT0.Add(time.Hour))
	if err != nil || !ok || j3.Schedule != "c" {
		t.Fatalf("third claim %+v %v %v", j3, ok, err)
	}
	if err := s.Fail(ctx, j3.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Claim(ctx, scheduleT0.Add(time.Hour)); ok {
		t.Error("an ended job was claimed")
	}
	if again, _ := s.FailRunning(ctx); len(again) != 0 {
		t.Errorf("failed again %+v", again)
	}
}

// Release puts a running job back in the queue at its new not_before, in
// nanoseconds; a job that is not running is ErrJobState, and the released
// job keeps its schedule's single pending slot.
func TestJobRelease(t *testing.T) {
	ctx := context.Background()
	s, _ := openSchedules(t)
	putSchedule(t, s, ports.Schedule{ID: "a", Kind: ports.ScheduleAgentTurn, Conversation: "conv-1",
		Text: "a", NextDue: scheduleT0, Cron: "* * * * *"})
	if err := s.Dispatch(ctx, "a", scheduleT0, scheduleT0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.Release(ctx, 1, scheduleT0); !errors.Is(err, ports.ErrJobState) {
		t.Errorf("release of a queued job: %v", err)
	}
	j, ok, err := s.Claim(ctx, scheduleT0)
	if err != nil || !ok {
		t.Fatalf("claim %+v %v %v", j, ok, err)
	}
	later := scheduleT0.Add(time.Minute + 123*time.Nanosecond)
	if err := s.Release(ctx, j.ID, later); err != nil {
		t.Fatal(err)
	}
	if err := s.Release(ctx, j.ID, later); !errors.Is(err, ports.ErrJobState) {
		t.Errorf("second release: %v", err)
	}
	if err := s.Dispatch(ctx, "a", scheduleT0.Add(time.Minute), scheduleT0.Add(2*time.Minute)); !errors.Is(err, ports.ErrJobPending) {
		t.Errorf("dispatch while released job queued: %v", err)
	}
	if _, ok, _ := s.Claim(ctx, later.Add(-time.Nanosecond)); ok {
		t.Error("claimed before the new not_before")
	}
	again, ok, err := s.Claim(ctx, later)
	if err != nil || !ok || again.ID != j.ID || !again.NotBefore.Equal(later) {
		t.Fatalf("claim after release %+v %v %v, want job %d not before %v", again, ok, err, j.ID, later)
	}
	if err := s.Release(ctx, 99, later); !errors.Is(err, ports.ErrJobState) {
		t.Errorf("release of an unknown job: %v", err)
	}
}

// CancelByConversation cancels every agent_turn of a conversation, and only
// those; a conversation with none is not an error.
func TestCancelByConversation(t *testing.T) {
	ctx := context.Background()
	s, _ := openSchedules(t)
	for _, sc := range []ports.Schedule{
		{ID: "a1", Kind: ports.ScheduleAgentTurn, Conversation: "conv-1", Text: "a1", NextDue: scheduleT0, Cron: "* * * * *"},
		{ID: "a2", Kind: ports.ScheduleAgentTurn, Conversation: "conv-1", Text: "a2", NextDue: scheduleT0, Phase: ports.ScheduleMissed},
		{ID: "b", Kind: ports.ScheduleAgentTurn, Conversation: "conv-2", Text: "b", NextDue: scheduleT0, Cron: "* * * * *"},
		{ID: "r", Kind: ports.ScheduleReminder, Text: "r", NextDue: scheduleT0},
	} {
		putSchedule(t, s, sc)
	}
	// a1 and b each have a queued job.
	for _, id := range []ports.ScheduleID{"a1", "b"} {
		if err := s.Dispatch(ctx, id, scheduleT0, scheduleT0.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CancelByConversation(ctx, "conv-1"); err != nil {
		t.Fatal(err)
	}
	// a1's queued job is failed with its schedule; b's stays queued.
	if j, ok, err := s.Claim(ctx, scheduleT0); err != nil || !ok || j.Schedule != "b" {
		t.Errorf("claim %+v %v %v, want b's job", j, ok, err)
	}
	if _, ok, err := s.Claim(ctx, scheduleT0); err != nil || ok {
		t.Errorf("a job of a cancelled schedule is still queued: %v %v", ok, err)
	}
	list, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var left []ports.ScheduleID
	for _, sc := range list {
		left = append(left, sc.ID)
	}
	slices.Sort(left)
	if want := []ports.ScheduleID{"b", "r"}; !slices.Equal(left, want) {
		t.Errorf("left %v, want %v", left, want)
	}
	if err := s.CancelByConversation(ctx, "conv-1"); err != nil {
		t.Errorf("again: %v", err)
	}
	if err := s.CancelByConversation(ctx, "none"); err != nil {
		t.Errorf("no schedule: %v", err)
	}
}

// A Dispatch while another connection holds the write lock waits for it
// instead of failing: its transaction takes the lock at BEGIN, before its
// read, so the busy timeout applies.
func TestDispatchWaitsForAnotherWriter(t *testing.T) {
	ctx := context.Background()
	s, path := openSchedules(t)
	putSchedule(t, s, ports.Schedule{ID: "a", Kind: ports.ScheduleReminder, Text: "a", NextDue: scheduleT0})
	other, err := OpenSchedules(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Close() })
	tx, err := other.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE jobs SET state = state`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Dispatch(ctx, "a", scheduleT0, time.Time{}) }()
	time.Sleep(50 * time.Millisecond)
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("dispatch while another connection wrote: %v", err)
	}
	if n := jobCount(t, s); n != 1 {
		t.Errorf("%d jobs, want 1", n)
	}
}

// Cancel fails the queued job of the cancelled schedule in the same
// transaction; a running job, and the jobs of other schedules, are left
// alone.
func TestCancelFailsTheQueuedJob(t *testing.T) {
	ctx := context.Background()
	s, _ := openSchedules(t)
	for _, id := range []ports.ScheduleID{"q", "r", "other"} {
		putSchedule(t, s, ports.Schedule{ID: id, Kind: ports.ScheduleReminder, Text: string(id),
			NextDue: scheduleT0, Cron: "* * * * *"})
	}
	// r's job is claimed first (running), q's and other's stay queued.
	if err := s.Dispatch(ctx, "r", scheduleT0, scheduleT0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Claim(ctx, scheduleT0); err != nil || !ok {
		t.Fatalf("claim: %v %v", ok, err)
	}
	for _, id := range []ports.ScheduleID{"q", "other"} {
		if err := s.Dispatch(ctx, id, scheduleT0, scheduleT0.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []ports.ScheduleID{"q", "r"} {
		if err := s.Cancel(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]string{"q": "failed", "r": "running", "other": "queued"}
	rows, err := s.db.QueryContext(ctx, `SELECT schedule, state FROM jobs`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	got := map[string]string{}
	for rows.Next() {
		var sc, state string
		if err := rows.Scan(&sc, &state); err != nil {
			t.Fatal(err)
		}
		got[sc] = state
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for sc, state := range want {
		if got[sc] != state || len(got) != len(want) {
			t.Errorf("job states %v, want %v", got, want)
			break
		}
	}
}
