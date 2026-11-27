package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/calapp"
	"github.com/easycraft/kleia/internal/modules/calendar/google"
	"github.com/easycraft/kleia/internal/modules/calendar/graph"
	"github.com/easycraft/kleia/internal/modules/calendar/winzone"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/ports"
)

// calendarDeps are the calendar module's factories, by account kind (ADR
// 0080): the calendars of the connected Gmail and Outlook accounts, each
// with its own refresh token in the keychain and its access tokens in the
// one cache of every module, signed in in the browser open opens. The
// candidates are the gmail and outlook accounts of the email settings: the
// calendar module never imports the email module.
func calendarDeps(settings func() ports.Settings, secrets oauth.Store, tokens *oauth.Cache, open func(string) error) calendar.Deps {
	googleAuth := googleCalendarProvider()
	d := calendar.Deps{
		Settings:   settings,
		Open:       map[string]func(calendar.Account) (calendar.Calendar, error){},
		OpenEditor: map[string]func(calendar.Account) (calendar.Editor, error){},
		Connect: map[string]calendar.ConnectFunc{
			calendar.KindGoogle:    google.Connect(googleAuth, open),
			calendar.KindMicrosoft: graph.Connect(microsoftCalendarProvider, open),
		},
		Connected: func() []calendar.Identity { return calendarCandidates(settings(), googleAuth.Default.ID != "") },
		Now:       time.Now,
		Zone:      userZone,
	}
	openGoogle := func(acc calendar.Account) (*google.Adapter, error) {
		src, err := calendarTokens(tokens, googleAuth, acc, secrets)
		if err != nil {
			return nil, err
		}
		return google.New(acc, src) //nolint:wrapcheck // the port's errors
	}
	openGraph := func(acc calendar.Account) (*graph.Adapter, error) {
		if acc.OAuth == nil {
			return nil, fmt.Errorf("%w: not an OAuth account", calendar.ErrInvalidAccount)
		}
		src, err := calendarTokens(tokens, microsoftCalendarProvider(acc.OAuth.Tenant), acc, secrets)
		if err != nil {
			return nil, err
		}
		return graph.New(acc, src) //nolint:wrapcheck // the port's errors
	}
	d.Open[calendar.KindGoogle] = func(acc calendar.Account) (calendar.Calendar, error) { return openGoogle(acc) }
	d.OpenEditor[calendar.KindGoogle] = func(acc calendar.Account) (calendar.Editor, error) { return openGoogle(acc) }
	d.Open[calendar.KindMicrosoft] = func(acc calendar.Account) (calendar.Calendar, error) { return openGraph(acc) }
	d.OpenEditor[calendar.KindMicrosoft] = func(acc calendar.Account) (calendar.Editor, error) { return openGraph(acc) }
	withCalendarApps(&d, map[string]calapp.Bridge{
		calendar.KindAppleCalendar:  calapp.OSAScript{},
		calendar.KindOutlookClassic: calapp.PowerShell{},
	}, calapp.Detect)
	return d
}

// withCalendarApps adds the kinds of the calendar apps installed on the
// machine, each reached through its bridge (ADR 0080 § Installed apps):
// Calendar through osascript, classic Outlook through PowerShell. A kind
// is available where detect finds its app; detecting never asks the app
// anything.
func withCalendarApps(d *calendar.Deps, bridges map[string]calapp.Bridge, detect func() map[string]bool) {
	for kind, bridge := range bridges {
		calapp.Wire(d, kind, bridge, func() bool { return detect()[kind] })
	}
}

// googleCalendarProvider is Google's authorization server with Kleia's own
// client, asking the calendar scopes only (ADR 0080).
func googleCalendarProvider() oauth.Provider {
	return oauth.Google(oauth.Client{ID: googleClientID, Secret: googleClientSecret}, google.Scopes...)
}

// microsoftCalendarProvider is the Microsoft identity platform of a
// tenant, asking the calendar scopes only.
func microsoftCalendarProvider(tenant string) oauth.Provider {
	return oauth.Microsoft(tenant, graph.Scopes...)
}

// calendarTokens is the token source of a calendar account: its own
// refresh token, the client copied from its email account (none for
// google: Kleia's).
func calendarTokens(tokens *oauth.Cache, p oauth.Provider, acc calendar.Account, store oauth.Store) (*oauth.Source, error) {
	if acc.OAuth == nil {
		return nil, fmt.Errorf("%w: not an OAuth account", calendar.ErrInvalidAccount)
	}
	src, err := tokens.Source(p, oauth.Account{ClientID: acc.OAuth.ClientID, RefreshToken: acc.OAuth.RefreshToken}, store)
	if err != nil {
		return nil, calendar.FromOAuth(err) //nolint:wrapcheck // the calendar sentinels, wrapping oauth's
	}
	return src, nil
}

// calendarCandidates are the email accounts whose calendar can be turned
// on: the gmail ones, when the build carries Kleia's Google client (ADR
// 0042), and the outlook ones.
func calendarCandidates(settings ports.Settings, googleClient bool) []calendar.Identity {
	var out []calendar.Identity
	for _, a := range email.OAuthAccounts(settings) {
		switch {
		case a.Kind == email.KindGmail && googleClient:
			out = append(out, calendar.Identity{MailAccount: a.ID, Kind: calendar.KindGoogle, Address: a.Address})
		case a.Kind == email.KindOutlook:
			out = append(out, calendar.Identity{
				MailAccount: a.ID, Kind: calendar.KindMicrosoft, Address: a.Address, ClientID: a.ClientID, Tenant: a.Tenant,
			})
		}
	}
	return out
}

// userZone is the user's time zone (ADR 0080, § Time zones): TZ, else
// /etc/localtime, else the Windows registry (systemZone); UTC when none
// names a zone Go knows.
func userZone() *time.Location {
	if tz := os.Getenv("TZ"); tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	if target, err := os.Readlink("/etc/localtime"); err == nil {
		if loc, ok := zoneOfLink(target); ok {
			return loc
		}
	}
	if loc, ok := systemZone(); ok {
		return loc
	}
	return time.UTC
}

// zoneOfWindowsName is the IANA zone of a Windows zone name, by CLDR's
// windowsZones (winzone): the registry's TimeZoneKeyName, with the NUL a
// registry value may keep.
func zoneOfWindowsName(name string) (*time.Location, bool) {
	return winzone.Location(strings.TrimRight(name, "\x00"))
}

// zoneOfLink is the zone /etc/localtime links to: the path after
// "zoneinfo/".
func zoneOfLink(target string) (*time.Location, bool) {
	_, name, found := strings.Cut(target, "zoneinfo/")
	if !found {
		return nil, false
	}
	loc, err := time.LoadLocation(name)
	return loc, err == nil
}
