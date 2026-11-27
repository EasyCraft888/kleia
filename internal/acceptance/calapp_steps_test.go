package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/calapp"
	"github.com/easycraft/kleia/internal/modules/calendar/calapp/calapptest"
	"github.com/easycraft/kleia/internal/modules/module"
)

// Steps of the calendar apps installed on the computer (E29-3, ADR 0080 §
// Installed apps): the calendar module wired as cmd/assistant wires it
// (calapp.Wire), on the fake app of calapptest behind the automation
// bridge in place of osascript or PowerShell, and the installation the
// scenario says in place of calapp.Detect. The connect step is the
// module's (calendar.AccountConnector, as the settings call it); an
// account is saved as the settings save what it filled in. The events are
// read and written through the ports, as the tools do; a refusal carries
// the code calendar.ErrorCode gives it.

// calAppStore is the StoreID of the Outlook account of the scenarios.
const calAppStore = "00AB12CD"

// calAppWorld is one scenario.
type calAppWorld struct {
	app       *calapptest.App
	kind      string
	installed bool
	deps      calendar.Deps
	accounts  map[string]calendar.Account
	ids       []module.Identity
	err       error
	events    []calendar.Event
}

func (w *calAppWorld) install(app string, installed bool) {
	w.kind = calendar.KindAppleCalendar
	if app != "Calendar" {
		w.kind = calendar.KindOutlookClassic
	}
	w.app = calapptest.New(w.kind)
	w.installed = installed
	w.deps = calendar.Deps{Zone: func() *time.Location { return time.UTC }, Now: func() time.Time { return referenceDate }}
	for kind, b := range map[string]calapp.Bridge{calendar.KindAppleCalendar: w.app, calendar.KindOutlookClassic: w.app} {
		calapp.Wire(&w.deps, kind, b, func() bool { return w.installed && kind == w.kind })
	}
}

func appKind(app string) string {
	if app == "Calendar" {
		return calendar.KindAppleCalendar
	}
	return calendar.KindOutlookClassic
}

func (w *calAppWorld) connect(app, id string) {
	c := calendar.NewAccountConnector(w.deps)
	w.ids, w.err = c.ConnectAccount(context.Background(), id, appKind(app), json.RawMessage(`{}`), nil)
}

// save saves the account as the settings do: what the connect step filled
// in, validated against its kind.
func (w *calAppWorld) save(app, id string, cfg map[string]json.RawMessage) error {
	raw, _ := json.Marshal(cfg)
	kind := appKind(app)
	if fields, err := module.ValidateAccount(calendar.Module{}.Manifest(), kind, raw); err != nil || len(fields) > 0 {
		return fmt.Errorf("the account %s does not validate: %v: %w", raw, fields, err)
	}
	acc, err := calendar.DecodeAccount(id, "0011223344556677", kind, raw)
	if err != nil {
		return err
	}
	w.accounts[id] = acc
	return nil
}

func (w *calAppWorld) calendarOf(id string) (calendar.Calendar, error) {
	acc, ok := w.accounts[id]
	if !ok {
		return nil, fmt.Errorf("no saved account %q", id)
	}
	return w.deps.Open[acc.Kind](acc)
}

func (w *calAppWorld) editorOf(id string) (calendar.Editor, error) {
	acc, ok := w.accounts[id]
	if !ok {
		return nil, fmt.Errorf("no saved account %q", id)
	}
	return w.deps.OpenEditor[acc.Kind](acc)
}

// list lists the events of a window of an account; a refusal is kept.
func (w *calAppWorld) list(id, from, to string) error {
	start, err := time.Parse("2006-01-02", from)
	if err != nil {
		return err
	}
	end, err := time.Parse("2006-01-02", to)
	if err != nil {
		return err
	}
	w.events, w.err = nil, nil
	cal, err := w.calendarOf(id)
	if err == nil {
		w.events, err = cal.Events(context.Background(), calendar.Query{From: start, To: end})
	}
	w.refused(id, err)
	return nil
}

