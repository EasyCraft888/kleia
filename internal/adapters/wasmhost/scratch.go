package wasmhost

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	experimentalsys "github.com/tetratelabs/wazero/experimental/sys"
	"github.com/tetratelabs/wazero/sys"
)

const (
	// scratchMaxOpen caps the files a script holds open in its /tmp at
	// once.
	scratchMaxOpen = 256
	// scratchMaxEntries caps the files and folders a script keeps in its
	// /tmp at once.
	scratchMaxEntries = 10_000
)

// scratchFS is the private /tmp of a Python run, over a fresh folder of the
// computer opened as an os.Root: every host call resolves its name inside
// that folder and fails on one that would leave it, whatever the separator
// or volume syntax of the system. wazero's own DirFS is not used: it joins
// the guest's name to the folder as a string, and on Windows a `\` or a
// drive letter in that name reaches outside.
//
// On top of the root, scratchFS refuses:
//   - a name holding `\` or `:`, which no POSIX guest needs and which only
//     Windows would read as a separator or a volume (defence in depth);
//   - a symbolic link, whose target the host would follow out of the
//     folder; a hard link, for the same reason;
//   - writing past limit bytes in all, a gap left by a write past the end
//     of a file counting as written, so that a script cannot fill the disk;
//   - more than scratchMaxOpen files open and scratchMaxEntries entries.
//
// wazero has no EMFILE nor ENOSPC: a cap reached is EIO.
type scratchFS struct {
	experimentalsys.UnimplementedFS
	root    *os.Root
	room    atomic.Int64
	open    atomic.Int64
	entries atomic.Int64
}

func newScratchFS(dir string, limit int64) (*scratchFS, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("wasmhost: python: scratch: %w", err)
	}
	s := &scratchFS{root: root}
	s.room.Store(limit)
	return s, nil
}

// Close releases the folder.
func (s *scratchFS) Close() error {
	if err := s.root.Close(); err != nil {
		return fmt.Errorf("wasmhost: python: scratch: %w", err)
	}
	return nil
}

// name is the guest's path as a name inside the root.
func name(path string) (string, experimentalsys.Errno) {
	if strings.ContainsAny(path, `\:`) {
		return "", experimentalsys.EPERM
	}
	path = strings.TrimLeft(path, "/")
	if path == "" {
		return ".", 0
	}
	return path, 0
}

func names(from, to string) (string, string, experimentalsys.Errno) {
	f, errno := name(from)
	if errno != 0 {
		return "", "", errno
	}
	t, errno := name(to)
	return f, t, errno
}

// take reserves one unit of counter, up to limit.
func take(counter *atomic.Int64, limit int64) bool {
	if counter.Add(1) > limit {
		counter.Add(-1)
		return false
	}
	return true
}

func (s *scratchFS) exists(name string) bool {
	_, err := s.root.Lstat(name)
	return !errors.Is(err, fs.ErrNotExist)
}

// OpenFile implements experimentalsys.FS.
func (s *scratchFS) OpenFile(path string, flag experimentalsys.Oflag, perm fs.FileMode) (experimentalsys.File, experimentalsys.Errno) {
	n, errno := name(path)
	if errno != 0 {
		return nil, errno
	}
	if flag&experimentalsys.O_DIRECTORY != 0 && flag&(experimentalsys.O_WRONLY|experimentalsys.O_RDWR) != 0 {
		return nil, experimentalsys.EISDIR
	}
	if !take(&s.open, scratchMaxOpen) {
		return nil, experimentalsys.EIO
	}
	created := false
	if flag&experimentalsys.O_CREAT != 0 && !s.exists(n) {
		if !take(&s.entries, scratchMaxEntries) {
			s.open.Add(-1)
			return nil, experimentalsys.EIO
		}
		created = true
	}
	f, err := s.root.OpenFile(n, osFlag(flag), perm)
	if err != nil {
		s.open.Add(-1)
		if created {
			s.entries.Add(-1)
		}
		return nil, experimentalsys.UnwrapOSError(err)
	}
	file, errno := newScratchFile(s, n, flag, f)
	if errno != 0 {
		s.open.Add(-1)
		return nil, errno
	}
	if flag&experimentalsys.O_DIRECTORY != 0 {
		if dir, errno := file.IsDir(); errno != 0 || !dir {
			_ = file.Close()
			return nil, experimentalsys.ENOTDIR
		}
	}
	return file, 0
}

// osFlag is flag for os.OpenFile. O_NOFOLLOW needs nothing: no link can be
// made in the folder.
func osFlag(flag experimentalsys.Oflag) int {
	var f int
	switch flag & (experimentalsys.O_RDONLY | experimentalsys.O_RDWR | experimentalsys.O_WRONLY) {
	case experimentalsys.O_RDWR:
		f = os.O_RDWR
	case experimentalsys.O_WRONLY:
		f = os.O_WRONLY
	default:
		f = os.O_RDONLY
	}
	for sysFlag, osFlag := range map[experimentalsys.Oflag]int{
		experimentalsys.O_APPEND: os.O_APPEND, experimentalsys.O_CREAT: os.O_CREATE,
		experimentalsys.O_EXCL: os.O_EXCL, experimentalsys.O_TRUNC: os.O_TRUNC,
		experimentalsys.O_SYNC: os.O_SYNC,
	} {
		if flag&sysFlag != 0 {
			f |= osFlag
		}
	}
	return f
}

