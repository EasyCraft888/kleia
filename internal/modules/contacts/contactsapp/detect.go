package contactsapp

import (
	"io/fs"
	"maps"
	"os"
	"runtime"
	"sync"

	"github.com/easycraft/kleia/internal/appscript"
	"github.com/easycraft/kleia/internal/modules/contacts"
)

// appleContactsPath is where macOS installs Contacts.
const appleContactsPath = "/System/Applications/Contacts.app"

// outlookProgID is the COM class of classic Outlook. New Outlook and
// Outlook for Mac register none.
const outlookProgID = "Outlook.Application"

// probes are what detection may look at: files, and the COM classes the
// registry holds. Neither reaches an app.
type probes struct {
	stat       func(string) (fs.FileInfo, error)
	registered func(progID string) bool
}

var (
	detectOnce sync.Once
	detected   map[string]bool
)

// Detect tells, by kind, whether its app is available on this computer:
// the OS, and Contacts.app installed where macOS puts it, or the COM class
// of classic Outlook registered. It is computed once, and never asks the
// app anything: no Apple event is sent, no COM object created, so no
// permission prompt is shown.
func Detect() map[string]bool {
	detectOnce.Do(func() { detected = detect(runtime.GOOS, probes{stat: os.Stat, registered: appscript.COMRegistered}) })
	return maps.Clone(detected)
}

// detect is Detect on an OS and its probes.
func detect(goos string, p probes) map[string]bool {
	apple := false
	if goos == "darwin" {
		fi, err := p.stat(appleContactsPath)
		apple = err == nil && fi.IsDir()
	}
	return map[string]bool{
		contacts.KindAppleContacts:  apple,
		contacts.KindOutlookClassic: goos == "windows" && p.registered(outlookProgID),
	}
}
