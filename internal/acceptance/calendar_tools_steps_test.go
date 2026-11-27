package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the calendar tools (E29-5, ADR 0080): calendar.Tools wrapped
// by the real security core (policy with the calendar defaults and the
// contamination settings, Command), the approvals and the journal being
// commandtest's doubles. Each account is an in-memory Calendar and Editor
// (toolCalendar) behind the module's factories, as any kind is: the
// accounts are google ones, and "a kind without an editor" a microsoft one
// whose OpenEditor is not wired. The clock and the zone are injected.

type calendarToolsWorld struct {
	zone     *time.Location
	now      time.Time
	order    []string
	accounts map[string]*calToolAccount
	ignored  []ports.TaintSource

	approver  *commandtest.Approver
	journal   *commandtest.Journal
	onApprove func()

	tool string
	res  command.Result
}

type calToolAccount struct {
	id, stamp, kind string
	// modelStamp is the stamp of the references the model holds.
	modelStamp string
	fake       *toolCalendar
}

func initCalendarTools(sc *godog.ScenarioContext) {
	var w *calendarToolsWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &calendarToolsWorld{zone: time.UTC, accounts: map[string]*calToolAccount{}, journal: &commandtest.Journal{Log: &commandtest.Log{}}}
		w.approver = &commandtest.Approver{Log: &commandtest.Log{}, Decide: func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			if w.onApprove != nil {
				w.onApprove()
			}
			return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce}, nil
		}}
		return ctx, nil
	})

	step(sc, `^the user's time zone is "([^"]+)" and the calendar clock reads (\S+)$`, func(zone, at string) error {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			return err
		}
		w.zone = loc
		w.now, err = time.Parse(time.RFC3339, at)
		return err
	})
	step(sc, `^the calendar account "([^"]+)" holds the calendar "([^"]+)" with the events:$`, func(id, name string, table *godog.Table) error {
		return w.addAccount(id, calendar.KindGoogle, name, table)
	})
	step(sc, `^the calendar account "([^"]+)" of a kind without an editor holds the calendar "([^"]+)" with the events:$`, func(id, name string, table *godog.Table) error {
		return w.addAccount(id, calendar.KindMicrosoft, name, table)
	})
	step(sc, `^the calendar account "([^"]+)" does not answer$`, func(id string) error {
		acc := w.account(id, calendar.KindGoogle)
		acc.fake.down = true
		return nil
	})
	step(sc, `^the calendar account "([^"]+)" also holds the read-only calendar "([^"]+)" with the event "([^"]+)" on (\S+)$`, func(id, name, title, day string) error {
		acc, ok := w.accounts[id]
		if !ok {
			return fmt.Errorf("no account %s", id)
		}
		start, err := time.Parse(time.DateOnly, day)
		if err != nil {
			return err
		}
		f := acc.fake
		f.calendars = append(f.calendars, calendar.Info{ID: "cal-" + name, Name: name, ReadOnly: true})
		f.occurrences[f.add(calendar.Event{Calendar: "cal-" + name, Title: title, Start: start, End: start.AddDate(0, 0, 1), AllDay: true, Availability: calendar.AvailabilityFree})] = true
		return nil
	})
	step(sc, `^the user's contamination settings ignore the source "([^"]+)"$`, func(src string) {
		w.ignored = append(w.ignored, ports.TaintSource(src))
	})
	step(sc, `^the event "([^"]+)" of "([^"]+)" changes while the approval is open$`, func(title, id string) {
		w.onApprove = func() {
			f := w.accounts[id].fake
			f.mu.Lock()
			defer f.mu.Unlock()
			if e := f.byTitle(title); e != nil {
				e.Description += " (moved to room B)"
				e.Version = "v2"
			}
		}
	})
	step(sc, `^the calendar account "([^"]+)" was removed and added again since the model read "([^"]+)"$`, func(id, _ string) error {
		acc, ok := w.accounts[id]
		if !ok {
			return fmt.Errorf("no account %s", id)
		}
		acc.stamp = "bbbbbbbbbbbbbbbb"
		return nil
	})

	// What the model does.
	step(sc, `^the model calls "(calendar\.[a-z]+)" with (\{.*\})$`, func(ctx context.Context, tool, args string) error {
		return w.call(ctx, tool, args)
	})
	step(sc, `^the model calls "(calendar\.[a-z]+)" on the (occurrence|event|series) "([^"]+)"(?: of (\d{4}-\d\d-\d\d))?(?: with (\{.*\}))?$`,
		func(ctx context.Context, tool, what, title, day, args string) error {
			ref, err := w.ref(what, title, day)
			if err != nil {
				return err
			}
			if args == "" {
				args = "{}"
			}
			var m map[string]any
			if err := json.Unmarshal([]byte(args), &m); err != nil {
				return err
			}
			m["id"] = ref
			raw, _ := json.Marshal(m)
			return w.call(ctx, tool, string(raw))
		})

	// Outcomes.
	step(sc, `^the calendar call succeeds$`, func() error { return w.status(command.StatusSuccess) })
	step(sc, `^the calendar call succeeds, without approval$`, func() error {
		return errors.Join(w.status(command.StatusSuccess), w.noApproval())
	})
	step(sc, `^the calendar call is refused as invalid arguments$`, func() error { return w.status(command.StatusInvalidArgs) })
	step(sc, `^the calendar call is refused as invalid arguments, with the code "([^"]+)"$`, func(code string) error {
		return errors.Join(w.status(command.StatusInvalidArgs), w.code(code, ""))
	})
	step(sc, `^the calendar call fails with the code "([^"]+)"$`, func(code string) error {
		return errors.Join(w.status(command.StatusFailed), w.code(code, ""))
	})
	step(sc, `^the calendar call fails with the code "([^"]+)" naming the account "([^"]+)"$`, func(code, account string) error {
		return errors.Join(w.status(command.StatusFailed), w.code(code, account))
	})
	step(sc, `^no calendar approval was asked$`, func() error { return w.noApproval() })
	step(sc, `^a calendar approval was asked for "([^"]+)", showing:$`, func(tool string, table *godog.Table) error {
		req, err := w.request(tool)
		if err != nil {
			return err
		}
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if got := req.Details[r["detail"]]; got != r["value"] {
				return fmt.Errorf("detail %s = %q, want %q (details %v)", r["detail"], got, r["value"], req.Details)
			}
		}
		return nil
	})
	step(sc, `^the calendar approval offered the scope "once" only$`, func() error {
		req, err := w.request(w.tool)
		if err != nil {
			return err
		}
		for _, s := range req.Scopes {
			if s != ports.ScopeOnce {
				return fmt.Errorf("scopes offered %v", req.Scopes)
			}
		}
		return nil
	})
	step(sc, `^the calendar approval names the account "([^"]+)"$`, func(id string) error {
		req, err := w.request(w.tool)
		if err != nil {
			return err
		}
		var args struct {
			Account string `json:"account"`
		}
		if err := json.Unmarshal(req.Args, &args); err != nil || args.Account != id {
			return fmt.Errorf("approved arguments %s", req.Args)
		}
		return nil
	})
	step(sc, `^the calendar result taints the conversation as "([^"]+)"$`, func(src string) error {
		if !w.res.Untrusted || !w.res.Contaminates || src != string(ports.SourceCalendar) {
			return fmt.Errorf("untrusted %v, contaminates %v", w.res.Untrusted, w.res.Contaminates)
		}
		return nil
	})
	step(sc, `^the calendar result is external content that does not taint the conversation$`, func() error {
		if !w.res.Untrusted || w.res.Contaminates {
			return fmt.Errorf("untrusted %v, contaminates %v", w.res.Untrusted, w.res.Contaminates)
		}
		return nil
	})

	// What the model sees.
	step(sc, `^the model sees the calendar window (\S+) to (\S+), now (\S+), zone "([^"]+)"$`, func(from, to, now, zone string) error {
		out, err := w.listing()
		if err != nil {
			return err
		}
		if out.Window.From != from || out.Window.To != to || out.Now != now || out.Zone != zone {
			return fmt.Errorf("window %+v, now %s, zone %s", out.Window, out.Now, out.Zone)
		}
		return nil
	})
	step(sc, `^the model sees the calendar events, in order:$`, func(table *godog.Table) error {
		out, err := w.listing()
		if err != nil {
			return err
		}
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		if len(rows) != len(out.Events) {
			return fmt.Errorf("%d events, want %d: %+v", len(out.Events), len(rows), out.Events)
		}
		for i, r := range rows {
			e := out.Events[i]
			got := []string{e.Title, e.Start, e.End, yesNo(e.AllDay), e.Availability, yesNo(e.Recurring)}
			want := []string{r["title"], r["start"], r["end"], r["allDay"], r["availability"], r["recurring"]}
			if !slices.Equal(got, want) {
				return fmt.Errorf("event %d = %v, want %v", i, got, want)
			}
			if !strings.HasPrefix(e.ID, e.Account+".") {
				return fmt.Errorf("event %d id %q carries no stamp of %s", i, e.ID, e.Account)
			}
		}
		return nil
	})
	step(sc, `^the model sees the calendar account error "([^"]+)" with the code "([^"]+)"$`, func(account, code string) error {
		out, err := w.listing()
		if err != nil {
			return err
		}
		if len(out.Errors) != 1 || out.Errors[0].Account != account || out.Errors[0].Error != code {
			return fmt.Errorf("errors %+v", out.Errors)
		}
		return nil
	})
	step(sc, `^the model sees (\d+) calendar events, and the limits (\{.*\})$`, func(n int, limits string) error {
		out, err := w.listing()
		if err != nil {
			return err
		}
		got, _ := json.Marshal(out.Limits)
		var a, b any
		_ = json.Unmarshal(got, &a)
		_ = json.Unmarshal([]byte(limits), &b)
		if len(out.Events) != n || fmt.Sprint(a) != fmt.Sprint(b) {
			return fmt.Errorf("%d events, limits %s", len(out.Events), got)
		}
		return nil
	})
	step(sc, `^the model reads the calendar event "([^"]+)", recurring, starting (\S+)$`, func(title, start string) error {
		var out struct {
			Now, Zone string
			Event     calToolListed
		}
		if err := json.Unmarshal([]byte(w.res.Output.Text), &out); err != nil {
			return fmt.Errorf("output %q: %w", w.res.Output.Text, err)
		}
		if out.Event.Title != title || !out.Event.Recurring || out.Event.Start != start || out.Event.Series != "" || out.Zone != w.zone.String() {
			return fmt.Errorf("read %+v", out)
		}
		return nil
	})

	// What the calendars hold.
	step(sc, `^the account "([^"]+)" deleted the series "([^"]+)", at the version it showed$`, func(id, title string) error {
		f := w.accounts[id].fake
		req, err := w.request(w.tool)
		if err != nil {
			return err
		}
		var args struct{ Version string }
		_ = json.Unmarshal(req.Args, &args)
		f.mu.Lock()
		defer f.mu.Unlock()
		want := calWrite{op: "delete", id: f.seriesOf[title], version: args.Version}
		if args.Version == "" || !slices.Equal(f.writes, []calWrite{want}) {
			return fmt.Errorf("writes %+v, want %+v", f.writes, want)
		}
		return nil
	})
	step(sc, `^the account "([^"]+)" holds no occurrence of "([^"]+)"$`, func(id, title string) error {
		if days := w.accounts[id].fake.days(title, w.zone); len(days) > 0 {
			return fmt.Errorf("%s still on %v", title, days)
		}
		return nil
	})
	step(sc, `^the account "([^"]+)" holds the occurrences of "([^"]+)" on (\S+) only$`, func(id, title, day string) error {
		if days := w.accounts[id].fake.days(title, w.zone); !slices.Equal(days, []string{day}) {
			return fmt.Errorf("%s on %v", title, days)
		}
		return nil
	})
	step(sc, `^the account "([^"]+)" holds the event "([^"]+)"$`, func(id, title string) error {
		f := w.accounts[id].fake
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.byTitle(title) == nil {
			return fmt.Errorf("no event %q", title)
		}
		return nil
	})
	step(sc, `^the account "([^"]+)" holds no event "([^"]+)"$`, func(id, title string) error {
		f := w.accounts[id].fake
		f.mu.Lock()
		defer f.mu.Unlock()
		if e := f.byTitle(title); e != nil {
			return fmt.Errorf("event %+v", e)
		}
		return nil
	})
	step(sc, `^the account "([^"]+)" holds the series "([^"]+)" from (\S+) to (\S+)$`, func(id, title, from, to string) error {
		f := w.accounts[id].fake
		f.mu.Lock()
		defer f.mu.Unlock()
		start, _ := time.Parse(time.RFC3339, from)
		end, _ := time.Parse(time.RFC3339, to)
		i := f.find(f.seriesOf[title])
		if i < 0 || !f.events[i].Start.Equal(start) || !f.events[i].End.Equal(end) {
			return fmt.Errorf("series %q: %+v", title, f.events)
		}
		return nil
	})
	step(sc, `^the account "([^"]+)" holds the all-day event "([^"]+)" on (\S+)$`, func(id, title, day string) error {
		f := w.accounts[id].fake
		f.mu.Lock()
		defer f.mu.Unlock()
		e := f.byTitle(title)
		if e == nil || !e.AllDay || e.Start.Format(time.DateOnly) != day || !e.End.Equal(e.Start.AddDate(0, 0, 1)) {
			return fmt.Errorf("event %+v", e)
		}
		return nil
	})
	step(sc, `^the account "([^"]+)" holds the event "([^"]+)" in the calendar "([^"]+)", from (\S+) to (\S+) in the zone "([^"]+)", with the attendee "([^"]+)"$`,
		func(id, title, name, from, to, zone, attendee string) error {
			f := w.accounts[id].fake
			f.mu.Lock()
			defer f.mu.Unlock()
			e := f.byTitle(title)
			start, _ := time.Parse(time.RFC3339, from)
			end, _ := time.Parse(time.RFC3339, to)
			if e == nil || e.Calendar != "cal-"+name || !e.Start.Equal(start) || !e.End.Equal(end) || e.Zone != zone ||
				len(e.Attendees) != 1 || e.Attendees[0].Address != attendee {
				return fmt.Errorf("event %+v", e)
			}
			return nil
		})
}

