package files

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSystemMarker(t *testing.T) {
	dir := t.TempDir()
	plain, marked := filepath.Join(dir, "plain.txt"), filepath.Join(dir, "marked.txt")
	for _, p := range []string{plain, marked} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(marked+markerStream, []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0o600); err != nil {
		t.Skipf("alternate data streams unsupported here: %v", err)
	}
	if !hasMarker(marked) || hasMarker(plain) || !DownloadDetector()(marked) {
		t.Error("Zone.Identifier not detected")
	}
}
