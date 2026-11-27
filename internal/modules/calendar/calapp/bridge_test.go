package calapp

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/modules/calendar"
)

func TestEveryScriptIsEmbedded(t *testing.T) {
	for _, s := range []Script{AppleCalendars, AppleEvents, AppleGet, AppleCreate, AppleUpdate, AppleDelete} {
		src, err := Source(s)
		if err != nil || !bytes.HasPrefix(src, []byte("// Prelude of every Calendar script")) || !bytes.Contains(src, []byte("function run(argv)")) {
			t.Errorf("%s: %v", s, err)
		}
	}
	for _, s := range []Script{OutlookAccounts, OutlookCalendars, OutlookEvents, OutlookGet, OutlookCreate, OutlookUpdate, OutlookDelete} {
		src, err := Source(s)
		if err != nil || !bytes.HasPrefix(src, []byte("# Prelude of every classic Outlook calendar script")) || !bytes.Contains(src, []byte("\nMain {")) {
			t.Errorf("%s: %v", s, err)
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

func TestTheSystemBridgesRunTheAppsScripts(t *testing.T) {
	if err := (OSAScript{path: "/nonexistent/osascript"}).Run(context.Background(), AppleCalendars, struct{}{}, nil); !errors.Is(err, calendar.ErrAppUnavailable) {
		t.Errorf("no osascript: %v", err)
	}
	if err := (PowerShell{path: "/nonexistent/powershell.exe"}).Run(context.Background(), OutlookCalendars, struct{}{}, nil); !errors.Is(err, calendar.ErrAppUnavailable) {
		t.Errorf("no powershell: %v", err)
	}
	if err := (OSAScript{path: "/nonexistent/osascript"}).Run(context.Background(), AppleCalendars, strings.Repeat("x", 300<<10), nil); !errors.Is(err, calendar.ErrInvalidEvent) {
		t.Errorf("too large: %v", err)
	}
	done, cancel := context.WithCancel(context.Background())
	cancel()
	if err := (OSAScript{}).Run(done, AppleCalendars, struct{}{}, nil); err == nil {
		t.Error("cancelled")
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
	if got := detect("darwin", p(true, true)); !got[calendar.KindAppleCalendar] || got[calendar.KindOutlookClassic] {
		t.Errorf("mac: %v", got)
	}
	if len(asked) != 1 || asked[0] != "/System/Applications/Calendar.app" {
		t.Errorf("looked at %q", asked)
	}
	if got := detect("darwin", p(false, false)); got[calendar.KindAppleCalendar] {
		t.Errorf("a file: %v", got)
	}
	asked = nil
	if got := detect("windows", p(true, true)); got[calendar.KindAppleCalendar] || !got[calendar.KindOutlookClassic] {
		t.Errorf("windows: %v", got)
	}
	if len(asked) != 1 || asked[0] != "Outlook.Application" {
		t.Errorf("looked at %q", asked)
	}
	if got := detect("linux", p(true, true)); got[calendar.KindAppleCalendar] || got[calendar.KindOutlookClassic] {
		t.Errorf("linux: %v", got)
	}
	first := Detect()
	first[calendar.KindAppleCalendar] = !first[calendar.KindAppleCalendar]
	if Detect()[calendar.KindAppleCalendar] == first[calendar.KindAppleCalendar] {
		t.Error("Detect hands out its own map")
	}
}
