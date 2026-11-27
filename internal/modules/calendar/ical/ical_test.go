package ical

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/calendar"
)

func paris(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func week(t *testing.T) *File {
	t.Helper()
	r, err := os.Open("testdata/week.ics")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	f, err := Parse(r, paris(t))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestExpandGivesEveryOccurrenceOfTheWindow(t *testing.T) {
	f := week(t)
	loc := paris(t)
	from := time.Date(2026, 10, 19, 0, 0, 0, 0, loc)
	occ, err := f.Expand(from, time.Date(2026, 11, 3, 0, 0, 0, 0, loc))
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		title string
		start string
	}
	want := []row{
		{"Team stand-up", "2026-10-19T08:00:00Z"},
		{"Two sessions", "2026-10-20T16:00:00Z"},
		{"Team stand-up (moved)", "2026-10-21T09:30:00Z"},
		{"Floating yoga", "2026-10-22T07:00:00Z"},
		{"From Outlook", "2026-10-23T12:00:00Z"},
		{"From Thunderbird", "2026-10-23T13:00:00Z"},
		{"Dana birthday", "2026-10-24T00:00:00Z"},
		{"Two sessions", "2026-10-24T16:00:00Z"},
		{"All Saints", "2026-11-01T00:00:00Z"},
		{"Team stand-up", "2026-11-02T09:00:00Z"},
	}
	var got []row
	for _, o := range occ {
		got = append(got, row{o.Event.Title, o.Event.Start.UTC().Format(time.RFC3339)})
	}
	if len(got) != len(want) {
		t.Fatalf("occurrences %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %v, want %v", i, got[i], want[i])
		}
	}
	first := occ[0]
	if first.UID != "standup@kleia.test" || !first.RecurrenceID.Equal(first.Event.Start) || !first.Event.Recurring ||
		first.Event.Zone != "Europe/Paris" || first.Event.End.Sub(first.Event.Start) != 15*time.Minute ||
		first.Event.Location != "Room 4" || first.Event.Description != "Daily sync, short" ||
		first.Event.Organizer != (calendar.Person{Name: "Alice", Address: "alice@kleia.test"}) ||
		len(first.Event.Attendees) != 1 || first.Event.Attendees[0].Address != "bob@example.test" ||
		first.Event.Availability != calendar.AvailabilityBusy {
		t.Errorf("first %+v", first)
	}
	moved := occ[2]
	if !moved.RecurrenceID.Equal(time.Date(2026, 10, 21, 10, 0, 0, 0, loc)) || !moved.Event.Recurring {
		t.Errorf("override %+v", moved)
	}
	yoga := occ[3]
	if yoga.Event.Availability != calendar.AvailabilityTentative || yoga.Event.End.Sub(yoga.Event.Start) != 90*time.Minute ||
		!yoga.RecurrenceID.IsZero() || yoga.Event.Recurring || yoga.Event.Zone != "Europe/Paris" {
		t.Errorf("floating %+v", yoga)
	}
	if occ[4].Event.Availability != calendar.AvailabilityOutOfOffice || occ[5].Event.Zone != "America/New_York" {
		t.Errorf("zones %+v %+v", occ[4].Event, occ[5].Event)
	}
	saints := occ[8].Event
	if !saints.AllDay || saints.Availability != calendar.AvailabilityFree || saints.Zone != "" ||
		!saints.End.Equal(time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("all-day %+v", saints)
	}
	if b := occ[6]; !b.Event.AllDay || !b.Event.Recurring || FormatRecurrenceID(b.RecurrenceID, true) != "20261024" {
		t.Errorf("birthday %+v", b)
	}
}

func TestAWindowAfterTheMoveHasNoOccurrenceOfTheOriginal(t *testing.T) {
	f := week(t)
	loc := paris(t)
	occ, err := f.Expand(time.Date(2026, 10, 21, 10, 5, 0, 0, loc), time.Date(2026, 10, 21, 11, 0, 0, 0, loc))
	if err != nil || len(occ) != 0 {
		t.Errorf("occurrences %+v, %v", occ, err)
	}
}

