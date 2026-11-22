package files

import "os"

// markerStream is the alternate data stream Windows writes on downloaded
// files (Mark of the Web).
const markerStream = ":Zone.Identifier"

// hasMarker looks for the Mark of the Web.
func hasMarker(path string) bool {
	_, err := os.Stat(path + markerStream)
	return err == nil
}
