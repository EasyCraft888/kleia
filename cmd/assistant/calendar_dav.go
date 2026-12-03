package main

import (
	"context"
	"time"

	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/caldav"
	"github.com/easycraft/kleia/internal/modules/calendar/ics"
	"github.com/easycraft/kleia/internal/ports"
)

// withCalDAVAndICS adds the kinds a user adds by hand to the calendar
// module (ADR 0080, § CalDAV and .ics): caldav, over HTTPS only, its
// password in the keychain; ics, read-only (no editor), its path checked
// against the allowed folders of the current settings and the protected
// zones, when saved and on every read.
func withCalDAVAndICS(d calendar.Deps, settings func() ports.Settings, secrets ports.Secrets, protected []string) calendar.Deps {
	if d.Check == nil {
		d.Check = map[string]func(ctx context.Context, r calendar.ConnectRequest) error{}
	}
	zone := func() *time.Location {
		if d.Zone == nil {
			return time.UTC
		}
		return d.Zone()
	}
	openDAV := func(acc calendar.Account) (*caldav.Adapter, error) {
		return caldav.New(acc, secrets, caldav.WithZone(zone())) //nolint:wrapcheck // the port's errors
	}
	d.Open[calendar.KindCalDAV] = func(acc calendar.Account) (calendar.Calendar, error) { return openDAV(acc) }
	d.OpenEditor[calendar.KindCalDAV] = func(acc calendar.Account) (calendar.Editor, error) { return openDAV(acc) }
	d.Connect[calendar.KindCalDAV] = caldav.Connect(caldav.WithZone(zone()))
	d.Check[calendar.KindCalDAV] = caldav.Check

	guard := func() (*fsguard.Guard, error) {
		var allowed []string
		if settings != nil {
			allowed = settings().Folders() // the artifacts folder included (ADR 0088)
		}
		return fsguard.New(allowed, protected) //nolint:wrapcheck // classified by the adapter
	}
	d.Open[calendar.KindICS] = func(acc calendar.Account) (calendar.Calendar, error) {
		return ics.New(acc, guard, zone()) //nolint:wrapcheck // the port's errors
	}
	d.Check[calendar.KindICS] = ics.Check(guard)
	return d
}
