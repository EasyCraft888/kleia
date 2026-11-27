// Package appscript runs the closed scripts of the apps installed on the
// machine (ADR 0029, ADR 0080 § Installed apps): JXA through
// /usr/bin/osascript on macOS, PowerShell over COM on Windows. Each module
// keeps its own scripts, embedded in its binary, and hands them to a
// Bridge as an fs.FS (its embed.FS) with the files of each script; this
// package only runs them.
//
// A script is given one JSON document, and prints one JSON document:
// {"ok": true, "data": …} or {"error": "<code>"}. Its arguments are data,
// never script text: no script is templated, none evaluates anything. The
// osascript bridge passes the JSON as one argument, the PowerShell bridge
// on its standard input, to the powershell.exe of the system directory.
// What the app answers is never logged; of the interpreter's own errors
// only their number is read.
//
// A code the script printed, or that the interpreter's failure means
// (macOS refusing the Apple event: automation_denied; the app gone:
// app_unavailable), is an *Error carrying it: the caller maps the codes to
// its own errors.
package appscript

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

// Codes every bridge may give, whatever the script: the OS or the app
// refusing Kleia the control of the app, and the app not available.
const (
	CodeAutomationDenied = "automation_denied"
	CodeAppUnavailable   = "app_unavailable"
)

// MaxPayload bounds the JSON given to a script: an argument of the
// command line for osascript, the standard input for PowerShell.
const MaxPayload = 256 << 10

var (
	// ErrPayloadTooLarge is an argument over MaxPayload.
	ErrPayloadTooLarge = errors.New("appscript: the argument is too large")
	// ErrNoAnswer is the app not answering before the context was done.
	ErrNoAnswer = errors.New("appscript: the app did not answer in time")
)

// Error is a code: one a script printed, or the one the interpreter's
// failure means. Code is a short word of a-z and _, or "" when the script
// printed something else (never the app's text).
type Error struct {
	Code string
	// Err is the cause, when the code comes from the run itself (the
	// interpreter missing); nil for a code the script printed.
	Err error
}

func (e *Error) Error() string {
	code := e.Code
	if code == "" {
		code = "no code"
	}
	if e.Err != nil {
		return fmt.Sprintf("appscript: the script failed (%s): %v", code, e.Err)
	}
	return "appscript: the script failed (" + code + ")"
}

func (e *Error) Unwrap() error { return e.Err }

// CodeOf is the code of err when it is an *Error.
func CodeOf(err error) (string, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e.Code, true
	}
	return "", false
}

// Scripts is a closed set of scripts: their files in FS (a module's
// embed.FS), by script name. A script's text is its files joined by a
// newline, in order: typically the prelude of its app, then its own body.
// Nothing else is ever written into a script.
type Scripts struct {
	FS    fs.FS
	Files map[string][]string
}

// Source is the text of the script name, as it runs; an unknown script is
// an error.
func (s Scripts) Source(name string) ([]byte, error) {
	files, ok := s.Files[name]
	if !ok || s.FS == nil || len(files) == 0 {
		return nil, fmt.Errorf("appscript: no script %q", name)
	}
	var out []byte
	for i, f := range files {
		b, err := fs.ReadFile(s.FS, f)
		if err != nil {
			return nil, fmt.Errorf("appscript: %w", err)
		}
		if i > 0 {
			out = append(out, '\n')
		}
		out = append(out, b...)
	}
	return out, nil
}

// Decode reads what a script printed: its data into out (nil to discard
// it), or the *Error of its code.
func Decode(printed []byte, out any) error {
	var r struct {
		OK    bool            `json:"ok"`
		Data  json.RawMessage `json:"data"`
		Error string          `json:"error"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(printed), &r); err != nil {
		return fmt.Errorf("appscript: unreadable answer: %w", err)
	}
	if r.Error != "" {
		return &Error{Code: safeCode(r.Error)}
	}
	if !r.OK {
		return errors.New("appscript: the script answered neither data nor an error")
	}
	if out == nil || len(r.Data) == 0 {
		return nil
	}
	if err := json.Unmarshal(r.Data, out); err != nil {
		return fmt.Errorf("appscript: unreadable data: %w", err)
	}
	return nil
}

// safeCode keeps a code when it is one (a short word of a-z and _), never
// text the app made up.
func safeCode(code string) string {
	if code == "" || len(code) > 32 || strings.Trim(code, "abcdefghijklmnopqrstuvwxyz_") != "" {
		return ""
	}
	return code
}
