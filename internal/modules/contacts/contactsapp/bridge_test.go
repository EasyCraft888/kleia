package contactsapp

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/appscript"
	"github.com/easycraft/kleia/internal/modules/contacts"
)

func TestEveryScriptIsEmbedded(t *testing.T) {
	for _, s := range Scripts() {
		src, err := Source(s)
		if err != nil {
			t.Errorf("%s: %v", s, err)
			continue
		}
		if strings.HasPrefix(string(s), "apple") {
			if !bytes.HasPrefix(src, []byte("// Prelude of every Contacts script")) || !bytes.Contains(src, []byte("function run(argv)")) {
				t.Errorf("%s: not a Contacts script", s)
			}
			continue
		}
		if !bytes.HasPrefix(src, []byte("# Prelude of every classic Outlook contacts script")) || !bytes.Contains(src, []byte("\nMain {")) {
			t.Errorf("%s: not an Outlook script", s)
		}
		for i, c := range src {
			if c > 0x7f {
				t.Errorf("%s: a byte that is not ASCII at %d", s, i)
				break
			}
		}
	}
	if _, err := Source("appleNothing"); err == nil {
		t.Error("a script outside the set")
	}
}

// TestTheScriptsOnlyRead checks that no script sets a property or saves:
// both kinds are read-only (ADR 0081).
func TestTheScriptsOnlyRead(t *testing.T) {
	for _, s := range Scripts() {
		src, _ := Source(s)
		for _, w := range []string{".Save(", ".Delete(", ".save(", ".delete(", "make(", "Make(", ".Move("} {
			if bytes.Contains(src, []byte(w)) {
				t.Errorf("%s writes: %q", s, w)
			}
		}
	}
}

func TestTheSystemBridgesRunTheAppsScripts(t *testing.T) {
	if err := (OSAScript{path: "/nonexistent/osascript"}).Run(context.Background(), AppleGroups, struct{}{}, nil); !errors.Is(err, contacts.ErrAppUnavailable) {
		t.Errorf("no osascript: %v", err)
	}
	if err := (PowerShell{path: "/nonexistent/powershell.exe"}).Run(context.Background(), OutlookGroups, struct{}{}, nil); !errors.Is(err, contacts.ErrAppUnavailable) {
		t.Errorf("no powershell: %v", err)
	}
	if err := (OSAScript{path: "/nonexistent/osascript"}).Run(context.Background(), AppleGroups, strings.Repeat("x", 300<<10), nil); !errors.Is(err, appscript.ErrPayloadTooLarge) {
		t.Errorf("too large: %v", err)
	}
	done, cancel := context.WithCancel(context.Background())
	cancel()
	if err := (OSAScript{}).Run(done, AppleGroups, struct{}{}, nil); err == nil {
		t.Error("cancelled")
	}
}

func TestTheCodesOfTheScriptsAreTheContactsErrors(t *testing.T) {
	for printed, want := range map[string]error{
		`{"error":"automation_denied"}`: contacts.ErrAutomationDenied,
		`{"error":"app_unavailable"}`:   contacts.ErrAppUnavailable,
		`{"error":"account_missing"}`:   contacts.ErrAppAccountMissing,
		`{"error":"not_found"}`:         contacts.ErrContactNotFound,
		`{"error":"group_missing"}`:     contacts.ErrContactNotFound,
		`{"error":"invalid_argument"}`:  contacts.ErrInvalidAccount,
		`{"error":"unreachable"}`:       contacts.ErrUnreachable,
	} {
		if err := Decode([]byte(printed), nil); !errors.Is(err, want) {
			t.Errorf("%s: %v", printed, err)
		}
	}
	if err := Decode([]byte(`{"error":"failed"}`), nil); err == nil || errors.Is(err, contacts.ErrContactNotFound) {
		t.Errorf("an unknown code: %v", err)
	}
	if err := Decode([]byte(`{"ok":true,"data":{"groups":[]}}`), &groupsOut{}); err != nil {
		t.Errorf("data: %v", err)
	}
	if err := fromAppScript(&appscript.Error{Code: appscript.CodeAppUnavailable, Err: errors.New("gone")}); !errors.Is(err, contacts.ErrAppUnavailable) {
		t.Errorf("a cause: %v", err)
	}
	if err := fromAppScript(appscript.ErrNoAnswer); !errors.Is(err, contacts.ErrUnreachable) {
		t.Errorf("no answer: %v", err)
	}
}

type fakeInfo struct {
	fs.FileInfo
	dir bool
}

func (f fakeInfo) IsDir() bool { return f.dir }

func TestDetectNeverAsksTheApp(t *testing.T) {
	var asked []string
	p := func(dir, registered bool) probes {
		return probes{
			stat: func(path string) (fs.FileInfo, error) {
				asked = append(asked, path)
				return fakeInfo{dir: dir}, nil
			},
			registered: func(id string) bool {
				asked = append(asked, id)
				return registered
			},
		}
	}
	if got := detect("darwin", p(true, true)); !got[contacts.KindAppleContacts] || got[contacts.KindOutlookClassic] {
		t.Errorf("mac: %v", got)
	}
	if len(asked) != 1 || asked[0] != "/System/Applications/Contacts.app" {
		t.Errorf("looked at %q", asked)
	}
	if got := detect("darwin", p(false, false)); got[contacts.KindAppleContacts] {
		t.Errorf("a file: %v", got)
	}
	asked = nil
	if got := detect("windows", p(true, true)); got[contacts.KindAppleContacts] || !got[contacts.KindOutlookClassic] {
		t.Errorf("windows: %v", got)
	}
	if len(asked) != 1 || asked[0] != "Outlook.Application" {
		t.Errorf("looked at %q", asked)
	}
	if got := detect("linux", p(true, true)); got[contacts.KindAppleContacts] || got[contacts.KindOutlookClassic] {
		t.Errorf("linux: %v", got)
	}
	first := Detect()
	first[contacts.KindAppleContacts] = !first[contacts.KindAppleContacts]
	if Detect()[contacts.KindAppleContacts] == first[contacts.KindAppleContacts] {
		t.Error("Detect hands out its own map")
	}
}
