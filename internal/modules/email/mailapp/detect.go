package mailapp

import (
	"io/fs"
	"maps"
	"os"
	"runtime"
	"sync"

	"github.com/easycraft/kleia/internal/appscript"
	"github.com/easycraft/kleia/internal/modules/email"
)

// appleMailPath is where macOS installs Mail.
const appleMailPath = "/System/Applications/Mail.app"

// outlookProgID is the COM class of classic Outlook. New Outlook and
// Outlook for Mac register none.
const outlookProgID = "Outlook.Application"

// probes are what detection may look at: files, and the COM classes the
// registry holds. Neither reaches an app.
type probes struct {
	stat       func(string) (fs.FileInfo, error)
	registered func(progID string) bool
}

// detector finds the app of one kind: its OS, and how it is installed.
type detector struct {
	kind, goos string
	installed  func(probes) bool
}

// detectors are the kinds and their apps.
var detectors = []detector{
	{kind: email.KindAppleMail, goos: "darwin", installed: func(p probes) bool {
		fi, err := p.stat(appleMailPath)
		return err == nil && fi.IsDir()
	}},
	{kind: email.KindOutlookClassic, goos: "windows", installed: func(p probes) bool {
		return p.registered(outlookProgID)
	}},
}

var (
	detectOnce sync.Once
	detected   map[string]bool
)

// Detect tells, by kind, whether its app is available on this computer:
// the OS, and the app installed where the OS puts it (Mail.app), or its
// COM class registered (classic Outlook). It is computed once, and never
// asks the app anything: no Apple event is sent, no COM object created.
func Detect() map[string]bool {
	detectOnce.Do(func() { detected = detect(runtime.GOOS, probes{stat: os.Stat, registered: appscript.COMRegistered}) })
	return maps.Clone(detected)
}

// detect is Detect on an OS and its probes.
func detect(goos string, p probes) map[string]bool {
	out := make(map[string]bool, len(detectors))
	for _, d := range detectors {
		out[d.kind] = goos == d.goos && d.installed(p)
	}
	return out
}
