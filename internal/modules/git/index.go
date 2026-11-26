package git

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
)

// maxIndex is the largest index file Refine reads, and maxIndexEntries the
// most entries it holds; a larger one is refused.
const (
	maxIndex        = 64 << 20
	maxIndexEntries = 1_000_000
)

// errIndex is an index Kleia does not read as git does: refused.
var errIndex = errors.New("git: the index does not parse")

// index refuses a repository whose index (<gitdir>/index, and the shared
// index a split index names) holds a path git could read or write outside
// the work tree, or in its git folder: git trusts the names of the index.
// diff reads the file an entry names, checkout writes it. No index is fine.
func (r *repository) index(cfg config) error {
	hashSize := 20
	if cfg.objectFormat() == "sha256" {
		hashSize = 32
	}
	path := filepath.Join(r.gitdir, "index")
	data, err := readFile(path, maxIndex)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return unsafeIndex(path)
	}
	idx, err := parseIndex(data, hashSize)
	if err != nil {
		return unsafeIndex(path)
	}
	if bad, ok := idx.unsafePath(); ok {
		return unsafeIndex(bad)
	}
	if idx.shared == "" {
		if idx.stripped {
			return unsafeIndex(path)
		}
		return nil
	}
	path = filepath.Join(r.gitdir, "sharedindex."+idx.shared)
	if data, err = readFile(path, maxIndex); err != nil {
		return unsafeIndex(path)
	}
	shared, err := parseIndex(data, hashSize)
	if err != nil || shared.shared != "" || shared.stripped || len(shared.entries) > maxIndexEntries-len(idx.entries) {
		return unsafeIndex(path)
	}
	if bad, ok := shared.unsafePath(); ok {
		return unsafeIndex(bad)
	}
	return nil
}

// objectFormat is the repository's hash ("sha1" unless it says otherwise).
func (c config) objectFormat() string {
	format := "sha1"
	for _, e := range c {
		if !e.sub && strings.EqualFold(e.section, "extensions") && strings.EqualFold(e.name, "objectformat") {
			format = e.value
		}
	}
	return format
}

func unsafeIndex(path string) error {
	return cli.Refuse(fmt.Sprintf("the repository's index names %s, a path outside its work tree or in its git folder, or does not read: git does not run on it", path),
		errcode.GitUnsafeIndex, "path", path)
}

// indexEntry is an entry of an index: its path and its mode.
type indexEntry struct {
	name string
	mode uint32
}

// parsedIndex is what Refine reads of an index: its entries, the shared
// index it builds on (the hex name of a split index's base, "" for none),
// and whether an entry has no name (one a split index takes from its
// base).
type parsedIndex struct {
	entries  []indexEntry
	shared   string
	stripped bool
	linked   bool // a link extension was read
}

// parseIndex reads an index as git's read-cache.c does: versions 2, 3 and
// 4 (path prefix compression), the extended flags, and the extensions. The
// trailing checksum is git's to check.
func parseIndex(data []byte, hashSize int) (*parsedIndex, error) {
	if len(data) < 12+hashSize || string(data[:4]) != "DIRC" {
		return nil, errIndex
	}
	version := binary.BigEndian.Uint32(data[4:])
	count := binary.BigEndian.Uint32(data[8:])
	if version < 2 || version > 4 || count > maxIndexEntries {
		return nil, errIndex
	}
	end := len(data) - hashSize
	idx := &parsedIndex{entries: make([]indexEntry, 0, min(int(count), end/(42+hashSize)))}
	off, prev := 12, ""
	for range count {
		e, size, err := readEntry(data[off:end], version, hashSize, prev)
		if err != nil {
			return nil, err
		}
		idx.stripped = idx.stripped || e.name == ""
		idx.entries = append(idx.entries, e)
		prev, off = e.name, off+size
	}
	return idx, idx.extensions(data[off:end], hashSize)
}

// Entry flags (read-cache.c): the length of the name, the extended flag,
// and the extended flags git understands (intent to add, skip worktree).
const (
	nameMask      = 0x0fff
	extendedFlag  = 0x4000
	extendedKnown = 0x6000
	entryFixed    = 40 // ctime, mtime, dev, ino, mode, uid, gid, size
	modeType      = 0o170000
	modeDir       = 0o040000
	modeLink      = 0o120000
)

// readEntry reads the entry at the start of data, and its size on disk.
func readEntry(data []byte, version uint32, hashSize int, prev string) (indexEntry, int, error) {
	at := entryFixed + hashSize + 2
	if len(data) < at {
		return indexEntry{}, 0, errIndex
	}
	e := indexEntry{mode: binary.BigEndian.Uint32(data[24:])}
	flags := binary.BigEndian.Uint16(data[at-2:])
	if flags&extendedFlag != 0 {
		if len(data) < at+2 || binary.BigEndian.Uint16(data[at:])&^extendedKnown != 0 {
			return indexEntry{}, 0, errIndex
		}
		at += 2
	}
	if version == 4 {
		strip, n := uvarint(data[at:])
		if n == 0 || strip > uint64(len(prev)) {
			return indexEntry{}, 0, errIndex
		}
		at += n
		suffix := bytes.IndexByte(data[at:], 0)
		if suffix < 0 {
			return indexEntry{}, 0, errIndex
		}
		e.name = prev[:len(prev)-int(strip)] + string(data[at:at+suffix]) //nolint:gosec // strip <= len(prev), checked above
		return e, at + suffix + 1, nil
	}
	length := int(flags & nameMask)
	if length == nameMask {
		length = bytes.IndexByte(data[at:], 0)
	}
	size := (at + length + 8) &^ 7
	if length < 0 || size > len(data) || bytes.IndexByte(data[at:at+length], 0) >= 0 {
		return indexEntry{}, 0, errIndex
	}
	e.name = string(data[at : at+length])
	return e, size, nil
}

