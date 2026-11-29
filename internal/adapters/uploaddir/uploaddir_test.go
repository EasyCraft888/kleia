package uploaddir_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/uploaddir"
)

const (
	idA = "0190a0b0-0000-7000-8000-00000000000a"
	idB = "0190a0b0-0000-7000-8000-00000000000b"
)

func TestFilesAreWrittenReadAndRemoved(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "uploads")
	d, err := uploaddir.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Create(idA, 6); err != nil {
		t.Fatal(err)
	}
	if err := d.Create(idA, 6); err == nil {
		t.Error("an existing upload was created again")
	}
	if err := d.WriteAt(idA, 3, []byte("def")); err != nil {
		t.Fatal(err)
	}
	if err := d.WriteAt(idA, 0, []byte("abc")); err != nil {
		t.Fatal(err)
	}
	if got, err := d.Read(idA); err != nil || string(got) != "abcdef" {
		t.Fatalf("read %q, %v", got, err)
	}
	if err := d.Create(idB, 10); err != nil {
		t.Fatal(err)
	}
	// Anything else in the folder is neither listed nor counted.
	_ = os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("not an upload"), 0o600)
	_ = os.Mkdir(filepath.Join(dir, "0190a0b0-0000-7000-8000-00000000000c"), 0o700)
	ids, err := d.List()
	slices.Sort(ids)
	if err != nil || !slices.Equal(ids, []string{idA, idB}) {
		t.Fatalf("list %v, %v", ids, err)
	}
	if n, err := d.Usage(); err != nil || n != 16 {
		t.Errorf("usage %d, %v", n, err)
	}
	if err := d.Remove(idA); err != nil {
		t.Fatal(err)
	}
	if err := d.Remove(idA); err != nil {
		t.Errorf("a second Remove: %v", err)
	}
	if _, err := d.Read(idA); err == nil {
		t.Error("a removed upload was read")
	}
	if err := d.WriteAt(idA, 0, []byte("x")); err == nil {
		t.Error("a removed upload was written")
	}
}

// Only a canonical UUID names a file: nothing leaves the directory.
func TestOnlyUploadIDsNameAFile(t *testing.T) {
	d, err := uploaddir.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../escape", "/etc/passwd", "0190A0B0-0000-7000-8000-00000000000A", "", "a"} {
		if err := d.Create(bad, 1); err == nil {
			t.Errorf("%q created", bad)
		}
		if err := d.WriteAt(bad, 0, nil); err == nil {
			t.Errorf("%q written", bad)
		}
		if _, err := d.Read(bad); err == nil {
			t.Errorf("%q read", bad)
		}
		if err := d.Remove(bad); err == nil {
			t.Errorf("%q removed", bad)
		}
	}
}

func TestAnUnusableFolder(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	_ = os.WriteFile(file, nil, 0o600)
	if _, err := uploaddir.Open(filepath.Join(file, "uploads")); err == nil {
		t.Error("a folder under a file opened")
	}
	dir := filepath.Join(t.TempDir(), "gone")
	d, err := uploaddir.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.RemoveAll(dir)
	if _, err := d.List(); err == nil {
		t.Error("a removed folder listed")
	}
	if _, err := d.Usage(); err == nil {
		t.Error("a removed folder counted")
	}
	if err := d.Create(idA, 1); err == nil {
		t.Error("created in a removed folder")
	}
}