func (w *calendarToolsWorld) account(id, kind string) *calToolAccount {
	if acc, ok := w.accounts[id]; ok {
		return acc
	}
	acc := &calToolAccount{id: id, kind: kind, stamp: "aaaaaaaaaaaaaaaa", modelStamp: "aaaaaaaaaaaaaaaa", fake: newToolCalendar()}
	w.accounts[id] = acc
	w.order = append(w.order, id)
	return acc
}

func (w *calendarToolsWorld) addAccount(id, kind, name string, table *godog.Table) error {
	acc := w.account(id, kind)
	f := acc.fake
	f.calendars = append(f.calendars, calendar.Info{ID: "cal-" + name, Name: name, Default: len(f.calendars) == 0})
	rows, err := tableRows(table)
	if err != nil {
		return err
	}
	for _, r := range rows {
		start, allDay, err := calToolTime(r["start"])
		if err != nil {
			return err
		}
		end, _, err := calToolTime(r["end"])
		if err != nil {
			return err
		}
		e := calendar.Event{
			Calendar: "cal-" + name, Title: r["title"], Start: start, End: end, AllDay: allDay,
			Availability: calendar.Availability(r["availability"]), Recurring: r["recurring"] == "yes",
		}
		if a := r["attendees"]; a != "" {
			n, addr, _ := strings.Cut(strings.TrimSuffix(a, ">"), " <")
			e.Attendees = []calendar.Person{{Name: n, Address: addr}}
		}
		if e.Recurring {
			series, ok := f.seriesOf[e.Title]
			if !ok {
				s := e
				series = f.add(s)
				f.seriesOf[e.Title] = series
			}
			e.SeriesID = series
			f.occurrences[f.add(e)] = true
			continue
		}
		f.occurrences[f.add(e)] = true
	}
	return nil
}

