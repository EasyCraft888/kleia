package acceptance_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/cucumber/godog"
	"github.com/robfig/cron/v3"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/domain/schedule"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// scheduleDay is the reference instant of the schedules scenarios: Monday
// 23 November 2026, 09:00, in the machine's local time zone (D2, D18).
var scheduleDay = time.Date(2026, 11, 23, 9, 0, 0, 0, time.Local)

// scheduleSource is the notification source of the schedules (D15).
const scheduleSource = "schedules"

// scheduleClock is the injected clock of the loops (D3), modelled on
// mcpClock: time moves only when the scenario says so, and a wait elapses
// when the scenario moves the clock past its deadline. It counts the waits
// so a step can tell when both loops went back to sleep.
type scheduleClock struct {
	mu      sync.Mutex
	now     time.Time
	calls   int
	waiters []scheduleWaiter
}

type scheduleWaiter struct {
	deadline time.Time
	ch       chan time.Time
}

func (c *scheduleClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *scheduleClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	c.calls++
	c.waiters = append(c.waiters, scheduleWaiter{deadline: c.now.Add(d), ch: ch})
	return ch
}

// set moves the clock to t in one step and releases every wait whose
// deadline it reached, as a wake after sleep would. It returns the number
// of waits armed before the move.
func (c *scheduleClock) set(t time.Time) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
	kept := c.waiters[:0]
	for _, w := range c.waiters {
		if w.deadline.After(t) {
			kept = append(kept, w)
			continue
		}
		w.ch <- t
	}
	c.waiters = kept
	return c.calls
}

func (c *scheduleClock) armed() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

// cronNext is the next(expr, from) the composition root passes (D2):
// robfig/cron ParseStandard, a zero next occurrence being an error.
func cronNext(expr string, from time.Time) (time.Time, error) {
	s, err := cron.ParseStandard(expr)
	if err != nil {
		return time.Time{}, err
	}
	next := s.Next(from)
	if next.IsZero() {
		return time.Time{}, fmt.Errorf("cron %q has no next occurrence", expr)
	}
	return next, nil
}

// schedulesWorld drives schedule.Service over the real schedules database
// in a temporary folder, a scripted clock and a notifier that records.
type schedulesWorld struct {
	root  string
	path  string
	clock *scheduleClock
	notes *noteLog
	store *sqlite.Schedules
	svc   *schedule.Service
	ids   map[string]ports.ScheduleID // by the schedule's text
	mark  int                         // waits armed when the clock last moved
	err   error
	// incognito are the conversations created incognito (E22-3).
	incognito map[ports.ConversationID]bool
	// wire completes the service's dependencies each time it is built
	// (the runner and the notifier of the scheduled turns, E22-4).
	wire []func(*schedule.Deps)
}

func newSchedulesWorld() (*schedulesWorld, error) {
	tmp, err := os.MkdirTemp("", "kleia-schedules-")
	if err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		return nil, err
	}
	return &schedulesWorld{
		root:  root,
		path:  appdirs.In(filepath.Join(root, appdirs.Name)).Schedules,
		clock: &scheduleClock{now: scheduleDay},
		notes: &noteLog{},
		ids:   map[string]ports.ScheduleID{},

		incognito: map[ports.ConversationID]bool{},
	}, nil
}

// open opens the schedules database and builds the service on it, as the
// composition root does; the loops are not started.
func (w *schedulesWorld) open() error {
	if w.svc != nil {
		return nil
	}
	store, err := sqlite.OpenSchedules(context.Background(), w.path)
	if err != nil {
		return err
	}
	deps := schedule.Deps{
		Schedules: store,
		Jobs:      store,
		Notifier:  w.notes,
		Next:      cronNext,
		Clock:     w.clock,
	}
	withScheduleIncognito(&deps, func(id ports.ConversationID) bool { return w.incognito[id] })
	for _, wire := range w.wire {
		wire(&deps)
	}
	svc, err := schedule.New(deps)
	if err != nil {
		_ = store.Close()
		return err
	}
	w.store, w.svc = store, svc
	return nil
}

