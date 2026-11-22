//go:build darwin || linux

package files

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestSystemMarker(t *testing.T) {
	dir := t.TempDir()
	plain, marked := filepath.Join(dir, "plain.txt"), filepath.Join(dir, "marked.txt")
	for _, p := range []string{plain, marked} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := unix.Setxattr(marked, markerAttr, []byte("https://example.org/x.txt"), 0); err != nil {
		t.Skipf("extended attributes unsupported here: %v", err)
	}
	if !hasMarker(marked) || hasMarker(plain) || !DownloadDetector()(marked) {
		t.Errorf("marker %s not detected", markerAttr)
	}
}