func TestOccurrenceAndSeries(t *testing.T) {
	f := week(t)
	loc := paris(t)
	o, err := f.Occurrence("standup@kleia.test", time.Date(2026, 11, 2, 10, 0, 0, 0, loc))
	if err != nil || o.Event.Title != "Team stand-up" || !o.Event.Start.Equal(time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("generated: %+v, %v", o, err)
	}
	o, err = f.Occurrence("standup@kleia.test", time.Date(2026, 10, 21, 10, 0, 0, 0, loc))
	if err != nil || o.Event.Title != "Team stand-up (moved)" {
		t.Errorf("override: %+v, %v", o, err)
	}
	for _, rid := range []time.Time{
		time.Date(2026, 10, 26, 10, 0, 0, 0, loc), // cancelled
		time.Date(2026, 10, 28, 10, 0, 0, 0, loc), // EXDATE
		time.Date(2026, 10, 20, 10, 0, 0, 0, loc), // not generated
	} {
		if _, err := f.Occurrence("standup@kleia.test", rid); !errors.Is(err, calendar.ErrEventNotFound) {
			t.Errorf("%s: %v", rid, err)
		}
	}
	if o, err := f.Occurrence("holiday@kleia.test", time.Time{}); err != nil || o.Event.Title != "All Saints" {
		t.Errorf("single: %+v, %v", o, err)
	}
	if _, err := f.Occurrence("standup@kleia.test", time.Time{}); !errors.Is(err, calendar.ErrEventNotFound) {
		t.Errorf("a recurring event without RECURRENCE-ID: %v", err)
	}
	s, err := f.Series("standup@kleia.test")
	if err != nil || !s.Event.Recurring || !s.RecurrenceID.IsZero() {
		t.Errorf("series %+v, %v", s, err)
	}
	for _, uid := range []string{"nobody@kleia.test", "gone@kleia.test"} {
		if _, err := f.Series(uid); !errors.Is(err, calendar.ErrEventNotFound) {
			t.Errorf("%s: %v", uid, err)
		}
		if _, err := f.Occurrence(uid, time.Time{}); !errors.Is(err, calendar.ErrEventNotFound) {
			t.Errorf("%s: %v", uid, err)
		}
	}
	if got := strings.Join(f.UIDs(), ","); !strings.HasPrefix(got, "standup@kleia.test,holiday@kleia.test") || strings.Contains(got, "No UID") {
		t.Errorf("uids %s", got)
	}
	if len(f.Calendars) != 1 {
		t.Errorf("%d calendars", len(f.Calendars))
	}
}

func TestRecurrenceIDs(t *testing.T) {
	at := time.Date(2026, 10, 21, 8, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		t      time.Time
		allDay bool
		s      string
	}{{at, false, "20261021T080000Z"}, {time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC), true, "20261024"}} {
		s := FormatRecurrenceID(c.t, c.allDay)
		back, err := ParseRecurrenceID(s)
		if s != c.s || err != nil || !back.Equal(c.t) {
			t.Errorf("%s: %s %s %v", c.t, s, back, err)
		}
	}
	if z, err := ParseRecurrenceID(""); err != nil || !z.IsZero() {
		t.Error("empty")
	}
	if _, err := ParseRecurrenceID("bad"); err == nil {
		t.Error("bad")
	}
}

func TestLoadZoneAndInvalidStreams(t *testing.T) {
	for tzid, ok := range map[string]bool{
		"Europe/Paris": true, `"Europe/Paris"`: true, "/mozilla.org/20050126_1/Europe/Paris": true,
		"W. Europe Standard Time": false, "": false, "Local": false,
	} {
		if _, got := LoadZone(tzid); got != ok {
			t.Errorf("%q: %v", tzid, got)
		}
	}
	if _, err := Parse(strings.NewReader("not ical"), nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("invalid: %v", err)
	}
	f, err := Parse(strings.NewReader(""), nil)
	if err != nil || len(f.UIDs()) != 0 {
		t.Errorf("empty: %v", err)
	}
}

