package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/caldav"
	"github.com/easycraft/kleia/internal/modules/calendar/caldav/caldavtest"
	"github.com/easycraft/kleia/internal/modules/calendar/ics"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/module"
)

// Steps of the CalDAV and .ics sources (E29-4, ADR 0080): the accounts are
// added through wails.SettingsService, as the generic "Add an account"
// form calls it, on the calendar module wired as cmd/assistant's
// withCalDAVAndICS wires it (withDAV); the CalDAV server is caldavtest,
// over TLS on loopback, and the .ics files are written to the scenario's
// temporary folder.

// davState is the part of a calendar scenario of E29-4.
type davState struct {
	server    *caldavtest.Server
	calendars map[string]string // display name → collection path
	offered   []wails.IdentityView
	err       error  // what the last action was refused with
	before    string // a file as it was before an action
}

// withDAV adds the caldav and ics kinds to the module's dependencies as
// cmd/assistant does: the CalDAV client trusts the fake's certificate and
// makes no SRV lookup; the guard is the allowed folders of config.yaml.
func (w *calendarWorld) withDAV(d calendar.Deps) calendar.Deps {
	opts := func() []caldav.Option {
		o := []caldav.Option{caldav.WithLookup(nil), caldav.WithZone(time.UTC)}
		if w.dav.server != nil {
			o = append(o, caldav.WithHTTPClient(w.dav.server.Client()))
		}
		return o
	}
	openDAV := func(acc calendar.Account) (*caldav.Adapter, error) { return caldav.New(acc, w.keychain, opts()...) }
	guard := func() (*fsguard.Guard, error) { return fsguard.New(w.store.Current().AllowedFolders, nil) }
	if d.OpenEditor == nil {
		d.OpenEditor = map[string]func(calendar.Account) (calendar.Editor, error){}
	}
	d.Check = map[string]func(context.Context, calendar.ConnectRequest) error{
		calendar.KindCalDAV: caldav.Check,
		calendar.KindICS:    ics.Check(guard),
	}
	d.Open[calendar.KindCalDAV] = func(acc calendar.Account) (calendar.Calendar, error) { return openDAV(acc) }
	d.OpenEditor[calendar.KindCalDAV] = func(acc calendar.Account) (calendar.Editor, error) { return openDAV(acc) }
	d.Connect[calendar.KindCalDAV] = func(ctx context.Context, r calendar.ConnectRequest) ([]module.Identity, error) {
		return caldav.Connect(opts()...)(ctx, r)
	}
	d.Open[calendar.KindICS] = func(acc calendar.Account) (calendar.Calendar, error) {
		return ics.New(acc, guard, time.UTC)
	}
	return d
}

// Checker and Tester complete the settings' catalogue as cmd/assistant's
// does.
func (c calendarCatalog) Checker(moduleID string) module.AccountChecker {
	switch moduleID {
	case calendar.ID:
		return calendar.NewAccountChecker(c.w.deps)
	case contacts.ID:
		return contacts.NewAccountChecker(c.w.people.deps)
	}
	return nil
}

func (c calendarCatalog) Tester(moduleID string) module.AccountTester {
	switch moduleID {
	case calendar.ID:
		return calendar.NewAccountTester(c.w.deps)
	case contacts.ID:
		return contacts.NewAccountTester(c.w.people.deps)
	}
	return nil
}

func (w *calendarWorld) file(rel string) string {
	return filepath.Join(w.dir, "files", filepath.FromSlash(rel))
}

// icsCalendar is an iCalendar stream of one event; rule is its RRULE, or
// empty.
func icsCalendar(uid, title string, start, end time.Time, rule string) string {
	lines := []string{
		"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//Acceptance//EN", "BEGIN:VEVENT",
		"UID:" + uid, "DTSTAMP:20261101T000000Z",
		"DTSTART:" + start.UTC().Format("20060102T150405Z"), "DTEND:" + end.UTC().Format("20060102T150405Z"),
		"SUMMARY:" + title,
	}
	if rule != "" {
		lines = append(lines, "RRULE:"+rule)
	}
	lines = append(lines, "END:VEVENT", "END:VCALENDAR", "")
	return strings.Join(lines, "\r\n")
}

func span(day, from, to string) (time.Time, time.Time, error) {
	start, err := time.Parse("2006-01-02 15:04", day+" "+from)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	end, err := time.Parse("2006-01-02 15:04", day+" "+to)
	return start, end, err
}

