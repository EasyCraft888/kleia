package files

import (
	"github.com/easycraft/kleia/internal/fsguard"
)

// DownloadDetector returns the function that tells whether a file came from
// the Internet: it lies under one of the download folders (the user's
// Downloads folder), or it carries the marker the system puts on downloads
// (macOS: xattr com.apple.quarantine; Windows: the Zone.Identifier stream;
// Linux: xattr user.xdg.origin.url).
func DownloadDetector(folders ...string) func(path string) bool {
	return detector(hasMarker, folders...)
}

func detector(marker func(string) bool, folders ...string) func(path string) bool {
	var dirs []string
	for _, f := range folders {
		if f != "" {
			dirs = append(dirs, f)
		}
	}
	var under *fsguard.Guard
	if len(dirs) > 0 {
		under, _ = fsguard.New(dirs, nil) // fails only without an absolute home folder: the marker alone then decides
	}
	return func(path string) bool {
		if under != nil {
			if _, err := under.Check(path, fsguard.Read); err == nil {
				return true
			}
		}
		return marker(path)
	}
}