// refused keeps err with the code that crosses to the interface.
func (w *calAppWorld) refused(id string, err error) {
	w.err = err
	if coded := calendar.ErrorCode(id, err); coded != nil {
		w.err = coded
	}
}

// find is the event of a title in a wide window of the account.
func (w *calAppWorld) find(id, title string, day time.Time) (calendar.Calendar, calendar.Event, error) {
	cal, err := w.calendarOf(id)
	if err != nil {
		return nil, calendar.Event{}, err
	}
	from, to := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC)
	if !day.IsZero() {
		from, to = day, day.AddDate(0, 0, 1)
	}
	events, err := cal.Events(context.Background(), calendar.Query{From: from, To: to})
	if err != nil {
		return nil, calendar.Event{}, err
	}
	for _, e := range events {
		if e.Title == title {
			return cal, e, nil
		}
	}
	return nil, calendar.Event{}, fmt.Errorf("no event %q in %s: %+v", title, id, events)
}

func calAppClock(day, hm string) (time.Time, error) {
	return time.Parse("2006-01-02 15:04", day+" "+hm)
}

func (w *calAppWorld) checkCode(code, id string) error {
	coded, ok := errcode.As(w.err)
	if !ok || string(coded.Code) != code || coded.Params["account"] != id {
		return fmt.Errorf("refused with %w, expected %s naming %q", w.err, code, id)
	}
	return nil
}