func (w *calendarWorld) writeICS(rel, title, day, from, to string) error {
	start, end, err := span(day, from, to)
	if err != nil {
		return err
	}
	p := w.file(rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(icsCalendar(strings.ReplaceAll(rel, "/", "-")+"@test", title, start, end, "")), 0o600)
}

func (w *calendarWorld) allow(folders ...string) error {
	if err := w.start(); err != nil {
		return err
	}
	s := w.store.Current()
	s.AllowedFolders = nil
	for _, f := range folders {
		p := w.file(f)
		if err := os.MkdirAll(p, 0o700); err != nil {
			return err
		}
		s.AllowedFolders = append(s.AllowedFolders, p)
	}
	return w.store.Save(s)
}

func (w *calendarWorld) account(id string) (calendar.Account, error) {
	for _, acc := range calendar.Accounts(w.store.Current()) {
		if acc.ID == id {
			return acc, nil
		}
	}
	return calendar.Account{}, fmt.Errorf("no enabled calendar account %q", id)
}

func (w *calendarWorld) list(id, from, to string) error {
	start, err := time.Parse("2006-01-02", from)
	if err != nil {
		return err
	}
	end, err := time.Parse("2006-01-02", to)
	if err != nil {
		return err
	}
	acc, err := w.account(id)
	if err != nil {
		return err
	}
	cal, err := w.deps.Open[acc.Kind](acc)
	if err != nil {
		return err
	}
	w.events, err = cal.Events(context.Background(), calendar.Query{From: start, To: end})
	return err
}

func (w *calendarWorld) addICS(id, rel string) error {
	cfg, err := json.Marshal(map[string]string{"path": w.file(rel)})
	if err != nil {
		return err
	}
	return w.settings.AddAccount(context.Background(), calendar.ID, id, calendar.KindICS, cfg)
}

func (w *calendarWorld) davConfig(user, scheme, password, cal string) json.RawMessage {
	host := strings.TrimPrefix(w.dav.server.URL, "https://")
	cfg := map[string]string{"url": scheme + host + "/", "username": user, "password": password}
	if cal != "" {
		cfg["calendar"] = cal
	}
	b, _ := json.Marshal(cfg)
	return b
}

func (w *calendarWorld) connectDAV(id, user, scheme, password string) error {
	view, err := w.settings.ConnectAccount(context.Background(), calendar.ID, id, calendar.KindCalDAV, w.davConfig(user, scheme, password, ""))
	w.dav.offered = view.Identities
	return err
}

func (w *calendarWorld) saveDAV(id, user, scheme, password string) error {
	cal := ""
	if len(w.dav.offered) > 0 {
		cal, _ = w.dav.offered[0].Config["calendar"].(string)
	} else {
		cal = w.dav.calendars["Work"]
	}
	return w.settings.AddAccount(context.Background(), calendar.ID, id, calendar.KindCalDAV, w.davConfig(user, scheme, password, cal))
}

func (w *calendarWorld) editor(id string) (calendar.Calendar, calendar.Editor, error) {
	acc, err := w.account(id)
	if err != nil {
		return nil, nil, err
	}
	cal, err := w.deps.Open[acc.Kind](acc)
	if err != nil {
		return nil, nil, err
	}
	ed, err := w.deps.Editor(acc)
	return cal, ed, err
}

// occurrence is the listed occurrence of title starting on day.
func (w *calendarWorld) occurrence(id, title, day string) (calendar.Event, error) {
	d, err := time.Parse("2006-01-02", day)
	if err != nil {
		return calendar.Event{}, err
	}
	if err := w.list(id, day, d.AddDate(0, 0, 1).Format("2006-01-02")); err != nil {
		return calendar.Event{}, err
	}
	for _, e := range w.events {
		if e.Title == title {
			return e, nil
		}
	}
	return calendar.Event{}, fmt.Errorf("no event %q on %s", title, day)
}

func calendarRefused(err error, code, account string) error {
	coded := calendar.ErrorCode(account, err)
	if c, ok := errcode.As(err); ok {
		coded = c
	}
	if coded == nil || string(coded.Code) != code || (account != "" && coded.Params["account"] != account) {
		return fmt.Errorf("refused with %w, expected %s naming %q", err, code, account)
	}
	return nil
}

var davQuoted = regexp.MustCompile(`"([^"]+)"`)