func calToolTime(s string) (time.Time, bool, error) {
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t, true, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	return t, false, err
}

// ref is the reference the model holds of an event: an occurrence (of a
// day), a single event (or the first occurrence), or a series.
func (w *calendarToolsWorld) ref(what, title, day string) (string, error) {
	for _, id := range w.order {
		acc := w.accounts[id]
		f := acc.fake
		f.mu.Lock()
		var found calendar.EventID
		if what == "series" {
			found = f.seriesOf[title]
		} else {
			for _, e := range f.events {
				if e.Title != title || !f.occurrences[e.ID] {
					continue
				}
				if day == "" || calendar.StartIn(*e, w.zone).In(w.zone).Format(time.DateOnly) == day {
					found = e.ID
					break
				}
			}
		}
		f.mu.Unlock()
		if found != "" {
			return calendar.Ref(acc.id, acc.modelStamp, found), nil
		}
	}
	return "", fmt.Errorf("no %s %q %s", what, title, day)
}

func (w *calendarToolsWorld) deps() calendar.Deps {
	accounts := map[string]ports.AccountConfig{}
	for _, acc := range w.accounts {
		cfg := fmt.Sprintf(`{"mailAccount":%q,"address":"%s@example.test"}`, acc.id, acc.id)
		if acc.kind == calendar.KindMicrosoft {
			cfg = fmt.Sprintf(`{"mailAccount":%q,"address":"%s@example.test","clientId":"app"}`, acc.id, acc.id)
		}
		accounts[acc.id] = ports.AccountConfig{Kind: acc.kind, Stamp: acc.stamp, Config: json.RawMessage(cfg)}
	}
	settings := ports.Settings{Modules: map[string]ports.ModuleConfig{calendar.ID: {Accounts: accounts}}}
	open := func(acc calendar.Account) (calendar.Calendar, error) {
		a, ok := w.accounts[acc.ID]
		if !ok {
			return nil, calendar.ErrUnknownAccount
		}
		return a.fake, nil
	}
	return calendar.Deps{
		Settings: func() ports.Settings { return settings },
		Open:     map[string]func(calendar.Account) (calendar.Calendar, error){calendar.KindGoogle: open, calendar.KindMicrosoft: open},
		OpenEditor: map[string]func(calendar.Account) (calendar.Editor, error){calendar.KindGoogle: func(acc calendar.Account) (calendar.Editor, error) {
			return w.accounts[acc.ID].fake, nil
		}},
		Now:  func() time.Time { return w.now },
		Zone: func() *time.Location { return w.zone },
	}
}