func TestAnUnboundedRuleStopsAtTheWindow(t *testing.T) {
	src := strings.Join([]string{
		"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//Kleia//Test//EN",
		"BEGIN:VEVENT", "UID:minutely@kleia.test", "DTSTAMP:20261101T000000Z",
		"DTSTART:19700101T000000Z", "RRULE:FREQ=MINUTELY", "SUMMARY:Every minute", "END:VEVENT",
		"BEGIN:VEVENT", "UID:bad-rule@kleia.test", "DTSTAMP:20261101T000000Z",
		"DTSTART:20261022T100000Z", "RRULE:FREQ=NEVER", "SUMMARY:Unreadable rule", "END:VEVENT",
		"END:VCALENDAR", "",
	}, "\r\n")
	f, err := Parse(strings.NewReader(src), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	occ, err := f.Expand(time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(occ) != 24*60+1 || occ[0].Event.Title != "Every minute" || !occ[0].Event.Start.Equal(time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("%d occurrences: %+v", len(occ), occ[:1])
	}
}

func TestAnOldDenseRuleStillGivesItsRecentOccurrences(t *testing.T) {
	src := strings.Join([]string{
		"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//Kleia//Test//EN",
		// Every 7 hours in Paris since 1990: through every DST change.
		"BEGIN:VEVENT", "UID:hourly@kleia.test", "DTSTAMP:20261101T000000Z",
		"DTSTART;TZID=Europe/Paris:19900101T090000", "DTEND;TZID=Europe/Paris:19900101T091500",
		"RRULE:FREQ=HOURLY;INTERVAL=7", "SUMMARY:Every 7 hours", "END:VEVENT",
		// The last Friday of every other month, since 1980.
		"BEGIN:VEVENT", "UID:monthly@kleia.test", "DTSTAMP:20261101T000000Z",
		"DTSTART;TZID=Europe/Paris:19800125T140000", "DTEND;TZID=Europe/Paris:19800125T150000",
		"RRULE:FREQ=MONTHLY;INTERVAL=2;BYDAY=-1FR", "SUMMARY:Review", "END:VEVENT",
		// Every second Tuesday and Thursday since 1975.
		"BEGIN:VEVENT", "UID:weekly@kleia.test", "DTSTAMP:20261101T000000Z",
		"DTSTART;TZID=Europe/Paris:19750107T083000", "DTEND;TZID=Europe/Paris:19750107T090000",
		"RRULE:FREQ=WEEKLY;INTERVAL=2;BYDAY=TU,TH", "SUMMARY:Sync", "END:VEVENT",
		"END:VCALENDAR", "",
	}, "\r\n")
	loc := paris(t)
	f, err := Parse(strings.NewReader(src), loc)
	if err != nil {
		t.Fatal(err)
	}
	from, to := time.Date(2026, 11, 1, 0, 0, 0, 0, loc), time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
	occ, err := f.Expand(from, to)
	if err != nil {
		t.Fatal(err)
	}
	// The expected occurrences, walked from each DTSTART without a budget.
	want := map[string][]time.Time{}
	for _, uid := range f.UIDs() {
		s := f.series[uid]
		master, _ := f.event(s.master)
		next := f.rule(s.master, master).Iterator()
		for {
			start, ok := next()
			if !ok || !start.Before(to) {
				break
			}
			if start.Add(master.End.Sub(master.Start)).After(from) {
				want[uid] = append(want[uid], start)
			}
		}
	}
	got := map[string][]time.Time{}
	for _, o := range occ {
		got[o.UID] = append(got[o.UID], o.Event.Start)
	}
	for uid, w := range want {
		if len(w) == 0 || len(got[uid]) != len(w) {
			t.Fatalf("%s: %d occurrences, expected %d", uid, len(got[uid]), len(w))
		}
		for i := range w {
			if !got[uid][i].Equal(w[i]) {
				t.Errorf("%s #%d: %v, expected %v", uid, i, got[uid][i], w[i])
			}
		}
	}
	// One occurrence is found by its RECURRENCE-ID, far from the DTSTART.
	rid := got["weekly@kleia.test"][0]
	if o, err := f.Occurrence("weekly@kleia.test", rid); err != nil || !o.Event.Start.Equal(rid) {
		t.Errorf("occurrence %v: %+v %v", rid, o, err)
	}
}
