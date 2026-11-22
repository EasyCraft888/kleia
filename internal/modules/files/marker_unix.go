//go:build darwin || linux

package files

import "golang.org/x/sys/unix"

// hasMarker reads the download marker, an extended attribute.
func hasMarker(path string) bool {
	_, err := unix.Getxattr(path, markerAttr, nil)
	return err == nil
}