// call runs one call of the model through the security core.
func (w *calendarToolsWorld) call(ctx context.Context, tool, args string) error {
	p, err := policy.WithDefaults(nil, calendar.DefaultRules...)
	if err != nil {
		return err
	}
	if p, err = p.WithContamination(ports.ContaminationSettings{Ignored: w.ignored}); err != nil {
		return err
	}
	core, err := command.NewCore(command.Deps{Policy: p, Approver: w.approver, Journal: w.journal})
	if err != nil {
		return err
	}
	for _, h := range calendar.Tools(w.deps()) {
		if h.Spec().Name != tool {
			continue
		}
		cmd, err := core.Wrap(h)
		if err != nil {
			return err
		}
		w.tool = tool
		w.res, err = cmd.Execute(ctx, command.Invocation{Conversation: "conv-calendar"}, json.RawMessage(args))
		return err
	}
	return fmt.Errorf("no tool %s", tool)
}

func (w *calendarToolsWorld) status(want command.Status) error {
	if w.res.Status != want {
		return fmt.Errorf("status %s, want %s (note %q)", w.res.Status, want, w.res.Note)
	}
	return nil
}

func (w *calendarToolsWorld) code(code, account string) error {
	if w.res.Error == nil || string(w.res.Error.Code) != code || (account != "" && w.res.Error.Params["account"] != account) {
		got := "none"
		if w.res.Error != nil {
			got = fmt.Sprintf("%s %v", w.res.Error.Code, w.res.Error.Params)
		}
		return fmt.Errorf("error %s, want %s %s (note %q)", got, code, account, w.res.Note)
	}
	return nil
}

