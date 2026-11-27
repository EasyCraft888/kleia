package calapp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/mail"
	"time"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/module"
)

// AppleCalendarName is the address of an apple_calendar account: the app,
// whose dictionary has no accounts.
const AppleCalendarName = "Calendar"

// Connect is the connect step of an account of a calendar app from the
// settings (ADR 0028): it asks the app for what it holds, which the first
// time makes the OS ask the user whether Kleia may control the app, or
// Outlook warn of a program accessing it. Calendar gives one identity, the
// app, when it holds a calendar; classic Outlook one per account with an
// address, by the StoreID of its delivery store. There is no secret;
// nothing is stored here.
func Connect(b Bridge, kind string) calendar.ConnectFunc {
	return func(ctx context.Context, _ calendar.ConnectRequest) ([]module.Identity, error) {
		if b == nil {
			return nil, fmt.Errorf("%w: no calendar app for the kind %q", calendar.ErrInvalidAccount, kind)
		}
		switch kind {
		case calendar.KindAppleCalendar:
			return connectApple(ctx, b)
		case calendar.KindOutlookClassic:
			return connectOutlook(ctx, b)
		}
		return nil, fmt.Errorf("%w: no calendar app for the kind %q", calendar.ErrInvalidAccount, kind)
	}
}

func connectApple(ctx context.Context, b Bridge) ([]module.Identity, error) {
	var out calendarsOut
	if err := b.Run(ctx, AppleCalendars, accountIn{}, &out); err != nil {
		return nil, err //nolint:wrapcheck // the bridge's errors are the port's
	}
	if len(out.Calendars) == 0 {
		return nil, fmt.Errorf("%w: Calendar holds no calendar", calendar.ErrAppAccountMissing)
	}
	name, _ := json.Marshal(AppleCalendarName) // a string always marshals
	return []module.Identity{{Address: AppleCalendarName, Config: map[string]json.RawMessage{"address": name}}}, nil
}

func connectOutlook(ctx context.Context, b Bridge) ([]module.Identity, error) {
	var out accountsOut
	if err := b.Run(ctx, OutlookAccounts, accountIn{}, &out); err != nil {
		return nil, err //nolint:wrapcheck // the bridge's errors are the port's
	}
	var ids []module.Identity
	for _, a := range out.Accounts {
		address := firstAddress(a.Addresses)
		if a.ID == "" || address == "" {
			continue
		}
		id, _ := json.Marshal(a.ID)      // a string always marshals
		addr, _ := json.Marshal(address) // a string always marshals
		ids = append(ids, module.Identity{Address: address, Config: map[string]json.RawMessage{"appAccount": id, "address": addr}})
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("%w: Outlook holds no account with an address", calendar.ErrAppAccountMissing)
	}
	return ids, nil
}

func firstAddress(list []string) string {
	for _, a := range list {
		if p, err := mail.ParseAddress(a); err == nil && p.Name == "" && p.Address == a {
			return a
		}
	}
	return ""
}

// Wire adds the kind of a calendar app to d, reached through b (ADR
// 0080 § Installed apps): its reading and writing sides, its connect
// step, and its availability, which never reaches the app. An account of
// a kind whose app is not available is calendar.ErrAppUnavailable, before
// any script runs. The user's zone is d.Zone, read when an account opens.
func Wire(d *calendar.Deps, kind string, b Bridge, available func() bool) {
	if d.Open == nil {
		d.Open = map[string]func(calendar.Account) (calendar.Calendar, error){}
	}
	if d.OpenEditor == nil {
		d.OpenEditor = map[string]func(calendar.Account) (calendar.Editor, error){}
	}
	if d.Connect == nil {
		d.Connect = map[string]calendar.ConnectFunc{}
	}
	if d.Available == nil {
		d.Available = map[string]func() bool{}
	}
	zone := d.Zone
	open := func(acc calendar.Account) (*Adapter, error) {
		if !available() {
			return nil, fmt.Errorf("%w: %s", calendar.ErrAppUnavailable, kind)
		}
		return New(acc, b, func() *time.Location {
			if zone == nil {
				return time.UTC
			}
			return zone()
		})
	}
	d.Open[kind] = func(acc calendar.Account) (calendar.Calendar, error) {
		a, err := open(acc)
		if err != nil {
			return nil, err
		}
		return a, nil
	}
	d.OpenEditor[kind] = func(acc calendar.Account) (calendar.Editor, error) {
		a, err := open(acc)
		if err != nil {
			return nil, err
		}
		return a, nil
	}
	connect := Connect(b, kind)
	d.Connect[kind] = func(ctx context.Context, r calendar.ConnectRequest) ([]module.Identity, error) {
		if !available() {
			return nil, fmt.Errorf("%w: %s", calendar.ErrAppUnavailable, kind)
		}
		return connect(ctx, r)
	}
	d.Available[kind] = available
}