// quit stops the loops, then closes the database: the order of
// cmd/assistant (D5).
func (w *schedulesWorld) quit() error {
	if w.svc != nil {
		w.svc.Stop()
		w.svc = nil
	}
	if w.store != nil {
		err := w.store.Close()
		w.store = nil
		return err
	}
	return nil
}

// start launches both loops and waits until each went back to sleep once,
// so the first pass is behind the scenario.
func (w *schedulesWorld) start() error {
	if err := w.open(); err != nil {
		return err
	}
	w.mark = w.clock.armed()
	w.svc.Start(context.Background())
	return w.settle()
}

// settle waits until both loops armed a new wait since the clock last
// moved: the pass the move caused is over.
func (w *schedulesWorld) settle() error {
	if err := scheduleSoon(func() bool { return w.clock.armed() >= w.mark+2 }); err != nil {
		return errors.New("the loops did not go back to sleep on the clock")
	}
	time.Sleep(20 * time.Millisecond)
	return nil
}

func (w *schedulesWorld) at(hhmm string) (time.Time, error) {
	t, err := time.ParseInLocation("15:04", hhmm, time.Local)
	if err != nil {
		return time.Time{}, err
	}
	return time.Date(scheduleDay.Year(), scheduleDay.Month(), scheduleDay.Day(),
		t.Hour(), t.Minute(), 0, 0, time.Local), nil
}

func (w *schedulesWorld) moveTo(t time.Time) {
	w.mark = w.clock.set(t)
}

func (w *schedulesWorld) id(text string) (ports.ScheduleID, error) {
	id, ok := w.ids[text]
	if !ok {
		return "", fmt.Errorf("no schedule %q was created", text)
	}
	return id, nil
}

func (w *schedulesWorld) create(d schedule.Draft) error {
	if err := w.open(); err != nil {
		return err
	}
	id, err := w.svc.Create(context.Background(), d)
	if err != nil {
		return err
	}
	w.ids[d.Text] = id
	return nil
}

// query reads the database file the way a user's sqlite3 would, on a
// connection of its own.
func (w *schedulesWorld) query(q string, args ...any) (*sql.DB, *sql.Rows, error) {
	db, err := sql.Open("sqlite", "file:"+w.path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, nil, err
	}
	rows, err := db.QueryContext(context.Background(), q, args...)
	if err != nil {
		_ = db.Close()
		return nil, nil, err
	}
	return db, rows, nil
}

// jobStates lists the states of the jobs of a schedule, oldest first.
func (w *schedulesWorld) jobStates(id ports.ScheduleID) ([]string, error) {
	db, rows, err := w.query(`SELECT state FROM jobs WHERE schedule = ? ORDER BY id`, string(id))
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (w *schedulesWorld) phase(id ports.ScheduleID) (string, error) {
	db, rows, err := w.query(`SELECT phase FROM schedules WHERE id = ?`, string(id))
	if err != nil {
		return "", err
	}
	defer func() { _ = db.Close() }()
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return "", fmt.Errorf("the schedule %s is not in the database", id)
	}
	var p string
	if err := rows.Scan(&p); err != nil {
		return "", err
	}
	return p, rows.Err()
}

func (w *schedulesWorld) count(table string) (int, error) {
	db, rows, err := w.query(`SELECT count(*) FROM ` + table)
	if err != nil {
		return 0, err
	}
	defer func() { _ = db.Close() }()
	defer func() { _ = rows.Close() }()
	n := 0
	if rows.Next() {
		if err := rows.Scan(&n); err != nil {
			return 0, err
		}
	}
	return n, rows.Err()
}

func (w *schedulesWorld) notified(code string) []ports.Notification {
	var out []ports.Notification
	for _, n := range w.notes.list() {
		if n.Code == code {
			out = append(out, n)
		}
	}
	return out
}

