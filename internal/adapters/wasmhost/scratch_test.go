package wasmhost

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	experimentalsys "github.com/tetratelabs/wazero/experimental/sys"
)

func scratchFor(t *testing.T, dir string, limit int64) *scratchFS {
	t.Helper()
	scratch, err := newScratchFS(dir, limit)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = scratch.Close() })
	return scratch
}

func create(t *testing.T, scratch *scratchFS, path string) experimentalsys.File {
	t.Helper()
	f, errno := scratch.OpenFile(path, experimentalsys.O_CREAT|experimentalsys.O_RDWR, 0o600)
	if errno != 0 {
		t.Fatalf("open %s: %v", path, errno)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func TestScratchCapsWhatIsWritten(t *testing.T) {
	f := create(t, scratchFor(t, t.TempDir(), 10), "a.txt")
	if n, errno := f.Write([]byte("123456")); errno != 0 || n != 6 {
		t.Fatalf("write = %d %v", n, errno)
	}
	if _, errno := f.Pwrite([]byte("12345"), 0); errno != experimentalsys.EIO {
		t.Fatalf("pwrite past the room = %v, want EIO", errno)
	}
	if _, errno := f.Pwrite([]byte("1234"), 0); errno != 0 {
		t.Fatalf("pwrite within the room = %v", errno)
	}
	if errno := f.Truncate(100); errno != experimentalsys.EIO {
		t.Fatalf("truncate past the room = %v, want EIO", errno)
	}
	if errno := f.Truncate(2); errno != 0 {
		t.Fatalf("truncate down = %v", errno)
	}
	if _, errno := f.Write([]byte("x")); errno != experimentalsys.EIO {
		t.Fatalf("write past the room = %v, want EIO", errno)
	}
}

// A byte written far past the end leaves a gap the host may fill: the gap
// counts as written.
func TestScratchChargesTheGapPastTheEnd(t *testing.T) {
	scratch := scratchFor(t, t.TempDir(), 1<<20)
	f := create(t, scratch, "sparse")
	if _, errno := f.Seek(50<<30, io.SeekStart); errno != 0 {
		t.Fatalf("seek: %v", errno)
	}
	if _, errno := f.Write([]byte("x")); errno != experimentalsys.EIO {
		t.Fatalf("write 50 GiB past the end = %v, want EIO", errno)
	}
	if _, errno := f.Pwrite([]byte("x"), 50<<30); errno != experimentalsys.EIO {
		t.Fatalf("pwrite 50 GiB past the end = %v, want EIO", errno)
	}
	if st, errno := f.Stat(); errno != 0 || st.Size != 0 {
		t.Fatalf("size = %d %v, want 0", st.Size, errno)
	}
	if _, errno := f.Pwrite([]byte("x"), 1000); errno != 0 {
		t.Fatalf("pwrite within the room = %v", errno)
	}
	if got := scratch.room.Load(); got != 1<<20-1001 {
		t.Fatalf("room left = %d, want %d", got, 1<<20-1001)
	}
}

func TestScratchRefusesLinks(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	scratch := scratchFor(t, dir, 10)
	if errno := scratch.Symlink("a.txt", "b"); errno != experimentalsys.EPERM {
		t.Fatalf("symlink = %v, want EPERM", errno)
	}
	if errno := scratch.Link("a.txt", "c"); errno != experimentalsys.EPERM {
		t.Fatalf("link = %v, want EPERM", errno)
	}
	if _, errno := scratch.OpenFile("missing", experimentalsys.O_RDONLY, 0); errno != experimentalsys.ENOENT {
		t.Fatalf("open missing = %v, want ENOENT", errno)
	}
}

// Windows reads `\` as a separator and `C:` as a volume: a name holding
// either never reaches the host, whatever the system. On Unix it would
// only be an odd name; on Windows it would be an escape.
func TestScratchRefusesWindowsPaths(t *testing.T) {
	dir := t.TempDir()
	scratch := scratchFor(t, dir, 10)
	outside := filepath.Join(filepath.Dir(dir), "outside")
	for _, path := range []string{
		`..\..\..\Users\x\f`, `sub\..\..\f`, `C:\Users\x\f`, `C:f`, `\\host\share\f`, `a:b`,
	} {
		t.Run(path, func(t *testing.T) {
			if _, errno := scratch.OpenFile(path, experimentalsys.O_CREAT|experimentalsys.O_RDWR, 0o600); errno != experimentalsys.EPERM {
				t.Fatalf("open = %v, want EPERM", errno)
			}
			if _, errno := scratch.Stat(path); errno != experimentalsys.EPERM {
				t.Fatalf("stat = %v, want EPERM", errno)
			}
			if _, errno := scratch.Lstat(path); errno != experimentalsys.EPERM {
				t.Fatalf("lstat = %v, want EPERM", errno)
			}
			if errno := scratch.Mkdir(path, 0o700); errno != experimentalsys.EPERM {
				t.Fatalf("mkdir = %v, want EPERM", errno)
			}
			if errno := scratch.Rename("a", path); errno != experimentalsys.EPERM {
				t.Fatalf("rename to = %v, want EPERM", errno)
			}
			if errno := scratch.Rename(path, "a"); errno != experimentalsys.EPERM {
				t.Fatalf("rename from = %v, want EPERM", errno)
			}
			if errno := scratch.Unlink(path); errno != experimentalsys.EPERM {
				t.Fatalf("unlink = %v, want EPERM", errno)
			}
			if errno := scratch.Rmdir(path); errno != experimentalsys.EPERM {
				t.Fatalf("rmdir = %v, want EPERM", errno)
			}
			if errno := scratch.Chmod(path, 0o600); errno != experimentalsys.EPERM {
				t.Fatalf("chmod = %v, want EPERM", errno)
			}
			if errno := scratch.Utimens(path, 0, 0); errno != experimentalsys.EPERM {
				t.Fatalf("utimens = %v, want EPERM", errno)
			}
			if _, errno := scratch.Readlink(path); errno != experimentalsys.EPERM {
				t.Fatalf("readlink = %v, want EPERM", errno)
			}
		})
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatalf("%s exists: %v", outside, err)
	}
}

// The root refuses a name climbing out by itself, should wazero ever pass
// one.
func TestScratchRootRefusesClimbingOut(t *testing.T) {
	dir := t.TempDir()
	scratch := scratchFor(t, dir, 10)
	if _, errno := scratch.OpenFile("../escaped", experimentalsys.O_CREAT|experimentalsys.O_RDWR, 0o600); errno == 0 {
		t.Fatal("opened ../escaped")
	}
	if errno := scratch.Mkdir("../escaped", 0o700); errno == 0 {
		t.Fatal("made ../escaped")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escaped")); !os.IsNotExist(err) {
		t.Fatalf("../escaped exists: %v", err)
	}
}

func TestScratchCapsOpenFiles(t *testing.T) {
	scratch := scratchFor(t, t.TempDir(), 10)
	files := make([]experimentalsys.File, 0, scratchMaxOpen)
	for i := range scratchMaxOpen {
		files = append(files, create(t, scratch, "f"+strconv.Itoa(i)))
	}
	if _, errno := scratch.OpenFile("f0", experimentalsys.O_RDONLY, 0); errno != experimentalsys.EIO {
		t.Fatalf("open past the cap = %v, want EIO", errno)
	}
	if errno := files[0].Close(); errno != 0 {
		t.Fatal(errno)
	}
	if errno := files[0].Close(); errno != 0 {
		t.Fatal(errno)
	}
	f, errno := scratch.OpenFile("f0", experimentalsys.O_RDONLY, 0)
	if errno != 0 {
		t.Fatalf("open after a close = %v", errno)
	}
	defer f.Close()
	if _, errno := scratch.OpenFile("f1", experimentalsys.O_RDONLY, 0); errno != experimentalsys.EIO {
		t.Fatalf("a file closed twice freed two places: open = %v, want EIO", errno)
	}
}

func TestScratchCapsEntries(t *testing.T) {
	scratch := scratchFor(t, t.TempDir(), 10)
	for i := range scratchMaxEntries {
		if errno := scratch.Mkdir("d"+strconv.Itoa(i), 0o700); errno != 0 {
			t.Fatalf("mkdir %d: %v", i, errno)
		}
	}
	if errno := scratch.Mkdir("more", 0o700); errno != experimentalsys.EIO {
		t.Fatalf("mkdir past the cap = %v, want EIO", errno)
	}
	if _, errno := scratch.OpenFile("more", experimentalsys.O_CREAT|experimentalsys.O_RDWR, 0o600); errno != experimentalsys.EIO {
		t.Fatalf("create past the cap = %v, want EIO", errno)
	}
	if errno := scratch.Rmdir("d0"); errno != 0 {
		t.Fatal(errno)
	}
	create(t, scratch, "more")
}

func TestScratchRemovesWhatItIsAskedTo(t *testing.T) {
	scratch := scratchFor(t, t.TempDir(), 10)
	if errno := scratch.Mkdir("d", 0o700); errno != 0 {
		t.Fatal(errno)
	}
	f := create(t, scratch, "d/f")
	if _, errno := f.Write([]byte("x")); errno != 0 {
		t.Fatal(errno)
	}
	if errno := scratch.Unlink("d"); errno != experimentalsys.EISDIR {
		t.Fatalf("unlink a folder = %v, want EISDIR", errno)
	}
	if errno := scratch.Rmdir("d/f"); errno != experimentalsys.ENOTDIR {
		t.Fatalf("rmdir a file = %v, want ENOTDIR", errno)
	}
	if errno := scratch.Rename("d/f", "g"); errno != 0 {
		t.Fatalf("rename = %v", errno)
	}
	if errno := scratch.Unlink("g"); errno != 0 {
		t.Fatalf("unlink = %v", errno)
	}
	if errno := scratch.Rmdir("d"); errno != 0 {
		t.Fatalf("rmdir = %v", errno)
	}
	if got := scratch.entries.Load(); got != 0 {
		t.Fatalf("entries = %d, want 0", got)
	}
}
