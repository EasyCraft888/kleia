package wasmhost

import (
	"io"
	"io/fs"
	"os"
	"time"

	experimentalsys "github.com/tetratelabs/wazero/experimental/sys"
	"github.com/tetratelabs/wazero/experimental/sysfs"
)

// scratchFile is a file or folder of a scratchFS: an os.File opened
// through its root, served by wazero's own adapter of an fs.File (reads,
// seeks, folder listing and rewind, stat), with the writes counted against
// the room left: the bytes themselves, the gap a write past the end of the
// file leaves (that the host may fill with zeros), and the growth by
// truncation.
type scratchFile struct {
	experimentalsys.File
	fs   *scratchFS
	name string
	flag experimentalsys.Oflag
	// file is the os.File the adapter was given: a folder rewound gets a
	// new one, so file serves only what a folder cannot do.
	file   *os.File
	closed bool
}

// openedFS hands wazero's adapter the file already opened, then opens a
// folder again by name when the guest rewinds it.
type openedFS struct {
	root *os.Root
	file *os.File
}

// Open implements fs.FS.
func (o *openedFS) Open(name string) (fs.File, error) {
	if f := o.file; f != nil {
		o.file = nil
		return f, nil
	}
	return o.root.Open(name) //nolint:wrapcheck // wazero reads the errno off the bare *PathError
}

func newScratchFile(s *scratchFS, name string, flag experimentalsys.Oflag, file *os.File) (*scratchFile, experimentalsys.Errno) {
	adapted, errno := (&sysfs.AdaptFS{FS: &openedFS{root: s.root, file: file}}).OpenFile(name, flag, 0)
	if errno != 0 {
		_ = file.Close()
		return nil, errno
	}
	return &scratchFile{File: adapted, fs: s, name: name, flag: flag, file: file}, 0
}

// IsAppend implements experimentalsys.File.
func (f *scratchFile) IsAppend() bool { return f.flag&experimentalsys.O_APPEND != 0 }

// charge takes from the room the n bytes written at off, and the gap
// between the end of the file and off.
func (f *scratchFile) charge(n int, off int64) experimentalsys.Errno {
	st, errno := f.Stat()
	if errno != 0 {
		return errno
	}
	cost := int64(n) + max(off-st.Size, 0)
	if f.fs.room.Add(-cost) < 0 {
		f.fs.room.Add(cost)
		return experimentalsys.EIO
	}
	return 0
}

// Write implements experimentalsys.File: in append mode it writes at the
// end, otherwise at the offset, past the end after a seek.
func (f *scratchFile) Write(buf []byte) (int, experimentalsys.Errno) {
	if f.closed {
		return 0, experimentalsys.EBADF
	}
	if len(buf) == 0 {
		return 0, 0
	}
	var off int64
	if !f.IsAppend() {
		var errno experimentalsys.Errno
		if off, errno = f.Seek(0, io.SeekCurrent); errno != 0 {
			return 0, errno
		}
	}
	if errno := f.charge(len(buf), off); errno != 0 {
		return 0, errno
	}
	return f.File.Write(buf)
}

// Pwrite implements experimentalsys.File.
func (f *scratchFile) Pwrite(buf []byte, off int64) (int, experimentalsys.Errno) {
	if f.closed {
		return 0, experimentalsys.EBADF
	}
	if len(buf) == 0 {
		return 0, 0
	}
	if off < 0 {
		return 0, experimentalsys.EINVAL
	}
	if errno := f.charge(len(buf), off); errno != 0 {
		return 0, errno
	}
	return f.File.Pwrite(buf, off)
}

// notDir is the errno of a file call on a folder.
func (f *scratchFile) notDir() experimentalsys.Errno {
	if f.closed {
		return experimentalsys.EBADF
	}
	dir, errno := f.IsDir()
	if errno == 0 && dir {
		return experimentalsys.EISDIR
	}
	return errno
}

// Truncate implements experimentalsys.File.
func (f *scratchFile) Truncate(size int64) experimentalsys.Errno {
	if errno := f.notDir(); errno != 0 {
		return errno
	}
	if size < 0 {
		return experimentalsys.EINVAL
	}
	if errno := f.charge(0, size); errno != 0 {
		return errno
	}
	return experimentalsys.UnwrapOSError(f.file.Truncate(size))
}

// Sync implements experimentalsys.File: a folder has nothing to flush.
func (f *scratchFile) Sync() experimentalsys.Errno {
	if errno := f.notDir(); errno != 0 {
		if errno == experimentalsys.EISDIR {
			return 0
		}
		return errno
	}
	return experimentalsys.UnwrapOSError(f.file.Sync())
}

// Datasync implements experimentalsys.File.
func (f *scratchFile) Datasync() experimentalsys.Errno { return f.Sync() }

// Utimens implements experimentalsys.File, by name: os.File has no
// futimens.
func (f *scratchFile) Utimens(atim, mtim int64) experimentalsys.Errno {
	if f.closed {
		return experimentalsys.EBADF
	}
	return f.fs.chtimes(f.name, atim, mtim)
}

// Close implements experimentalsys.File.
func (f *scratchFile) Close() experimentalsys.Errno {
	if f.closed {
		return 0
	}
	f.closed = true
	f.fs.open.Add(-1)
	return f.File.Close()
}

// utime is a WASI time for os.Chtimes: UTIME_OMIT is the zero time, which
// leaves it as it is.
func utime(ns int64) time.Time {
	if ns == experimentalsys.UTIME_OMIT {
		return time.Time{}
	}
	return time.Unix(0, ns)
}