func (w *schedulesWorld) notifiedFor(code string, id ports.ScheduleID) []ports.Notification {
	var out []ports.Notification
	for _, n := range w.notified(code) {
		if n.Params["schedule"] == string(id) {
			out = append(out, n)
		}
	}
	return out
}

// within checks cond, then lets the loops' longest wait (30 s, D4) elapse
// once if it does not hold yet.
func (w *schedulesWorld) within(cond func() bool) error {
	if scheduleSoon(cond) == nil {
		return nil
	}
	w.moveTo(w.clock.Now().Add(30 * time.Second))
	return scheduleSoon(cond)
}

// scheduleSoon polls cond for two seconds: the loops run on goroutines.
func scheduleSoon(cond func() bool) error {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return nil
		}
		time.Sleep(5 * time.Millisecond)
	}
	if cond() {
		return nil
	}
	return errors.New("timed out")
}

func sameNote(got ports.Notification, want ports.Notification) error {
	if got.Source != want.Source || got.Code != want.Code || got.Target != want.Target ||
		!maps.Equal(got.Params, want.Params) {
		return fmt.Errorf("notification %+v, want %+v", got, want)
	}
	return nil
}

func initSchedules(sc *godog.ScenarioContext) {
	var w *schedulesWorld
	initSchedulesScreen(sc, func() *schedulesWorld { return w })
	initSchedulesTool(sc, func() *schedulesWorld { return w })
	// Registered before the world's After: the turns stop before it quits.
	initScheduledTurns(sc, func() *schedulesWorld { return w })
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		var err error
		w, err = newSchedulesWorld()
		return ctx, err
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		err := w.quit()
		_ = os.RemoveAll(w.root)
		return ctx, err
	})

	step(sc, `^the user scheduled the reminder "([^"]+)" at (\d\d:\d\d)$`, func(text, hhmm string) error {
		at, err := w.at(hhmm)
		if err != nil {
			return err
		}
		return w.create(schedule.Draft{Kind: ports.ScheduleKind("reminder"), Text: text, At: at})
	})
	step(sc, `^the conversation "([^"]+)" scheduled the agent task "([^"]+)" at (\d\d:\d\d)$`,
		func(conv, text, hhmm string) error {
			at, err := w.at(hhmm)
			if err != nil {
				return err
			}
			return w.create(schedule.Draft{
				Kind: ports.ScheduleKind("agent_turn"), Conversation: ports.ConversationID(conv), Text: text, At: at,
			})
		})
	step(sc, `^the user schedules the reminder "([^"]+)" with the cron "([^"]+)"$`, func(text, expr string) error {
		if err := w.open(); err != nil {
			return err
		}
		_, w.err = w.svc.Create(context.Background(),
			schedule.Draft{Kind: ports.ScheduleKind("reminder"), Text: text, Cron: expr})
		return nil
	})
	step(sc, `^the user cancelled the schedule "([^"]+)"$`, func(text string) error {
		id, err := w.id(text)
		if err != nil {
			return err
		}
		return w.svc.Cancel(context.Background(), id)
	})

	step(sc, `^Kleia (?:is running|starts)$`, func() error { return w.start() })
	step(sc, `^Kleia stays closed until (\d\d:\d\d)$`, func(hhmm string) error {
		t, err := w.at(hhmm)
		if err != nil {
			return err
		}
		w.moveTo(t)
		return nil
	})
	step(sc, `^the clock reaches (\d\d:\d\d)$`, func(hhmm string) error {
		t, err := w.at(hhmm)
		if err != nil {
			return err
		}
		w.moveTo(t)
		return nil
	})
	step(sc, `^the machine sleeps and the clock jumps to (\d\d:\d\d) at once$`, func(hhmm string) error {
		t, err := w.at(hhmm)
		if err != nil {
			return err
		}
		w.moveTo(t)
		return nil
	})
	step(sc, `^the job of "([^"]+)" was claimed and Kleia stopped before delivering it$`, func(text string) error {
		id, err := w.id(text)
		if err != nil {
			return err
		}
		ctx := context.Background()
		now := w.clock.Now()
		// The occurrence the cron loop would have dispatched, then the
		// worker's claim; the process ends before Succeed.
		if err := w.store.Dispatch(ctx, id, now, time.Time{}); err != nil {
			return fmt.Errorf("dispatch: %w", err)
		}
		job, ok, err := w.store.Claim(ctx, now)
		if err != nil {
			return fmt.Errorf("claim: %w", err)
		}
		if !ok || job.Schedule != id {
			return fmt.Errorf("claimed %+v (ok %v), want the job of %s", job, ok, id)
		}
		return w.quit()
	})
	step(sc, `^Kleia starts again on the same database$`, func() error { return w.start() })
	step(sc, `^five minutes later the job of "([^"]+)" is still failed and no reminder was delivered$`,
		func(text string) error {
			id, err := w.id(text)
			if err != nil {
				return err
			}
			w.moveTo(w.clock.Now().Add(5 * time.Minute))
			if err := w.settle(); err != nil {
				return err
			}
			states, err := w.jobStates(id)
			if err != nil {
				return err
			}
			if len(states) != 1 || states[0] != "failed" {
				return fmt.Errorf("jobs of %q: %v, want [failed]", text, states)
			}
			if due := w.notified(ports.NotifyScheduleDue); len(due) != 0 {
				return fmt.Errorf("reminders delivered: %+v", due)
			}
			if failed := w.notifiedFor(ports.NotifyScheduleFailed, id); len(failed) != 1 {
				return fmt.Errorf("%d schedule.failed for %q, want 1", len(failed), text)
			}
			return nil
		})

	step(sc, `^within 30 seconds the reminder "([^"]+)" is delivered$`, func(text string) error {
		id, err := w.id(text)
		if err != nil {
			return err
		}
		if err := w.within(func() bool { return len(w.notifiedFor(ports.NotifyScheduleDue, id)) > 0 }); err != nil {
			return fmt.Errorf("the reminder %q was not delivered; notifications: %+v", text, w.notes.list())
		}
		return nil
	})
	step(sc, `^the notification names the schedule "([^"]+)" and carries no text$`, func(text string) error {
		id, err := w.id(text)
		if err != nil {
			return err
		}
		due := w.notified(ports.NotifyScheduleDue)
		if len(due) != 1 {
			return fmt.Errorf("%d schedule.due sent, want 1: %+v", len(due), due)
		}
		return sameNote(due[0], ports.Notification{
			Source: scheduleSource, Code: ports.NotifyScheduleDue,
			Params: map[string]string{"schedule": string(id)},
			Target: ports.NotificationTarget{View: "schedules"},
		})
	})
	step(sc, `^the schedule "([^"]+)" has exactly one job, (queued|succeeded|failed)$`, func(text, state string) error {
		id, err := w.id(text)
		if err != nil {
			return err
		}
		var states []string
		if scheduleSoon(func() bool {
			states, err = w.jobStates(id)
			return err == nil && len(states) == 1 && states[0] == state
		}) != nil {
			return fmt.Errorf("jobs of %q: %v (%w), want [%s]", text, states, err, state)
		}
		return nil
	})
	step(sc, `^the schedule "([^"]+)" has no job$`, func(text string) error {
		id, err := w.id(text)
		if err != nil {
			return err
		}
		states, err := w.jobStates(id)
		if err != nil {
			return err
		}
		if len(states) != 0 {
			return fmt.Errorf("jobs of %q: %v, want none", text, states)
		}
		return nil
	})
	step(sc, `^the schedule "([^"]+)" is (missed|fired|pending)$`, func(text, phase string) error {
		id, err := w.id(text)
		if err != nil {
			return err
		}
		var got string
		if scheduleSoon(func() bool {
			got, err = w.phase(id)
			return err == nil && got == phase
		}) != nil {
			return fmt.Errorf("the schedule %q is %q (%w), want %q", text, got, err, phase)
		}
		return nil
	})
	step(sc, `^the user is told once that schedules were missed$`, func() error {
		if err := w.settle(); err != nil {
			return err
		}
		missed := w.notified(ports.NotifyScheduleMissed)
		if len(missed) != 1 {
			return fmt.Errorf("%d schedule.missed sent, want 1: %+v", len(missed), missed)
		}
		return sameNote(missed[0], ports.Notification{
			Source: scheduleSource, Code: ports.NotifyScheduleMissed,
			Target: ports.NotificationTarget{View: "schedules"},
		})
	})
	step(sc, `^no reminder is delivered$`, func() error {
		if err := w.settle(); err != nil {
			return err
		}
		if due := w.notified(ports.NotifyScheduleDue); len(due) != 0 {
			return fmt.Errorf("reminders delivered: %+v", due)
		}
		return nil
	})
	step(sc, `^no reminder "([^"]+)" is delivered$`, func(text string) error {
		id, err := w.id(text)
		if err != nil {
			return err
		}
		if err := w.settle(); err != nil {
			return err
		}
		if due := w.notifiedFor(ports.NotifyScheduleDue, id); len(due) != 0 {
			return fmt.Errorf("the cancelled reminder was delivered: %+v", due)
		}
		return nil
	})
	step(sc, `^the job of "([^"]+)" is failed$`, func(text string) error {
		id, err := w.id(text)
		if err != nil {
			return err
		}
		var states []string
		if scheduleSoon(func() bool {
			states, err = w.jobStates(id)
			return err == nil && len(states) == 1 && states[0] == "failed"
		}) != nil {
			return fmt.Errorf("jobs of %q: %v (%w), want [failed]", text, states, err)
		}
		return nil
	})
	step(sc, `^the user is told that the schedule "([^"]+)" failed, on the schedules screen$`, func(text string) error {
		id, err := w.id(text)
		if err != nil {
			return err
		}
		var failed []ports.Notification
		if scheduleSoon(func() bool {
			failed = w.notifiedFor(ports.NotifyScheduleFailed, id)
			return len(failed) > 0
		}) != nil {
			return fmt.Errorf("no schedule.failed for %q; notifications: %+v", text, w.notes.list())
		}
		return sameNote(failed[0], ports.Notification{
			Source: scheduleSource, Code: ports.NotifyScheduleFailed,
			Params: map[string]string{"schedule": string(id)},
			Target: ports.NotificationTarget{View: "schedules"},
		})
	})
	step(sc, `^within 30 seconds the user is told that the schedule "([^"]+)" failed, in the conversation "([^"]+)"$`,
		func(text, conv string) error {
			id, err := w.id(text)
			if err != nil {
				return err
			}
			if w.within(func() bool { return len(w.notifiedFor(ports.NotifyScheduleFailed, id)) > 0 }) != nil {
				return fmt.Errorf("no schedule.failed for %q; notifications: %+v", text, w.notes.list())
			}
			failed := w.notifiedFor(ports.NotifyScheduleFailed, id)
			if len(failed) != 1 {
				return fmt.Errorf("%d schedule.failed for %q, want 1", len(failed), text)
			}
			return sameNote(failed[0], ports.Notification{
				Source: scheduleSource, Code: ports.NotifyScheduleFailed,
				Params: map[string]string{"schedule": string(id)},
				Target: ports.NotificationTarget{Conversation: ports.ConversationID(conv)},
			})
		})

	step(sc, `^the schedule is refused with the code "([^"]+)"$`, func(code string) error {
		coded, ok := errcode.As(w.err)
		if !ok || string(coded.Code) != code {
			return fmt.Errorf("error %w, want the code %s", w.err, code)
		}
		return nil
	})
	step(sc, `^no schedule and no job are written$`, func() error {
		for _, table := range []string{"schedules", "jobs"} {
			n, err := w.count(table)
			if err != nil {
				return err
			}
			if n != 0 {
				return fmt.Errorf("%d rows in %s, want none", n, table)
			}
		}
		return nil
	})
}
