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
	root := filepath.Join(t.TempDir(), "uploads")
	uploads, err := uploaddir.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := uploads.Create(idA, 6); err != nil {
		t.Fatal(err)
	}
	if err := uploads.Create(idA, 6); err == nil {
		t.Error("an existing upload was created again")
	}
	if err := uploads.WriteAt(idA, 3, []byte("def")); err != nil {
		t.Fatal(err)
	}
	if err := uploads.WriteAt(idA, 0, []byte("abc")); err != nil {
		t.Fatal(err)
	}
	if got, err := uploads.Read(idA); err != nil || string(got) != "abcdef" {
		t.Fatalf("read %q, %v", got, err)
	}
	if err := uploads.Create(idB, 10); err != nil {
		t.Fatal(err)
	}
	// Anything else in the folder is neither listed nor counted.
	_ = os.WriteFile(filepath.Join(root, "notes.txt"), []byte("not an upload"), 0o600)
	_ = os.Mkdir(filepath.Join(root, "0190a0b0-0000-7000-8000-00000000000c"), 0o700)
	ids, err := uploads.List()
	slices.Sort(ids)
	if err != nil || !slices.Equal(ids, []string{idA, idB}) {
		t.Fatalf("list %v, %v", ids, err)
	}
	if usage, err := uploads.Usage(); err != nil || usage != 16 {
		t.Errorf("usage %d, %v", usage, err)
	}
	if err := uploads.Remove(idA); err != nil {
		t.Fatal(err)
	}
	if err := uploads.Remove(idA); err != nil {
		t.Errorf("a second Remove: %v", err)
	}
	if _, err := uploads.Read(idA); err == nil {
		t.Error("a removed upload was read")
	}
	if err := uploads.WriteAt(idA, 0, []byte("x")); err == nil {
		t.Error("a removed upload was written")
	}
}

// Only a canonical UUID names a file: nothing leaves the directory.
func TestOnlyUploadIDsNameAFile(t *testing.T) {
	uploads, err := uploaddir.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../escape", "/etc/passwd", "0190A0B0-0000-7000-8000-00000000000A", "", "a"} {
		if err := uploads.Create(bad, 1); err == nil {
			t.Errorf("%q created", bad)
		}
		if err := uploads.WriteAt(bad, 0, nil); err == nil {
			t.Errorf("%q written", bad)
		}
		if _, err := uploads.Read(bad); err == nil {
			t.Errorf("%q read", bad)
		}
		if err := uploads.Remove(bad); err == nil {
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
	root := filepath.Join(t.TempDir(), "gone")
	uploads, err := uploaddir.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.RemoveAll(root)
	if _, err := uploads.List(); err == nil {
		t.Error("a removed folder listed")
	}
	if _, err := uploads.Usage(); err == nil {
		t.Error("a removed folder counted")
	}
	if err := uploads.Create(idA, 1); err == nil {
		t.Error("created in a removed folder")
	}
}