// Lstat implements experimentalsys.FS.
func (s *scratchFS) Lstat(path string) (sys.Stat_t, experimentalsys.Errno) {
	n, errno := name(path)
	if errno != 0 {
		return sys.Stat_t{}, errno
	}
	fi, err := s.root.Lstat(n)
	if err != nil {
		return sys.Stat_t{}, experimentalsys.UnwrapOSError(err)
	}
	return sys.NewStat_t(fi), 0
}

// Stat implements experimentalsys.FS.
func (s *scratchFS) Stat(path string) (sys.Stat_t, experimentalsys.Errno) {
	n, errno := name(path)
	if errno != 0 {
		return sys.Stat_t{}, errno
	}
	fi, err := s.root.Stat(n)
	if err != nil {
		return sys.Stat_t{}, experimentalsys.UnwrapOSError(err)
	}
	return sys.NewStat_t(fi), 0
}

// Mkdir implements experimentalsys.FS.
func (s *scratchFS) Mkdir(path string, perm fs.FileMode) experimentalsys.Errno {
	n, errno := name(path)
	if errno != 0 {
		return errno
	}
	if !take(&s.entries, scratchMaxEntries) {
		return experimentalsys.EIO
	}
	errno = experimentalsys.UnwrapOSError(s.root.Mkdir(n, perm))
	if errno != 0 {
		s.entries.Add(-1)
	}
	if errno == experimentalsys.ENOTDIR {
		return experimentalsys.ENOENT
	}
	return errno
}

// Chmod implements experimentalsys.FS.
func (s *scratchFS) Chmod(path string, perm fs.FileMode) experimentalsys.Errno {
	n, errno := name(path)
	if errno != 0 {
		return errno
	}
	return experimentalsys.UnwrapOSError(s.root.Chmod(n, perm))
}

// Rename implements experimentalsys.FS: an entry it replaces is one less.
func (s *scratchFS) Rename(from, to string) experimentalsys.Errno {
	f, t, errno := names(from, to)
	if errno != 0 {
		return errno
	}
	replaced := s.exists(t)
	if errno := experimentalsys.UnwrapOSError(s.root.Rename(f, t)); errno != 0 {
		return errno
	}
	if replaced {
		s.entries.Add(-1)
	}
	return 0
}

// Rmdir implements experimentalsys.FS.
func (s *scratchFS) Rmdir(path string) experimentalsys.Errno {
	return s.remove(path, true)
}

// Unlink implements experimentalsys.FS.
func (s *scratchFS) Unlink(path string) experimentalsys.Errno {
	return s.remove(path, false)
}

// remove removes a folder (dir) or anything else: os.Root.Remove takes
// both, the guest asks for one.
func (s *scratchFS) remove(path string, dir bool) experimentalsys.Errno {
	n, errno := name(path)
	if errno != 0 {
		return errno
	}
	fi, err := s.root.Lstat(n)
	if err != nil {
		return experimentalsys.UnwrapOSError(err)
	}
	switch {
	case dir && !fi.IsDir():
		return experimentalsys.ENOTDIR
	case !dir && fi.IsDir():
		return experimentalsys.EISDIR
	}
	if errno := experimentalsys.UnwrapOSError(s.root.Remove(n)); errno != 0 {
		return errno
	}
	s.entries.Add(-1)
	return 0
}

// Link implements experimentalsys.FS: never.
func (s *scratchFS) Link(_, _ string) experimentalsys.Errno { return experimentalsys.EPERM }

// Symlink implements experimentalsys.FS: never.
func (s *scratchFS) Symlink(_, _ string) experimentalsys.Errno { return experimentalsys.EPERM }

// Readlink implements experimentalsys.FS: no link can be made, but the
// guest may ask.
func (s *scratchFS) Readlink(path string) (string, experimentalsys.Errno) {
	n, errno := name(path)
	if errno != 0 {
		return "", errno
	}
	target, err := s.root.Readlink(n)
	if err != nil {
		return "", experimentalsys.UnwrapOSError(err)
	}
	return filepath.ToSlash(target), 0
}

// Utimens implements experimentalsys.FS.
func (s *scratchFS) Utimens(path string, atim, mtim int64) experimentalsys.Errno {
	n, errno := name(path)
	if errno != 0 {
		return errno
	}
	return s.chtimes(n, atim, mtim)
}

func (s *scratchFS) chtimes(name string, atim, mtim int64) experimentalsys.Errno {
	return experimentalsys.UnwrapOSError(s.root.Chtimes(name, utime(atim), utime(mtim)))
}
