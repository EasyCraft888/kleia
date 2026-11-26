package knowledge

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A file is read whole up to its limit, never past it.
func TestReadAtMost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doc.pdf")
	if err := os.WriteFile(path, []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	if data, err := readAtMost(path, 5); err != nil || string(data) != "12345" {
		t.Fatalf("at the limit: %q, %v", data, err)
	}
	if _, err := readAtMost(path, 4); !errors.Is(err, errTooLarge) {
		t.Fatalf("over the limit: %v, want errTooLarge", err)
	}
	if _, err := readAtMost(filepath.Join(t.TempDir(), "missing"), 5); err == nil || errors.Is(err, errTooLarge) {
		t.Fatalf("missing: %v, want a read failure", err)
	}
}