func (w *calendarToolsWorld) noApproval() error {
	if n := len(w.approver.Requests()); n != 0 {
		return fmt.Errorf("%d approval(s) asked", n)
	}
	return nil
}

func (w *calendarToolsWorld) request(tool string) (ports.ApprovalRequest, error) {
	reqs := w.approver.Requests()
	if len(reqs) != 1 || reqs[0].Tool != tool {
		return ports.ApprovalRequest{}, fmt.Errorf("approvals %+v, want one for %s (status %s, note %q)", reqs, tool, w.res.Status, w.res.Note)
	}
	return reqs[0], nil
}

type calToolListed struct {
	ID, Account, Title, Start, End, Availability, Series string
	AllDay, Recurring                                    bool
}

type calToolListing struct {
	Window    struct{ From, To string }
	Now, Zone string
	Events    []calToolListed
	Errors    []struct{ Account, Error string }
	Limits    any
}

func (w *calendarToolsWorld) listing() (calToolListing, error) {
	var out calToolListing
	if err := json.Unmarshal([]byte(w.res.Output.Text), &out); err != nil {
		return out, fmt.Errorf("output %q (status %s, note %q): %w", w.res.Output.Text, w.res.Status, w.res.Note, err)
	}
	return out, nil
}

// toolCalendar is one account's calendars in memory: a Calendar and an
// Editor. Its events are occurrences and single events, and the series of
// the occurrences (read by Get only). It does not filter on the text, as
// some servers do not. A write checks the version it is given, as
// If-Match.
type toolCalendar struct {
	mu          sync.Mutex
	down        bool
	calendars   []calendar.Info
	events      []*calendar.Event
	occurrences map[calendar.EventID]bool
	seriesOf    map[string]calendar.EventID // title → series
	writes      []calWrite
	n           int
}

