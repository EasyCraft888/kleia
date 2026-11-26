package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/ports"
)

// binaries finds the programs it lists, by name.
type binaries map[string]string

func (b binaries) Locate(name string) (string, error) {
	if p, ok := b[name]; ok {
		return p, nil
	}
	return "", fmt.Errorf("%s: %w", name, ports.ErrBinaryMissing)
}

// The zones every guard gets are Kleia's folders, plus the rclone.conf
// rclone reads next to its program when rclone is found at start; nothing
// more when it is not. The CLI runner, the files module and the bash
// sandbox get that one list.
func TestProtectedZonesCoverRcloneConfigBesideItsProgram(t *testing.T) {
	dirs := appdirs.In(t.TempDir())
	bin := t.TempDir()
	if got := protectedZones(dirs, binaries{}); !slices.Equal(got, dirs.Protected()) {
		t.Fatalf("without rclone: %q", got)
	}
	got := protectedZones(dirs, binaries{"rclone": filepath.Join(bin, "rclone")})
	want := append(dirs.Protected(), filepath.Join(bin, "rclone.conf"))
	if !slices.Equal(got, want) {
		t.Fatalf("with rclone: %q, want %q", got, want)
	}
	d := newCLIDeps(nil, binaries{}, got)
	if !slices.Equal(d.Protected, want) || !slices.Equal(filesDeps(nil, nil, d).Protected, want) {
		t.Fatalf("the runner and the files module get %q and %q", d.Protected, filesDeps(nil, nil, d).Protected)
	}
}
