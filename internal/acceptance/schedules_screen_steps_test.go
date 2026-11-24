package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/schedule"
	"github.com/easycraft/kleia/internal/ports"
)

// screenRow is a line of the schedules screen as the interface reads it
// across the Wails boundary: the JSON of wails.ScheduleView.
type screenRow struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Text         string `json:"text"`
	Cron         string `json:"cron,omitempty"`
	NextDue      string `json:"nextDue"`
	Phase        string `json:"phase"`
	Conversation string `json:"conversation,omitempty"`
}

// schedulesScreen is what the interface received from the bound schedules
// service (E22-2): the error of its last action, in the time zone of the
// machine (the local zone unless a scenario sets one).
type schedulesScreen struct {
	zone *time.Location
	err  error
}

// initSchedulesScreen holds the steps of the schedules screen (E22-2); the
// world is the one of initSchedules. The service is the bound one, on the
// schedule service the loops run; a step reads the screen through it.
func initSchedulesScreen(sc *godog.ScenarioContext, world func() *schedulesWorld) {
	var view *schedulesScreen
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		view = &schedulesScreen{zone: time.Local}
		return ctx, nil
	})
	screen := func() (*wails.SchedulesService, error) {
		w := world()
		if err := w.open(); err != nil {
			return nil, err
		}
		return wails.NewSchedulesService(w.svc, view.zone), nil
	}
	list := func() ([]screenRow, error) {
		s, err := screen()
		if err != nil {
			return nil, err
		}
		views, err := s.List()
		if err != nil {
			return nil, err
		}
		return roundTrip[[]screenRow](views)
	}
	act := func(text string, do func(s *wails.SchedulesService, id string) error) error {
		id, err := world().id(text)
		if err != nil {
			return err
		}
		s, err := screen()
		if err != nil {
			return err
		}
		view.err = do(s, string(id))
		return nil
	}
	// remember records the id of a schedule created on the screen, read
	// back from the list, so the steps of E22-1 find it by its text.
	remember := func(text string) error {
		rows, err := list()
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.Text == text {
				world().ids[text] = ports.ScheduleID(r.ID)
				return nil
			}
		}
		return fmt.Errorf("the schedule %q is not on the screen: %+v", text, rows)
	}

	step(sc, `^the machine's time zone is "([^"]+)"$`, func(name string) error {
		zone, err := time.LoadLocation(name)
		if err != nil {
			return err
		}
		view.zone = zone
		return nil
	})
	step(sc, `^the user scheduled the reminder "([^"]+)" with the cron "([^"]+)"$`, func(text, expr string) error {
		return world().create(scheduleDraftCron(text, expr))
	})
	step(sc, `^the user creates on the schedules screen the reminder "([^"]+)" at "([^"]+)"$`, func(text, at string) error {
		s, err := screen()
		if err != nil {
			return err
		}
		if _, view.err = s.CreateReminderAt(text, at); view.err == nil {
			return remember(text)
		}
		return nil
	})
	step(sc, `^the user creates on the schedules screen the reminder "([^"]+)" with the cron "([^"]+)"$`,
		func(text, expr string) error {
			s, err := screen()
			if err != nil {
				return err
			}
			if _, view.err = s.CreateReminderCron(text, expr); view.err == nil {
				return remember(text)
			}
			return nil
		})
	step(sc, `^the user opens the schedules screen$`, func() error {
		_, err := list()
		return err
	})
	step(sc, `^the user cancels "([^"]+)" on the schedules screen$`, func(text string) error {
		return act(text, func(s *wails.SchedulesService, id string) error { return s.Cancel(id) })
	})
	step(sc, `^the user dismisses "([^"]+)" on the schedules screen$`, func(text string) error {
		return act(text, func(s *wails.SchedulesService, id string) error { return s.Dismiss(id) })
	})
	step(sc, `^the user runs "([^"]+)" on the schedules screen$`, func(text string) error {
		return act(text, func(s *wails.SchedulesService, id string) error { return s.Run(id) })
	})
	step(sc, `^the user ran "([^"]+)" on the schedules screen$`, func(text string) error {
		if err := act(text, func(s *wails.SchedulesService, id string) error { return s.Run(id) }); err != nil {
			return err
		}
		return view.err
	})
	step(sc, `^the user runs "([^"]+)" through the schedules service$`, func(text string) error {
		w := world()
		id, err := w.id(text)
		if err != nil {
			return err
		}
		return w.svc.Run(context.Background(), id)
	})
	step(sc, `^the occurrence of "([^"]+)" due at (\d\d:\d\d) got a job that is still queued$`,
		func(text, hhmm string) error {
			w := world()
			id, err := w.id(text)
			if err != nil {
				return err
			}
			due, err := w.at(hhmm)
			if err != nil {
				return err
			}
			// What the cron loop does when it observes the occurrence in
			// time; Kleia is not running, so no worker claims the job.
			next, err := cronNext(scheduleCronOf(w, id), due)
			if err != nil {
				return err
			}
			return w.store.Dispatch(context.Background(), id, due, next)
		})
	step(sc, `^the occurrence of "([^"]+)" due at (\d\d:\d\d) was missed$`, func(text, hhmm string) error {
		w := world()
		id, err := w.id(text)
		if err != nil {
			return err
		}
		due, err := w.at(hhmm)
		if err != nil {
			return err
		}
		return w.store.MarkMissed(context.Background(), id, due)
	})

	step(sc, `^the schedules screen lists:$`, func(table *godog.Table) error {
		if view.err != nil {
			return fmt.Errorf("the last action was refused: %w", view.err)
		}
		want, err := screenRowsOf(table, view.zone)
		if err != nil {
			return err
		}
		var got []string
		// The loops run on goroutines: the screen is read again until it
		// shows what the scenario expects.
		if scheduleSoon(func() bool {
			rows, lErr := list()
			if lErr != nil {
				got = []string{lErr.Error()}
				return false
			}
			got = screenLines(rows)
			return slices.Equal(got, want)
		}) != nil {
			return sameText("schedules screen", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		return nil
	})
	step(sc, `^the schedules screen lists no schedule$`, func() error {
		if view.err != nil {
			return fmt.Errorf("the last action was refused: %w", view.err)
		}
		rows, err := list()
		if err != nil {
			return err
		}
		if len(rows) != 0 {
			return fmt.Errorf("the screen lists %v, want nothing", screenLines(rows))
		}
		return nil
	})
	step(sc, `^the schedules screen refuses with the error code "([^"]+)"$`, func(code string) error {
		return refusedWith(view.err, code, nil)
	})
	step(sc, `^the schedules screen refuses "([^"]+)" with the error code "([^"]+)"$`, func(text, code string) error {
		id, err := world().id(text)
		if err != nil {
			return err
		}
		return refusedWith(view.err, code, map[string]string{"id": string(id)})
	})
	step(sc, `^once the clock reaches (\d\d:\d\d), only the reminder "([^"]+)" is delivered$`,
		func(hhmm, text string) error {
			w := world()
			id, err := w.id(text)
			if err != nil {
				return err
			}
			t, err := w.at(hhmm)
			if err != nil {
				return err
			}
			w.moveTo(t)
			if w.within(func() bool { return len(w.notifiedFor(ports.NotifyScheduleDue, id)) > 0 }) != nil {
				return fmt.Errorf("the reminder %q was not delivered; notifications: %+v", text, w.notes.list())
			}
			if err := w.settle(); err != nil {
				return err
			}
			for _, n := range w.notified(ports.NotifyScheduleDue) {
				if n.Params["schedule"] != string(id) {
					return fmt.Errorf("another reminder was delivered: %+v", n)
				}
			}
			return nil
		})
	step(sc, `^the schedule "([^"]+)" is no longer stored$`, func(text string) error {
		w := world()
		id, err := w.id(text)
		if err != nil {
			return err
		}
		var n int
		if scheduleSoon(func() bool {
			n, err = w.countWhere("schedules", "id = ?", string(id))
			return err == nil && n == 0
		}) != nil {
			return fmt.Errorf("the schedule %q is still stored (%d rows, %w)", text, n, err)
		}
		return nil
	})
	step(sc, `^the schedule "([^"]+)" has exactly one job$`, func(text string) error {
		w := world()
		id, err := w.id(text)
		if err != nil {
			return err
		}
		var states []string
		_ = scheduleSoon(func() bool {
			states, err = w.jobStates(id)
			return err == nil && len(states) > 0
		})
		// A second job, if any, would be inserted by then.
		time.Sleep(50 * time.Millisecond)
		if states, err = w.jobStates(id); err != nil {
			return err
		}
		if len(states) != 1 {
			return fmt.Errorf("jobs of %q: %v, want exactly one", text, states)
		}
		return nil
	})
}

// scheduleDraftCron is a reminder repeating on a cron expression.
func scheduleDraftCron(text, expr string) schedule.Draft {
	return schedule.Draft{Kind: ports.ScheduleReminder, Text: text, Cron: expr}
}

// scheduleCronOf reads the cron expression of a stored schedule.
func scheduleCronOf(w *schedulesWorld, id ports.ScheduleID) string {
	db, rows, err := w.query(`SELECT cron FROM schedules WHERE id = ?`, string(id))
	if err != nil {
		return ""
	}
	defer func() { _ = db.Close() }()
	defer func() { _ = rows.Close() }()
	var expr string
	if rows.Next() {
		_ = rows.Scan(&expr)
	}
	return expr
}

// countWhere counts the rows of a table matching a condition.
func (w *schedulesWorld) countWhere(table, cond string, args ...any) (int, error) {
	db, rows, err := w.query(`SELECT count(*) FROM `+table+` WHERE `+cond, args...)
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

// screenRowsOf reads the expected lines of the screen; the due column is a
// local wall time, which the screen sends in RFC 3339 with its offset.
func screenRowsOf(table *godog.Table, zone *time.Location) ([]string, error) {
	var out []screenRow
	for i, row := range table.Rows {
		if i == 0 {
			continue
		}
		cells := row.Cells
		if len(cells) != 5 {
			return nil, fmt.Errorf("row %d: want text | kind | phase | due | cron", i)
		}
		due, err := time.ParseInLocation("2006-01-02T15:04", cells[3].Value, zone)
		if err != nil {
			return nil, err
		}
		out = append(out, screenRow{
			Text: cells[0].Value, Kind: cells[1].Value, Phase: cells[2].Value,
			NextDue: due.Format(time.RFC3339), Cron: cells[4].Value,
		})
	}
	return screenLines(out), nil
}

// screenLines renders lines comparably, sorted by text: the order of the
// screen is the panel's (frontend scenarios), not the service's.
func screenLines(rows []screenRow) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, strings.Join([]string{r.Text, r.Kind, r.Phase, r.NextDue, r.Cron}, " | "))
	}
	slices.Sort(out)
	return out
}

// refusedWith checks the error code (and, when given, the parameters) the
// interface receives for a refused call.
func refusedWith(err error, code string, params map[string]string) error {
	if err == nil {
		return errors.New("the action was not refused")
	}
	var sent wails.ErrorPayload
	if jErr := json.Unmarshal(wails.MarshalError(err), &sent); jErr != nil {
		return jErr
	}
	if string(sent.Code) != code {
		return fmt.Errorf("error code %q, want %q: %w", sent.Code, code, err)
	}
	if params != nil && !maps.Equal(sent.Params, params) {
		return fmt.Errorf("error params %v, want %v", sent.Params, params)
	}
	return nil
}
