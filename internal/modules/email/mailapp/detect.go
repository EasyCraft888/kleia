package mailapp

import (
	"io/fs"
	"maps"
	"os"
	"runtime"
	"sync"

	"github.com/easycraft/kleia/internal/modules/email"
)

// appleMailPath is where macOS installs Mail.
const appleMailPath = "/System/Applications/Mail.app"

// detector finds the app of one kind: its OS and where it is installed.
type detector struct {
	kind, goos, path string
}

// detectors are the kinds and their apps.
var detectors = []detector{
	{kind: email.KindAppleMail, goos: "darwin", path: appleMailPath},
}

var (
	detectOnce sync.Once
	detected   map[string]bool
)

// Detect tells, by kind, whether its app is available on this computer:
// the OS, and the app installed where the OS puts it. It is computed once,
// and never asks the app anything: no Apple event is sent.
func Detect() map[string]bool {
	detectOnce.Do(func() { detected = detect(runtime.GOOS, os.Stat) })
	return maps.Clone(detected)
}

// detect is Detect on an OS and a file system.
func detect(goos string, stat func(string) (fs.FileInfo, error)) map[string]bool {
	out := make(map[string]bool, len(detectors))
	for _, d := range detectors {
		ok := goos == d.goos
		if ok {
			fi, err := stat(d.path)
			ok = err == nil && fi.IsDir()
		}
		out[d.kind] = ok
	}
	return out
}