type calWrite struct {
	op      string
	id      calendar.EventID
	version string
}

func newToolCalendar() *toolCalendar {
	return &toolCalendar{occurrences: map[calendar.EventID]bool{}, seriesOf: map[string]calendar.EventID{}}
}

func (f *toolCalendar) add(e calendar.Event) calendar.EventID {
	f.n++
	e.ID = calendar.EventID(fmt.Sprintf("ev-%d", f.n))
	e.Version = "v1"
	f.events = append(f.events, &e)
	return e.ID
}

func (f *toolCalendar) byTitle(title string) *calendar.Event {
	for _, e := range f.events {
		if e.Title == title && (f.occurrences[e.ID] || e.SeriesID == "") {
			return e
		}
	}
	return nil
}

func (f *toolCalendar) find(id calendar.EventID) int {
	return slices.IndexFunc(f.events, func(e *calendar.Event) bool { return e.ID == id })
}

// days are the days of the occurrences of title, in zone.
func (f *toolCalendar) days(title string, zone *time.Location) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, e := range f.events {
		if e.Title == title && f.occurrences[e.ID] {
			out = append(out, calendar.StartIn(*e, zone).In(zone).Format(time.DateOnly))
		}
	}
	return out
}

func (f *toolCalendar) Calendars(context.Context) ([]calendar.Info, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return nil, fmt.Errorf("%w: connection refused", calendar.ErrUnreachable)
	}
	return slices.Clone(f.calendars), nil
}

func (f *toolCalendar) Events(_ context.Context, q calendar.Query) ([]calendar.Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return nil, fmt.Errorf("%w: connection refused", calendar.ErrUnreachable)
	}
	var out []calendar.Event
	for _, e := range f.events {
		if f.occurrences[e.ID] && slices.Contains(q.Calendars, e.Calendar) && e.End.After(q.From) && e.Start.Before(q.To) {
			out = append(out, *e)
		}
	}
	slices.SortStableFunc(out, func(a, b calendar.Event) int { return a.Start.Compare(b.Start) })
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

func (f *toolCalendar) Get(_ context.Context, id calendar.EventID) (calendar.Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i := f.find(id); i >= 0 {
		return *f.events[i], nil
	}
	return calendar.Event{}, calendar.ErrEventNotFound
}

func (f *toolCalendar) Create(_ context.Context, calendarID string, d calendar.Draft) (calendar.EventID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.add(calendar.Event{
		Calendar: calendarID, Title: d.Title, Location: d.Location, Description: d.Description,
		Start: d.Start, End: d.End, AllDay: d.AllDay, Zone: d.Zone, Attendees: d.Attendees,
	})
	f.occurrences[id] = true
	f.writes = append(f.writes, calWrite{op: "create", id: id})
	return id, nil
}

func (f *toolCalendar) Update(_ context.Context, id calendar.EventID, p calendar.Patch, version string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.find(id)
	if i < 0 {
		return calendar.ErrEventNotFound
	}
	e := f.events[i]
	if e.Version != version {
		return fmt.Errorf("%w: 412", calendar.ErrEventChanged)
	}
	if p.Title != nil {
		e.Title = *p.Title
	}
	if p.Start != nil {
		e.Start, e.End, e.AllDay = *p.Start, *p.End, *p.AllDay
	}
	e.Version = "v2"
	f.writes = append(f.writes, calWrite{op: "update", id: id, version: version})
	return nil
}

func (f *toolCalendar) Delete(_ context.Context, id calendar.EventID, version string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.find(id)
	if i < 0 {
		return calendar.ErrEventNotFound
	}
	if f.events[i].Version != version {
		return fmt.Errorf("%w: 412", calendar.ErrEventChanged)
	}
	f.events = slices.DeleteFunc(f.events, func(e *calendar.Event) bool { return e.ID == id || e.SeriesID == id })
	f.writes = append(f.writes, calWrite{op: "delete", id: id, version: version})
	return nil
}
