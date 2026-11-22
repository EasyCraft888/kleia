// Package mailapp is the adapter of the email.Mailbox and email.Sender
// ports over a mail app installed on the machine, through the app's
// automation interface (ADR 0022): Apple Mail on macOS, through JXA, and
// classic Outlook on Windows, through its COM object model from PowerShell.
//
// Kleia reaches the app through one Bridge port that runs a closed set of
// scripts embedded in the binary (Script). A script is given one JSON
// document, and prints one JSON document: {"ok": true, "data": …} or
// {"error": "<code>"}. Its arguments are data, never script text: no
// script is templated, none evaluates anything. OSAScript is the bridge of
// macOS, over /usr/bin/osascript, the JSON one argument; PowerShell the
// bridge of Windows, over the powershell.exe of the system directory, the
// JSON on its standard input.
//
// The adapter is the same for every app: a kind (email.KindAppleMail,
// email.KindOutlookClassic) is the set of its scripts, which share one JSON
// contract, documented at the top of each script, and the form of its
// message ids. A kind is offered where Detect finds its app, which never
// asks the app anything: only the user's "Connect" click does, and with it
// the permission prompt of the OS, or Outlook's programmatic-access
// warning.
//
// The adapter only looks: no script sets a read mark, moves or deletes a
// message. It reads the account's inbox newest first, a message as its
// text and its HTML (derived from its source when the app gives only that),
// its attachments from their metadata. A search scans the SearchWindow most recent messages of
// the mailbox, and says so when the mailbox holds more
// (email.LimitedSearch). Sending makes a new message in the app and sends
// it, once; a reply goes through the app's own reply to the original,
// found by its Message-ID among the SearchWindow most recent messages of
// the inbox, without opening a window. The app files what it sends
// itself, and does not tell the Message-ID it gave. Subjects, bodies and
// the app's texts are never logged.
package mailapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/easycraft/kleia/internal/modules/email"
)

// Script is one of the scripts embedded in Kleia: a closed set.
type Script string

// The scripts of Apple Mail (JXA).
const (
	AppleAccounts Script = "appleAccounts"
	AppleList     Script = "appleList"
	AppleSearch   Script = "appleSearch"
	AppleGet      Script = "appleGet"
	AppleHeaders  Script = "appleHeaders"
	AppleSend     Script = "appleSend"
)

// The scripts of classic Outlook (PowerShell over COM).
const (
	OutlookAccounts Script = "outlookAccounts"
	OutlookList     Script = "outlookList"
	OutlookSearch   Script = "outlookSearch"
	OutlookGet      Script = "outlookGet"
	OutlookHeaders  Script = "outlookHeaders"
	OutlookSend     Script = "outlookSend"
)

// Bridge runs an embedded script of a mail app: in is marshalled to JSON,
// the script's only input, and its data decoded into out (nil to
// discard it). The errors are this package's: the app's codes
// (ErrAutomationDenied, ErrAppUnavailable, ErrAppAccountMissing,
// ErrNotFound, ErrMailboxMissing, email.ErrOutcomeUnknown,
// ErrInvalidArgument), ErrNoAnswer when the app did not answer before ctx.
type Bridge interface {
	Run(ctx context.Context, s Script, in any, out any) error
}

// MaxPayload bounds the JSON given to a script: an argument of the
// command line for osascript, the standard input for PowerShell.
const MaxPayload = 256 << 10

// SearchWindow is how many of the most recent messages of a mailbox a
// search scans, and among which a reply finds its original (ADR 0022).
const SearchWindow = 500

// Errors of a bridge, the app's answers. The first three are the email
// package's: they have their own codes.
var (
	ErrAutomationDenied  = email.ErrAutomationDenied
	ErrAppUnavailable    = email.ErrAppUnavailable
	ErrAppAccountMissing = email.ErrAppAccountMissing
	// ErrNotFound: the app holds no such message (or no such original).
	ErrNotFound = errors.New("mailapp: no such message")
	// ErrMailboxMissing: the account has no mailbox of that name.
	ErrMailboxMissing = errors.New("mailapp: no such mailbox")
	// ErrInvalidArgument: the script refused its argument.
	ErrInvalidArgument = errors.New("mailapp: the script refused its argument")
	// ErrPayloadTooLarge: the argument exceeds MaxPayload.
	ErrPayloadTooLarge = errors.New("mailapp: the argument is too large")
	// ErrNoAnswer: the app did not answer in time; it is unreachable.
	ErrNoAnswer = fmt.Errorf("%w: the mail app did not answer in time", email.ErrUnreachable)
)

// codes are the errors of the codes a script prints.
var codes = map[string]error{
	"automation_denied": ErrAutomationDenied,
	"app_unavailable":   ErrAppUnavailable,
	"account_missing":   ErrAppAccountMissing,
	"not_found":         ErrNotFound,
	"mailbox_missing":   ErrMailboxMissing,
	"outcome_unknown":   email.ErrOutcomeUnknown,
	"invalid_argument":  ErrInvalidArgument,
}

// coded tells whether err is the error of one of the codes a script
// prints: the app answered, the script ran to its end.
func coded(err error) bool {
	for _, c := range codes {
		if errors.Is(err, c) {
			return true
		}
	}
	return false
}

// Decode reads what a script printed: its data into out (nil to discard
// it), or the error of its code. A code that is not one of the set is a
// failure, named only if it has the form of a code.
func Decode(printed []byte, out any) error {
	var r struct {
		OK    bool            `json:"ok"`
		Data  json.RawMessage `json:"data"`
		Error string          `json:"error"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(printed), &r); err != nil {
		return fmt.Errorf("mailapp: unreadable answer: %w", err)
	}
	if r.Error != "" {
		if err, ok := codes[r.Error]; ok {
			return err
		}
		return fmt.Errorf("mailapp: the script failed (%s)", safeCode(r.Error))
	}
	if !r.OK {
		return errors.New("mailapp: the script answered neither data nor an error")
	}
	if out == nil || len(r.Data) == 0 {
		return nil
	}
	if err := json.Unmarshal(r.Data, out); err != nil {
		return fmt.Errorf("mailapp: unreadable data: %w", err)
	}
	return nil
}

// safeCode keeps a code when it is one (a short word of a-z and _), never
// text the app made up.
func safeCode(code string) string {
	if code == "" || len(code) > 32 || strings.Trim(code, "abcdefghijklmnopqrstuvwxyz_") != "" {
		return "no code"
	}
	return code
}
