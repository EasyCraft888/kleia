// Package contactsapp is the adapter of the contacts.ContactBook port over
// a contacts app installed on the machine, through the app's automation
// interface (ADR 0029, ADR 0081 § Installed apps): Contacts on macOS,
// through JXA, and classic Outlook on Windows, through its COM object
// model from PowerShell. Both kinds are read-only in V0: they have no
// contacts.ContactEditor, and a write is contacts.ErrReadOnly before any
// script runs.
//
// Kleia reaches the app through one Bridge port that runs a closed set of
// scripts embedded in the binary (Script), with the runners of
// internal/appscript: a script is given one JSON document and prints one,
// {"ok": true, "data": …} or {"error": "<code>"}; its arguments are data,
// never script text. The two apps share one JSON contract (contract.go),
// documented at the top of each script.
//
// Contacts' scripting dictionary has no accounts: an apple_contacts
// account is the app, every contact it shows, its groups the app's
// top-level groups. An outlook_classic account is one account of
// Outlook's profile, by the StoreID of its delivery store; its groups are
// the contact folders under the default Contacts folder, and a contact of
// the default folder is in no group, as with Microsoft Graph.
//
// A kind is offered where Detect finds its app, which never asks the app
// anything: only the user's "Connect" click does, and with it the
// permission prompt of the OS, or Outlook's programmatic-access warning.
// Contact contents and the app's texts are never logged.
package contactsapp

import (
	"context"
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/appscript"
	"github.com/easycraft/kleia/internal/modules/contacts"
)

// Script is one of the scripts embedded in Kleia: a closed set.
type Script string

// The scripts of Contacts (JXA).
const (
	AppleGroups Script = "appleGroups"
	ApplePeople Script = "applePeople"
	AppleGet    Script = "appleGet"
)

// The scripts of classic Outlook (PowerShell over COM).
const (
	OutlookAccounts Script = "outlookAccounts"
	OutlookGroups   Script = "outlookGroups"
	OutlookPeople   Script = "outlookPeople"
	OutlookGet      Script = "outlookGet"
)

// Scripts are every script of the set, in order.
func Scripts() []Script {
	return []Script{AppleGroups, ApplePeople, AppleGet, OutlookAccounts, OutlookGroups, OutlookPeople, OutlookGet}
}

// Bridge runs an embedded script of a contacts app: in is marshalled to
// JSON, the script's only input, and its data decoded into out (nil to
// discard it). Its errors are the contacts sentinels of the codes the
// scripts print (ErrAutomationDenied, ErrAppUnavailable,
// ErrAppAccountMissing, ErrContactNotFound), ErrUnreachable when the app
// did not answer in time.
type Bridge interface {
	Run(ctx context.Context, s Script, in any, out any) error
}

// maxOutput bounds what a script prints: up to contacts.MaxRead contacts.
const maxOutput = 32 << 20

// OSAScript is the Bridge of macOS: the JXA bridge of internal/appscript
// over the scripts of Contacts. Its zero value is ready to use.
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
	appscript.CodeAutomationDenied: contacts.ErrAutomationDenied,
	appscript.CodeAppUnavailable:   contacts.ErrAppUnavailable,
	"account_missing":              contacts.ErrAppAccountMissing,
	"group_missing":                fmt.Errorf("%w: no such group", contacts.ErrContactNotFound),
	"not_found":                    contacts.ErrContactNotFound,
	"unreachable":                  fmt.Errorf("%w: the app did not answer in time", contacts.ErrUnreachable),
	"invalid_argument":             fmt.Errorf("%w: the app refused the argument", contacts.ErrInvalidAccount),
}

// Decode reads what a script printed: its data into out (nil to discard
// it), or the error of its code.
func Decode(printed []byte, out any) error {
	return fromAppScript(appscript.Decode(printed, out))
}

// fromAppScript gives an error of internal/appscript the contacts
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
		return fmt.Errorf("contactsapp: %w", err)
	}
	if errors.Is(err, appscript.ErrNoAnswer) {
		return fmt.Errorf("%w: %w", contacts.ErrUnreachable, err)
	}
	return err //nolint:wrapcheck // appscript's own errors say what failed
}
