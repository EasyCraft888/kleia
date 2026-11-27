// Package calapp is the adapter of the calendar.Calendar and
// calendar.Editor ports over a calendar app installed on the machine,
// through the app's automation interface (ADR 0029, ADR 0080 § Installed
// apps): Calendar on macOS, through JXA, and classic Outlook on Windows,
// through its COM object model from PowerShell.
//
// Kleia reaches the app through one Bridge port that runs a closed set of
// scripts embedded in the binary (Script), with the runners of
// internal/appscript: a script is given one JSON document and prints one,
// {"ok": true, "data": …} or {"error": "<code>"}; its arguments are data,
// never script text. The two apps share one JSON contract, documented at
// the top of each script.
//
// Calendar's scripting dictionary has no accounts: an apple_calendar
// account is the app, every calendar it shows. It gives a recurring event
// as its series (its RRULE and excluded dates), queried with whose on the
// window; the occurrences are expanded here, in the user's zone. Its
// dictionary cannot change or delete one occurrence of a series: a write
// on an occurrence of a recurring event is calendar.ErrReadOnly, the
// series can be written. Its availability is unknown: the dictionary does
// not expose it. An outlook_classic account is one account of Outlook's
// profile, by the StoreID of its delivery store; Outlook expands the
// occurrences itself (Items.Restrict with IncludeRecurrences) and writes
// an occurrence as an exception of its series.
//
// A kind is offered where Detect finds its app, which never asks the app
// anything: only the user's "Connect" click does, and with it the
// permission prompt of the OS, or Outlook's programmatic-access warning.
// The adapters send no invitation: a draft or a patch with attendees is
// calendar.ErrInvalidEvent. Titles, descriptions and the app's texts are
// never logged.
package calapp

import (
	"context"
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/appscript"
	"github.com/easycraft/kleia/internal/modules/calendar"
)

// Script is one of the scripts embedded in Kleia: a closed set.
type Script string

// The scripts of Calendar (JXA).
const (
	AppleCalendars Script = "appleCalendars"
	AppleEvents    Script = "appleEvents"
	AppleGet       Script = "appleGet"
	AppleCreate    Script = "appleCreate"
	AppleUpdate    Script = "appleUpdate"
	AppleDelete    Script = "appleDelete"
)

// The scripts of classic Outlook (PowerShell over COM).
const (
	OutlookAccounts  Script = "outlookAccounts"
	OutlookCalendars Script = "outlookCalendars"
	OutlookEvents    Script = "outlookEvents"
	OutlookGet       Script = "outlookGet"
	OutlookCreate    Script = "outlookCreate"
	OutlookUpdate    Script = "outlookUpdate"
	OutlookDelete    Script = "outlookDelete"
)

// Bridge runs an embedded script of a calendar app: in is marshalled to
// JSON, the script's only input, and its data decoded into out (nil to
// discard it). Its errors are the calendar sentinels of the codes the
// scripts print (ErrAutomationDenied, ErrAppUnavailable,
// ErrAppAccountMissing, ErrEventNotFound, ErrEventChanged, ErrReadOnly,
// ErrInvalidEvent), ErrUnreachable when the app did not answer in time.
type Bridge interface {
	Run(ctx context.Context, s Script, in any, out any) error
}

// maxOutput bounds what a script prints: the events of a window.
const maxOutput = 16 << 20

// OSAScript is the Bridge of macOS: the JXA bridge of internal/appscript
// over the scripts of Calendar. Its zero value is ready to use.
type OSAScript struct {
	// path is the interpreter; osascript's when empty (tests only).
	path string
}

// Run implements Bridge.
func (o OSAScript) Run(ctx context.Context, s Script, in any, out any) error {
	b := appscript.Bridge{Scripts: scripts, Interpreter: appscript.JXA, MaxOutput: maxOutput, Path: o.path}
	return fromAppScript(b.Run(ctx, string(s), in, out))
}

// PowerShell is the Bridge of Windows: the PowerShell bridge of
// internal/appscript over the scripts of classic Outlook. Its zero value
// is ready to use.
type PowerShell struct {
	// path is the interpreter; the system's when empty (tests only).
	path string
}

// Run implements Bridge.
func (p PowerShell) Run(ctx context.Context, s Script, in any, out any) error {
	b := appscript.Bridge{Scripts: scripts, Interpreter: appscript.PowerShell, MaxOutput: maxOutput, Path: p.path}
	return fromAppScript(b.Run(ctx, string(s), in, out))
}

var (
	_ Bridge = OSAScript{}
	_ Bridge = PowerShell{}
)

// codes are the errors of the codes a script prints.
var codes = map[string]error{
	appscript.CodeAutomationDenied: calendar.ErrAutomationDenied,
	appscript.CodeAppUnavailable:   calendar.ErrAppUnavailable,
	"account_missing":              calendar.ErrAppAccountMissing,
	"calendar_missing":             fmt.Errorf("%w: no such calendar", calendar.ErrEventNotFound),
	"not_found":                    calendar.ErrEventNotFound,
	"changed":                      calendar.ErrEventChanged,
	"read_only":                    calendar.ErrReadOnly,
	"invalid_argument":             fmt.Errorf("%w: the app refused the argument", calendar.ErrInvalidEvent),
}

// Decode reads what a script printed: its data into out (nil to discard
// it), or the error of its code.
func Decode(printed []byte, out any) error {
	return fromAppScript(appscript.Decode(printed, out))
}

// fromAppScript gives an error of internal/appscript the calendar
// sentinel of its code; the app not answering is ErrUnreachable.
func fromAppScript(err error) error {
	if err == nil {
		return nil
	}
	var coded *appscript.Error
	if errors.As(err, &coded) {
		mapped, known := codes[coded.Code]
		switch {
		case known && coded.Err != nil:
			return fmt.Errorf("%w: %w", mapped, coded.Err)
		case known:
			return mapped
		}
		return fmt.Errorf("calapp: %w", err)
	}
	if errors.Is(err, appscript.ErrNoAnswer) {
		return fmt.Errorf("%w: %w", calendar.ErrUnreachable, err)
	}
	if errors.Is(err, appscript.ErrPayloadTooLarge) {
		return fmt.Errorf("%w: %w", calendar.ErrInvalidEvent, err)
	}
	return err
}