func initCalendarApps(sc *godog.ScenarioContext) {
	var w *calAppWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &calAppWorld{accounts: map[string]calendar.Account{}}
		return ctx, nil
	})

	// The apps.
	step(sc, `^(Calendar|classic Outlook) is installed on this (?:Mac|Windows computer)(?: with the account "([^"]+)" and| with) the calendars:$`,
		func(app, address string, table *godog.Table) error {
			w.install(app, true)
			account := ""
			if w.kind == calendar.KindOutlookClassic {
				account = calAppStore
				w.app.AddAccount(calapptest.Account{ID: calAppStore, Name: "Work", Address: address})
			}
			for i, row := range table.Rows[1:] {
				w.app.AddCalendar(calapptest.Calendar{
					Account: account, ID: row.Cells[0].Value, Name: row.Cells[1].Value,
					Writable: row.Cells[2].Value == "yes", Default: account != "" && i == 0,
				})
			}
			return nil
		})
	step(sc, `^Calendar is not installed on this Mac$`, func() { w.install("Calendar", false) })
	step(sc, `^macOS refuses Kleia the control of Calendar$`, func() { w.app.Deny() })
	step(sc, `^the user denies Kleia the calendar in Outlook's programmatic-access warning$`, func() { w.app.Deny() })
	step(sc, `^classic Outlook also holds an account without an address$`, func() {
		w.app.AddAccount(calapptest.Account{ID: "00EF", Name: "Archive"})
	})
	step(sc, `^the account "([^"]+)" was removed from classic Outlook$`, func(string) { w.app.RemoveAccount(calAppStore) })
	step(sc, `^the calendar "([^"]+)" holds the event "([^"]+)" on (\d{4}-\d\d-\d\d) from (\d\d:\d\d) to (\d\d:\d\d)$`,
		func(cal, title, day, from, to string) error {
			start, err := calAppClock(day, from)
			if err != nil {
				return err
			}
			end, err := calAppClock(day, to)
			if err != nil {
				return err
			}
			w.app.AddEvent(calapptest.Event{Calendar: cal, Title: title, Start: start, End: end})
			return nil
		})
	step(sc, `^the calendar "([^"]+)" holds the event "([^"]+)" every (Monday|day) from (\d{4}-\d\d-\d\d) at (\d\d:\d\d) to (\d\d:\d\d)$`,
		func(cal, title, every, day, from, to string) error {
			start, err := calAppClock(day, from)
			if err != nil {
				return err
			}
			end, err := calAppClock(day, to)
			if err != nil {
				return err
			}
			rule := "FREQ=DAILY"
			if every == "Monday" {
				rule = "FREQ=WEEKLY;BYDAY=MO"
			}
			w.app.AddEvent(calapptest.Event{Calendar: cal, Title: title, Start: start, End: end, RRule: rule})
			return nil
		})

	// The settings.
	step(sc, `^the user connects, in the calendar settings, the (Calendar|classic Outlook) account "([^"]+)"$`, func(app, id string) {
		w.connect(app, id)
	})
	step(sc, `^the user connected and saved the (Calendar|classic Outlook) account "([^"]+)"$`, func(app, id string) error {
		w.connect(app, id)
		if w.err != nil || len(w.ids) == 0 {
			return fmt.Errorf("connect: %w %+v", w.err, w.ids)
		}
		return w.save(app, id, w.ids[0].Config)
	})
	step(sc, `^the user saved the Calendar account "([^"]+)"$`, func(id string) error {
		return w.save("Calendar", id, map[string]json.RawMessage{"address": json.RawMessage(`"Calendar"`)})
	})
	step(sc, `^connecting the calendar app is refused with the code "([^"]+)" naming the account "([^"]+)"$`, func(code, id string) error {
		return w.checkCode(code, id)
	})
	step(sc, `^the connection offers the app accounts "([^"]+)"$`, func(want string) error {
		if w.err != nil {
			return w.err
		}
		var got []string
		for _, id := range w.ids {
			got = append(got, id.Address)
		}
		if strings.Join(got, ", ") != want {
			return fmt.Errorf("the connection offers %q", got)
		}
		return nil
	})
	step(sc, `^the settings offer the calendar kind "([^"]+)", but not "([^"]+)"$`, func(offered, hidden string) error {
		available := calendar.KindAvailable(w.deps)
		if !available(offered) || available(hidden) {
			return fmt.Errorf("%s offered: %v, %s offered: %v", offered, available(offered), hidden, available(hidden))
		}
		return nil
	})
	step(sc, `^the settings offer neither the calendar kind "([^"]+)" nor "([^"]+)"$`, func(a, b string) error {
		available := calendar.KindAvailable(w.deps)
		if available(a) || available(b) {
			return fmt.Errorf("%s offered: %v, %s offered: %v", a, available(a), b, available(b))
		}
		return nil
	})
	step(sc, `^the calendar app was asked nothing$`, func() error {
		if runs := w.app.Runs(); len(runs) != 0 {
			return fmt.Errorf("the app ran %+v", runs)
		}
		return nil
	})
	step(sc, `^the calendar app was asked for its calendars only$`, func() error {
		if runs := w.app.Runs(); len(runs) != 1 || runs[0].Script != calapp.AppleCalendars {
			return fmt.Errorf("the app ran %+v", runs)
		}
		return nil
	})

	// Reading.
	step(sc, `^Kleia lists the events of the app account "([^"]+)" from (\d{4}-\d\d-\d\d) to (\d{4}-\d\d-\d\d)$`, func(id, from, to string) error {
		return w.list(id, from, to)
	})
	step(sc, `^the calendar app call is refused with the code "([^"]+)" naming the account "([^"]+)"$`, func(code, id string) error {
		return w.checkCode(code, id)
	})
	step(sc, `^the app account lists the events, in order:$`, func(table *godog.Table) error {
		if w.err != nil {
			return w.err
		}
		var got, want []string
		for _, e := range w.events {
			got = append(got, fmt.Sprintf("%s %s %v", e.Title, e.Start.UTC().Format("2006-01-02 15:04"), e.Recurring))
		}
		for _, row := range table.Rows[1:] {
			want = append(want, fmt.Sprintf("%s %s %v", row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value == "yes"))
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			return fmt.Errorf("listed:\n%s\nexpected:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		return nil
	})
	step(sc, `^the app account "([^"]+)" lists from (\d{4}-\d\d-\d\d) to (\d{4}-\d\d-\d\d) the titles "([^"]+)"$`, func(id, from, to, want string) error {
		if w.err != nil {
			return fmt.Errorf("the write before: %w", w.err)
		}
		if err := w.list(id, from, to); err != nil || w.err != nil {
			return errors.Join(err, w.err)
		}
		var got []string
		for _, e := range w.events {
			got = append(got, e.Title)
		}
		if strings.Join(got, ", ") != want {
			return fmt.Errorf("listed %q", got)
		}
		return nil
	})

	// Writing.
	step(sc, `^Kleia creates in the account "([^"]+)" the event "([^"]+)" on (\d{4}-\d\d-\d\d) from (\d\d:\d\d) to (\d\d:\d\d)$`,
		func(id, title, day, from, to string) error {
			start, err := calAppClock(day, from)
			if err != nil {
				return err
			}
			end, err := calAppClock(day, to)
			if err != nil {
				return err
			}
			ed, err := w.editorOf(id)
			if err != nil {
				return err
			}
			_, err = ed.Create(context.Background(), "", calendar.Draft{Title: title, Start: start, End: end})
			return err
		})
	step(sc, `^Kleia renames the event "([^"]+)" of the account "([^"]+)" to "([^"]+)" and moves it to (\d\d:\d\d) to (\d\d:\d\d)$`,
		func(title, id, renamed, from, to string) error {
			_, e, err := w.find(id, title, time.Time{})
			if err != nil {
				return err
			}
			day := e.Start.UTC().Format("2006-01-02")
			start, _ := calAppClock(day, from)
			end, _ := calAppClock(day, to)
			ed, err := w.editorOf(id)
			if err != nil {
				return err
			}
			return ed.Update(context.Background(), e.ID, calendar.Patch{Title: &renamed, Start: &start, End: &end}, e.Version)
		})
	step(sc, `^Kleia deletes the event "([^"]+)" of the account "([^"]+)"$`, func(title, id string) error {
		_, e, err := w.find(id, title, time.Time{})
		if err != nil {
			return err
		}
		ed, err := w.editorOf(id)
		if err != nil {
			return err
		}
		w.refused(id, ed.Delete(context.Background(), e.ID, e.Version))
		return nil
	})
	step(sc, `^Kleia renames the (occurrence|series) of the occurrence of "([^"]+)" on (\d{4}-\d\d-\d\d) of the account "([^"]+)" to "([^"]+)"$`,
		func(apply, title, day, id, renamed string) error {
			d, err := time.Parse("2006-01-02", day)
			if err != nil {
				return err
			}
			cal, e, err := w.find(id, title, d)
			if err != nil {
				return err
			}
			w.err = nil
			target, err := calendar.Resolve(context.Background(), cal, e.ID, calendar.Apply(apply))
			if err != nil {
				w.refused(id, err)
				return nil
			}
			ed, err := w.editorOf(id)
			if err != nil {
				return err
			}
			w.refused(id, ed.Update(context.Background(), target.ID, calendar.Patch{Title: &renamed}, target.Version))
			return nil
		})
	step(sc, `^the app holds the event "([^"]+)" on (\d{4}-\d\d-\d\d) from (\d\d:\d\d) to (\d\d:\d\d)$`, func(title, day, from, to string) error {
		start, _ := calAppClock(day, from)
		end, _ := calAppClock(day, to)
		var held []string
		for _, e := range w.app.Events() {
			if e.Title == title && e.Start.Equal(start) && e.End.Equal(end) {
				return nil
			}
			held = append(held, fmt.Sprintf("%s %s-%s", e.Title, e.Start, e.End))
		}
		return fmt.Errorf("the app holds %q", held)
	})
	step(sc, `^the app holds no event$`, func() error {
		if w.err != nil {
			return w.err
		}
		if events := w.app.Events(); len(events) != 0 {
			return fmt.Errorf("the app holds %+v", events)
		}
		return nil
	})
}