func initCalendarDAV(sc *godog.ScenarioContext, world func() *calendarWorld) {
	// Scenery.
	step(sc, `^the allowed folder "([^"]+)"$`, func(f string) error { return world().allow(f) })
	step(sc, `^the folder "([^"]+)" is no longer allowed$`, func(string) error { return world().allow("Other") })
	step(sc, `^the file "([^"]+)" holds the event "([^"]+)" on (\d{4}-\d\d-\d\d) from (\d\d:\d\d) to (\d\d:\d\d) UTC$`,
		func(rel, title, day, from, to string) error { return world().writeICS(rel, title, day, from, to) })
	step(sc, `^the file "([^"]+)" is edited to hold the event "([^"]+)" on (\d{4}-\d\d-\d\d) from (\d\d:\d\d) to (\d\d:\d\d) UTC$`,
		func(rel, title, day, from, to string) error { return world().writeICS(rel, title, day, from, to) })
	step(sc, `^the user added the \.ics account "([^"]+)" for "([^"]+)"$`, func(id, rel string) error {
		w := world()
		if err := w.addICS(id, rel); err != nil {
			return fmt.Errorf("adding %q was refused: %s", id, described(err))
		}
		b, err := os.ReadFile(w.file(rel))
		if err == nil {
			w.dav.before = string(b)
		}
		return nil
	})
	step(sc, `^the CalDAV server, faked on loopback, of "([^"]+)" with the password "([^"]+)" has the calendars (.+)$`,
		func(user, password, names string) error {
			w := world()
			if err := w.start(); err != nil {
				return err
			}
			w.dav.server = caldavtest.New(user, password)
			w.dav.calendars = map[string]string{}
			for _, m := range davQuoted.FindAllStringSubmatch(names, -1) {
				name, readOnly := strings.CutSuffix(m[1], " (read-only)")
				w.dav.calendars[name] = w.dav.server.AddCalendar(strings.ToLower(name), name, readOnly)
			}
			return nil
		})
	step(sc, `^the CalDAV calendar "([^"]+)" holds the daily event "([^"]+)" from (\d{4}-\d\d-\d\d) (\d\d:\d\d) to (\d\d:\d\d) UTC, (\d+) times$`,
		func(cal, title, day, from, to string, n int) error {
			w := world()
			start, end, err := span(day, from, to)
			if err != nil {
				return err
			}
			uid := strings.ToLower(strings.ReplaceAll(title, " ", "-"))
			w.dav.server.Put(w.dav.calendars[cal]+uid+".ics", icsCalendar(uid, title, start, end, fmt.Sprintf("FREQ=DAILY;COUNT=%d", n)))
			return nil
		})
	step(sc, `^the CalDAV calendar "([^"]+)" holds the event "([^"]+)" on (\d{4}-\d\d-\d\d) from (\d\d:\d\d) to (\d\d:\d\d) UTC$`,
		func(cal, title, day, from, to string) error {
			w := world()
			start, end, err := span(day, from, to)
			if err != nil {
				return err
			}
			uid := strings.ToLower(strings.ReplaceAll(title, " ", "-"))
			w.dav.server.Put(w.dav.calendars[cal]+uid+".ics", icsCalendar(uid, title, start, end, ""))
			return nil
		})
	step(sc, `^the user connected and saved the CalDAV account "([^"]+)" of "([^"]+)" with the password "([^"]+)"$`,
		func(id, user, password string) error {
			w := world()
			if err := w.connectDAV(id, user, "https://", password); err != nil {
				return fmt.Errorf("connect: %s", described(err))
			}
			if err := w.saveDAV(id, user, "https://", password); err != nil {
				return fmt.Errorf("save: %s", described(err))
			}
			return nil
		})
	step(sc, `^Kleia listed the events of the calendar "([^"]+)" from (\d{4}-\d\d-\d\d) to (\d{4}-\d\d-\d\d)$`,
		func(id, from, to string) error { return world().list(id, from, to) })
	step(sc, `^another client changes the event "([^"]+)" on the CalDAV server$`, func(title string) error {
		w := world()
		for _, p := range w.dav.server.Objects(w.dav.calendars["Work"]) {
			raw, _ := w.dav.server.Object(p)
			if strings.Contains(raw, "SUMMARY:"+title) {
				changed := strings.Replace(raw, "SUMMARY:"+title, "SUMMARY:"+title+"\r\nDESCRIPTION:Changed elsewhere", 1)
				w.dav.server.Put(p, changed)
				w.dav.before = changed
				return nil
			}
		}
		return fmt.Errorf("no event %q on the server", title)
	})

	// Actions.
	step(sc, `^the user adds the \.ics account "([^"]+)" for "([^"]+)"$`, func(id, rel string) {
		w := world()
		w.dav.err = w.addICS(id, rel)
	})
	step(sc, `^Kleia tries to list the events of the calendar "([^"]+)" from (\d{4}-\d\d-\d\d) to (\d{4}-\d\d-\d\d)$`,
		func(id, from, to string) {
			w := world()
			w.dav.err = w.list(id, from, to)
		})
	step(sc, `^Kleia asks to write to the calendar "([^"]+)"$`, func(id string) {
		w := world()
		_, _, w.dav.err = w.editor(id)
	})
	step(sc, `^the user connects the CalDAV account "([^"]+)" of "([^"]+)" with the password "([^"]+)"$`,
		func(id, user, password string) error {
			w := world()
			if err := w.connectDAV(id, user, "https://", password); err != nil {
				return fmt.Errorf("connect: %s", described(err))
			}
			return nil
		})
	step(sc, `^the user saves the CalDAV account "([^"]+)"$`, func(id string) error {
		w := world()
		if err := w.saveDAV(id, "alice", "https://", "s3cret"); err != nil {
			return fmt.Errorf("save: %s", described(err))
		}
		return nil
	})
	step(sc, `^the user (connects|saves) the CalDAV account "([^"]+)" at "(https?://)" with the password "([^"]+)"$`,
		func(does, id, scheme, password string) {
			w := world()
			if does == "connects" {
				w.dav.err = w.connectDAV(id, "alice", scheme, password)
				return
			}
			w.dav.err = w.saveDAV(id, "alice", scheme, password)
		})
	step(sc, `^Kleia creates in the calendar "([^"]+)" the event "([^"]+)" on (\d{4}-\d\d-\d\d) from (\d\d:\d\d) to (\d\d:\d\d) UTC$`,
		func(id, title, day, from, to string) error {
			w := world()
			start, end, err := span(day, from, to)
			if err != nil {
				return err
			}
			_, ed, err := w.editor(id)
			if err != nil {
				return err
			}
			_, err = ed.Create(context.Background(), "", calendar.Draft{Title: title, Start: start, End: end})
			return err
		})
	step(sc, `^Kleia renames the occurrence of "([^"]+)" on (\d{4}-\d\d-\d\d) to "([^"]+)"$`, func(title, day, to string) error {
		w := world()
		e, err := w.occurrence("dav", title, day)
		if err != nil {
			return err
		}
		_, ed, err := w.editor("dav")
		if err != nil {
			return err
		}
		return ed.Update(context.Background(), e.ID, calendar.Patch{Title: &to}, e.Version)
	})
	step(sc, `^Kleia deletes the occurrence of "([^"]+)" on (\d{4}-\d\d-\d\d)$`, func(title, day string) error {
		w := world()
		e, err := w.occurrence("dav", title, day)
		if err != nil {
			return err
		}
		_, ed, err := w.editor("dav")
		if err != nil {
			return err
		}
		return ed.Delete(context.Background(), e.ID, e.Version)
	})
	step(sc, `^Kleia moves the series of "([^"]+)" one hour later$`, func(title string) error {
		w := world()
		cal, ed, err := w.editor("dav")
		if err != nil {
			return err
		}
		events, err := cal.Events(context.Background(), calendar.Query{From: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			return err
		}
		for _, e := range events {
			if e.Title != title || e.SeriesID == "" {
				continue
			}
			series, err := cal.Get(context.Background(), e.SeriesID)
			if err != nil {
				return err
			}
			later := series.Start.Add(time.Hour)
			return ed.Update(context.Background(), series.ID, calendar.Patch{Start: &later}, series.Version)
		}
		return fmt.Errorf("no occurrence of %q", title)
	})
	step(sc, `^the CalDAV server redirects every address to another host$`, func() {
		w := world()
		elsewhere := strings.Replace(w.dav.server.URL, "127.0.0.1", "localhost", 1)
		w.dav.server.Redirects["/"] = elsewhere + "/"
		w.dav.server.Redirects["/.well-known/caldav"] = elsewhere + "/"
	})
	step(sc, `^the CalDAV server answers weak ETags$`, func() { world().dav.server.WeakETags = true })
	step(sc, `^Kleia renames the event "([^"]+)" it read to "([^"]+)"$`, func(title, to string) error {
		w := world()
		for _, e := range w.events {
			if e.Title != title {
				continue
			}
			_, ed, err := w.editor("dav")
			if err != nil {
				return err
			}
			w.dav.err = ed.Update(context.Background(), e.ID, calendar.Patch{Title: &to}, e.Version)
			return nil
		}
		return fmt.Errorf("no event %q was read", title)
	})

	// Outcomes.
	step(sc, `^(?:adding the account|listing the events|the write|it) is refused with the code "([^"]+)" naming the account "([^"]+)"$`,
		func(code, id string) error { return calendarRefused(world().dav.err, code, id) })
	step(sc, `^the write is refused with the code "([^"]+)"$`, func(code string) error {
		return calendarRefused(world().dav.err, code, "")
	})
	step(sc, `^the calendar "([^"]+)" is read-only$`, func(id string) error {
		w := world()
		cal, _, err := w.editor(id)
		if !errors.Is(err, calendar.ErrReadOnly) {
			return fmt.Errorf("the calendar %q has an editor: %w", id, err)
		}
		infos, err := cal.Calendars(context.Background())
		if err != nil {
			return err
		}
		for _, i := range infos {
			if !i.ReadOnly {
				return fmt.Errorf("the calendar %+v can be written", i)
			}
		}
		return nil
	})
	step(sc, `^the file "([^"]+)" is unchanged$`, func(rel string) error {
		w := world()
		b, err := os.ReadFile(w.file(rel))
		if err != nil {
			return err
		}
		return sameValue("file", string(b), w.dav.before)
	})
	step(sc, `^the connect step offers the default calendar "([^"]+)"$`, func(names string) error {
		var got []string
		for _, i := range world().dav.offered {
			got = append(got, i.Address)
		}
		return sameValue("calendars offered", strings.Join(got, ", "), names)
	})
	step(sc, `^the configuration file holds the CalDAV account "([^"]+)" with the default calendar "([^"]+)", and no password$`,
		func(id, name string) error {
			w := world()
			accounts, err := w.savedCalendar()
			if err != nil {
				return err
			}
			acc, ok := accounts[id]
			if !ok || acc.Kind != calendar.KindCalDAV {
				return fmt.Errorf("config.yaml holds %+v", accounts)
			}
			var cfg map[string]string
			if err := json.Unmarshal(acc.Config, &cfg); err != nil {
				return err
			}
			if cfg["calendar"] != w.dav.calendars[name] || cfg["username"] != "alice" || !strings.HasPrefix(cfg["url"], "https://") {
				return fmt.Errorf("the account's config %v", cfg)
			}
			if _, has := cfg["password"]; has {
				return errors.New("config.yaml holds the password")
			}
			raw, err := os.ReadFile(w.store.Path())
			if err != nil {
				return err
			}
			if strings.Contains(string(raw), "s3cret") {
				return errors.New("config.yaml holds the password")
			}
			return nil
		})
	step(sc, `^the system keychain holds the password "([^"]+)" under "([^"]+)"$`, func(password, ref string) error {
		got := world().keychain.snapshot()
		for k, v := range got {
			if string(k) == ref {
				return sameValue("password", v, password)
			}
		}
		return fmt.Errorf("the keychain holds nothing under %s", ref)
	})
	step(sc, `^the CalDAV server received no request$`, func() error {
		if reqs := world().dav.server.Requests(); len(reqs) != 0 {
			return fmt.Errorf("the server received %+v", reqs)
		}
		return nil
	})
	step(sc, `^the CalDAV server was never asked to expand the events$`, func() error {
		for _, r := range world().dav.server.Requests() {
			if r.Expand {
				return fmt.Errorf("a REPORT asked to expand: %+v", r)
			}
		}
		return nil
	})
	step(sc, `^every write the CalDAV server received carried an If-Match or an If-None-Match$`, func() error {
		writes := 0
		for _, r := range world().dav.server.Requests() {
			if r.Method != http.MethodPut && r.Method != http.MethodDelete {
				continue
			}
			writes++
			if r.IfMatch == "" && r.IfNoneMatch == "" {
				return fmt.Errorf("an unconditional write: %+v", r)
			}
		}
		if writes == 0 {
			return errors.New("the server received no write")
		}
		return nil
	})
	step(sc, `^the CalDAV event "([^"]+)" is as the other client left it$`, func(title string) error {
		w := world()
		for _, p := range w.dav.server.Objects(w.dav.calendars["Work"]) {
			raw, _ := w.dav.server.Object(p)
			if strings.Contains(raw, "SUMMARY:"+title) {
				return sameValue("event", raw, w.dav.before)
			}
		}
		return fmt.Errorf("no event %q on the server", title)
	})
}