// uvarint reads git's offset varint (varint.c), and how many bytes it
// took; 0 for one that does not read or overflows.
func uvarint(data []byte) (uint64, int) {
	var v uint64
	for i, c := range data {
		if i > 0 {
			v++
			if v >= 1<<56 {
				return 0, 0
			}
			v <<= 7
		}
		v += uint64(c & 0x7f)
		if c&0x80 == 0 {
			return v, i + 1
		}
	}
	return 0, 0
}

// extensions reads the extensions after the entries, as git does: a
// signature and a size each, an unknown one git skips only when it starts
// with an uppercase letter. link (a split index) names the shared index.
func (idx *parsedIndex) extensions(data []byte, hashSize int) error {
	for len(data) >= 8 {
		sig, size := string(data[:4]), binary.BigEndian.Uint32(data[4:])
		if uint64(size) > uint64(len(data)-8) { //nolint:gosec // len(data) >= 8 in the loop
			return errIndex
		}
		body := data[8 : 8+size]
		data = data[8+size:]
		switch {
		case sig == "link":
			if len(body) < hashSize || idx.linked {
				return errIndex
			}
			idx.linked = true
			if base := body[:hashSize]; !bytes.Equal(base, make([]byte, hashSize)) {
				idx.shared = hex.EncodeToString(base)
			}
		case sig == "sdir":
		case sig[0] < 'A' || sig[0] > 'Z':
			return errIndex
		}
	}
	return nil
}

// unsafePath is the first entry whose path git's verify_path would refuse,
// or that could leave the work tree or reach its git folder.
func (idx *parsedIndex) unsafePath() (string, bool) {
	for _, e := range idx.entries {
		if e.name != "" && !safeIndexPath(e.name, e.mode) {
			return e.name, true
		}
	}
	return "", false
}

// safeIndexPath tells whether an index path stays in the work tree and
// out of its git folder, whatever the file system: relative, no empty,
// "." or ".." component, none that a file system reads as .git (case
// folded, HFS+ ignoring some code points, NTFS short names, trailing dots
// and spaces, alternate streams), no backslash, drive prefix or NUL. A
// directory of a sparse index ends with "/"; a symbolic link may not be
// named as git's own files (.gitmodules…).
func safeIndexPath(name string, mode uint32) bool {
	if mode&modeType == modeDir {
		var ok bool
		if name, ok = strings.CutSuffix(name, "/"); !ok {
			return false
		}
	}
	if name == "" || strings.ContainsAny(name, "\\\x00") || len(name) > 1 && name[1] == ':' && isAlpha(name[0]) {
		return false
	}
	parts := strings.Split(name, "/")
	for _, c := range parts {
		if c == "" || c == "." || c == ".." || dotGit(c) {
			return false
		}
	}
	return mode&modeType != modeLink || !gitFile(parts[len(parts)-1])
}

// dotGit tells whether a file system could read a path component as .git:
// case folded, without the code points HFS+ ignores (is_hfs_dotgit), or
// as NTFS does (is_ntfs_dotgit): "git~1", trailing dots and spaces, and
// what follows a colon (an alternate stream).
func dotGit(c string) bool {
	f := ntfsFold(hfsFold(c))
	return f == ".git" || f == "git~1" || ntfsFold(c) == ".git" || ntfsFold(c) == "git~1"
}

// ntfsFold is a path component as NTFS names the file: before a colon (an
// alternate stream), without trailing dots and spaces, folded.
func ntfsFold(c string) string {
	if at := strings.IndexByte(c, ':'); at >= 0 {
		c = c[:at]
	}
	return strings.ToLower(strings.TrimRight(c, ". "))
}

// gitFile tells whether a symbolic link's name could be one of git's own
// files (.gitmodules, .gitattributes, .gitignore, .mailmap) or an NTFS
// short name of one (gitmod~1, gi7eba~1…): git refuses those links. Kleia
// refuses any name starting with ".git" or ".mailmap", and any short name
// (at most six characters, "~", a digit), which covers them.
func gitFile(c string) bool {
	f := ntfsFold(hfsFold(c))
	tilde := strings.IndexByte(f, '~')
	return strings.HasPrefix(f, ".git") || strings.HasPrefix(f, ".mailmap") ||
		tilde >= 1 && tilde <= 6 && tilde+1 < len(f) && f[tilde+1] >= '1' && f[tilde+1] <= '9'
}

// hfsFold is a path component as HFS+ compares it: without the code points
// it ignores, ASCII folded to lowercase.
func hfsFold(c string) string {
	var b strings.Builder
	for _, r := range c {
		switch {
		case r >= 0x200c && r <= 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x206a && r <= 0x206f, r == 0xfeff:
			continue
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + 'a' - 'A')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
