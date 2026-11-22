//go:build !darwin && !linux && !windows

package files

// hasMarker: no known download marker on this system.
func hasMarker(string) bool { return false }
