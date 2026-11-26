package git_test

import (
	"crypto/sha1" //nolint:gosec // the checksum git writes, not a security hash
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
)

// ixEntry is an entry the test index writer lays out: a name, a mode (a
// regular file when 0) and extended flags (none when 0).
type ixEntry struct {
	name   string
	mode   uint32
	flags2 uint16
	oid    []byte // the blob's hash, zeros when nil
}

func be32(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }

// varint is git's offset varint (varint.c encode_varint).
func varint(v uint64) []byte {
	b := []byte{byte(v & 127)}
	for v >>= 7; v != 0; v >>= 7 {
		v--
		b = append([]byte{128 | byte(v&127)}, b...)
	}
	return b
}

// indexFile lays out an index as git writes one: the header, the entries
// (padded in versions 2 and 3, prefix compressed in version 4), the
// extensions and the checksum.
func indexFile(version uint32, hashSize int, entries []ixEntry, exts ...[]byte) []byte {
	out := append([]byte("DIRC"), be32(version)...)
	out = append(out, be32(uint32(len(entries)))...) //nolint:gosec // a test's few entries
	prev := ""
	for _, e := range entries {
		mode := e.mode
		if mode == 0 {
			mode = 0o100644
		}
		start := len(out)
		out = append(out, make([]byte, 24)...)
		out = append(out, be32(mode)...)
		out = append(out, make([]byte, 12)...)
		oid := make([]byte, hashSize)
		copy(oid, e.oid)
		out = append(out, oid...)
		flags := uint16(min(len(e.name), 0xfff)) //nolint:gosec // bounded
		if e.flags2 != 0 {
			flags |= 0x4000
		}
		out = binary.BigEndian.AppendUint16(out, flags)
		if e.flags2 != 0 {
			out = binary.BigEndian.AppendUint16(out, e.flags2)
		}
		if version == 4 {
			common := 0
			for common < len(prev) && common < len(e.name) && prev[common] == e.name[common] {
				common++
			}
			out = append(out, varint(uint64(len(prev)-common))...)
			out = append(append(out, e.name[common:]...), 0)
		} else {
			out = append(out, e.name...)
			size := (len(out) - start + 8) &^ 7
			out = append(out, make([]byte, size-(len(out)-start))...)
		}
		prev = e.name
	}
	for _, x := range exts {
		out = append(out, x...)
	}
	sum := sha1.Sum(out) //nolint:gosec // git's checksum
	trailer := make([]byte, hashSize)
	copy(trailer, sum[:])
	return append(out, trailer...)
}

func extension(sig string, body []byte) []byte {
	return append(append([]byte(sig), be32(uint32(len(body)))...), body...) //nolint:gosec // small
}

func files(names ...string) []ixEntry {
	out := make([]ixEntry, 0, len(names))
	for _, n := range names {
		out = append(out, ixEntry{name: n})
	}
	return out
}

// writeIndex writes the index of w's repository.
func (w *world) writeIndex(t *testing.T, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(w.repo, ".git", "index"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// refusedIndex checks that every class refuses the repository with
// git.unsafe_index naming path, and that git never ran.
func (w *world) refusedIndex(t *testing.T, path string) {
	t.Helper()
	for class, argv := range map[cli.Effect][]string{
		cli.Read: {"diff"}, cli.Write: {"checkout", "notes"}, cli.Destructive: {"checkout", "--", "."},
	} {
		_, err := w.prepare(t, class, argv...)
		wantCode(t, err, errcode.GitUnsafeIndex)
		if path != "" && param(err, "path") != path {
			t.Errorf("%q: path %q, want %q", argv, param(err, "path"), path)
		}
	}
	w.got.Path = ""
	raw, _ := json.Marshal(map[string]any{"args": []string{"diff"}, "cwd": w.repo})
	if _, err := w.tool(t, cli.Read).Run(t.Context(), raw); err == nil || w.got.Path != "" {
		t.Errorf("git ran on an unsafe index: %v", err)
	}
}

// rawV4 is a version 4 index holding "abc", then an entry whose name part
// (the varint and what follows) is tail.
func rawV4(tail ...byte) []byte {
	data := indexFile(4, 20, files("abc"))
	data = append(data[:len(data)-20:len(data)-20], make([]byte, 62)...)
	data = append(data, tail...)
	binary.BigEndian.PutUint32(data[8:], 2)
	return append(data, make([]byte, 20)...)
}

func TestAnIndexInEveryVersionPasses(t *testing.T) {
	long := strings.Repeat("d/", 2100) + "f"
	names := files(".github/workflows/ci.yml", ".gitignore", "README.md", "docs/a.md", "docs/ab.md", "git~1x", "notes/.git-keep", long)
	for name, data := range map[string][]byte{
		"v2":                   indexFile(2, 20, names),
		"v3 extended flags":    indexFile(3, 20, append(names, ixEntry{name: "new.txt", flags2: 0x2000}, ixEntry{name: "sparse/x", flags2: 0x4000})),
		"v4 prefix compressed": indexFile(4, 20, names),
		"v4 extended flags":    indexFile(4, 20, append(names, ixEntry{name: "z", flags2: 0x6000})),
		"extensions":           indexFile(2, 20, names, extension("TREE", []byte("x")), extension("ZZZZ", nil), extension("sdir", nil)),
		"a sparse directory":   indexFile(2, 20, []ixEntry{{name: "sparse/", mode: 0o040000}}),
		"empty":                indexFile(2, 20, nil),
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.writeIndex(t, data)
			for _, class := range []cli.Effect{cli.Read, cli.Write} {
				argv := []string{"status"}
				if class == cli.Write {
					argv = []string{"add", "README.md"}
				}
				if _, err := w.prepare(t, class, argv...); err != nil {
					t.Errorf("%s: %v", class, err)
				}
			}
		})
	}
}

func TestASHA256IndexPasses(t *testing.T) {
	w := newWorld(t)
	write(t, filepath.Join(w.repo, ".git", "config"), baseConfig+"[extensions]\n\tobjectFormat = sha256\n")
	w.writeIndex(t, indexFile(2, 32, files("a", "b/c")))
	if _, err := w.prepare(t, cli.Read, "status"); err != nil {
		t.Fatal(err)
	}
	w.writeIndex(t, indexFile(2, 32, files("a", "../b")))
	w.refusedIndex(t, "../b")
	// Read with SHA-1's sizes, the same bytes do not parse: refused.
	write(t, filepath.Join(w.repo, ".git", "config"), baseConfig)
	w.writeIndex(t, indexFile(2, 32, files("abcdefghijklmnopqrst", "b")))
	w.refusedIndex(t, "")
}

// Each family of paths git's verify_path refuses, or that would leave the
// work tree on some file system, in each version of the index.
func TestAnIndexPathOutsideTheWorkTreeIsRefused(t *testing.T) {
	for name, e := range map[string]ixEntry{
		"parent":                   {name: "../../outside/secret.txt"},
		"parent deeper":            {name: "notes/../../../outside/x.sh"},
		"parent last":              {name: "notes/.."},
		"dot":                      {name: "./README.md"},
		"dot inside":               {name: "a/./b"},
		"absolute":                 {name: "/etc/passwd"},
		"empty component":          {name: "a//b"},
		"trailing slash":           {name: "a/"},
		"git folder":               {name: ".git/hooks/pre-commit"},
		"git folder deeper":        {name: "a/.git/config"},
		"git folder case folded":   {name: ".GiT/hooks/pre-commit"},
		"git folder HFS ZWNJ":      {name: ".g\u200cit/hooks/pre-commit"},
		"git folder HFS BOM":       {name: "\ufeff.git/config"},
		"git folder HFS RLO":       {name: ".git\u202e/config"},
		"git folder NTFS short":    {name: "GIT~1/config"},
		"git folder NTFS dots":     {name: ".git../config"},
		"git folder NTFS spaces":   {name: ".git  /config"},
		"git folder NTFS stream":   {name: ".git::$INDEX_ALLOCATION/config"},
		"git folder NTFS mixed":    {name: ".g\u200dit. :x/config"},
		"backslash":                {name: `a\..\..\x`},
		"drive":                    {name: "C:x"},
		"drive lowercase":          {name: "c:/x"},
		"link named .gitmodules":   {name: ".gitmodules", mode: 0o120000},
		"link NTFS short name":     {name: "sub/gitmod~1", mode: 0o120000},
		"link HFS .gitattributes":  {name: ".git\u200cattributes", mode: 0o120000},
		"link named .mailmap":      {name: ".mailmap", mode: 0o120000},
		"directory without slash":  {name: "sparse", mode: 0o040000},
		"directory with parent":    {name: "../sparse/", mode: 0o040000},
		"git folder in a sparse d": {name: ".git/", mode: 0o040000},
	} {
		for _, version := range []uint32{2, 3, 4} {
			t.Run(name+" v"+string(rune('0'+version)), func(t *testing.T) {
				w := newWorld(t)
				w.writeIndex(t, indexFile(version, 20, append(files("README.md"), e)))
				w.refusedIndex(t, e.name)
			})
		}
	}
}

func TestAnIndexPathWithANULIsRefused(t *testing.T) {
	w := newWorld(t)
	w.writeIndex(t, indexFile(2, 20, files("ok\x00/../../x")))
	w.refusedIndex(t, "")
}

func TestAnEmptyPathIsRefusedOutsideASplitIndex(t *testing.T) {
	w := newWorld(t)
	w.writeIndex(t, indexFile(2, 20, files("")))
	w.refusedIndex(t, filepath.Join(w.repo, ".git", "index"))
}

// An index Kleia cannot read as git does is refused, not passed.
func TestAnIndexThatDoesNotParseIsRefused(t *testing.T) {
	good := indexFile(2, 20, files("a"))
	patch := func(data []byte, at int, b ...byte) []byte {
		out := slices.Clone(data)
		copy(out[at:], b)
		return out
	}
	for name, data := range map[string][]byte{
		"empty file":                 {},
		"a signature":                patch(good, 0, 'D', 'I', 'R', 'X'),
		"version 1":                  patch(good, 4, 0, 0, 0, 1),
		"version 5":                  patch(good, 4, 0, 0, 0, 5),
		"more entries than written":  patch(good, 8, 0, 0, 0, 2),
		"over a million entries":     patch(good, 8, 0, 0x0f, 0x42, 0x41),
		"unknown extended flags":     indexFile(3, 20, []ixEntry{{name: "a", flags2: 0x0001}}),
		"a long name without end":    append(append(indexFile(2, 20, nil)[:8], 0, 0, 0, 1), append(make([]byte, 60), append([]byte{0x0f, 0xff}, strings.Repeat("a", 5000)...)...)...),
		"v4 strips more than it has": rawV4(4, 'z', 0),
		"v4 varint overflows":        rawV4(0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x7f, 'z', 0),
		"v4 varint without end":      rawV4(0xff),
		"v4 name without end":        rawV4(0, 'z', 'z'),
		"unknown required extension": indexFile(2, 20, files("a"), extension("abcd", nil)),
		"an extension past the end":  append(indexFile(2, 20, files("a"))[:12+64], append([]byte("TREE"), append(be32(1000), make([]byte, 40)...)...)...),
		"two links":                  indexFile(2, 20, files("a"), extension("link", make([]byte, 20)), extension("link", make([]byte, 20))),
		"a short link":               indexFile(2, 20, files("a"), extension("link", make([]byte, 5))),
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.writeIndex(t, data)
			w.refusedIndex(t, filepath.Join(w.repo, ".git", "index"))
		})
	}
}

func TestAnIndexOverItsCapIsRefused(t *testing.T) {
	w := newWorld(t)
	w.writeIndex(t, indexFile(2, 20, files("a")))
	if err := os.Truncate(filepath.Join(w.repo, ".git", "index"), 64<<20+1); err != nil {
		t.Fatal(err)
	}
	w.refusedIndex(t, filepath.Join(w.repo, ".git", "index"))
}

// A split index builds on <gitdir>/sharedindex.<hash>: checked the same
// way, and an entry of the split index may leave its name to it.
func TestASplitIndexChecksItsSharedIndex(t *testing.T) {
	shared := func(w *world, names ...string) []byte {
		data := indexFile(2, 20, files(names...))
		sum := data[len(data)-20:]
		write(t, filepath.Join(w.repo, ".git", "sharedindex."+hex.EncodeToString(sum)), string(data))
		return extension("link", append(slices.Clone(sum), make([]byte, 16)...))
	}
	t.Run("safe", func(t *testing.T) {
		w := newWorld(t)
		w.writeIndex(t, indexFile(4, 20, files("", "new"), shared(w, "a", "b/c")))
		if _, err := w.prepare(t, cli.Read, "diff"); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("an unsafe shared entry", func(t *testing.T) {
		w := newWorld(t)
		w.writeIndex(t, indexFile(2, 20, files("new"), shared(w, "a", ".git/hooks/post-checkout")))
		w.refusedIndex(t, ".git/hooks/post-checkout")
	})
	t.Run("an unsafe entry of the split index", func(t *testing.T) {
		w := newWorld(t)
		w.writeIndex(t, indexFile(2, 20, files("../x"), shared(w, "a")))
		w.refusedIndex(t, "../x")
	})
	t.Run("a missing shared index", func(t *testing.T) {
		w := newWorld(t)
		link := extension("link", append(make([]byte, 19), 1))
		w.writeIndex(t, indexFile(2, 20, files("a"), link))
		w.refusedIndex(t, filepath.Join(w.repo, ".git", "sharedindex."+strings.Repeat("0", 38)+"01"))
	})
	t.Run("a shared index that is a folder", func(t *testing.T) {
		w := newWorld(t)
		link := extension("link", append(make([]byte, 19), 1))
		if err := os.MkdirAll(filepath.Join(w.repo, ".git", "sharedindex."+strings.Repeat("0", 38)+"01"), 0o700); err != nil {
			t.Fatal(err)
		}
		w.writeIndex(t, indexFile(2, 20, files("a"), link))
		w.refusedIndex(t, "")
	})
	t.Run("a shared index that splits again", func(t *testing.T) {
		w := newWorld(t)
		inner := shared(w, "a")
		data := indexFile(2, 20, files("b"), inner)
		sum := data[len(data)-20:]
		write(t, filepath.Join(w.repo, ".git", "sharedindex."+hex.EncodeToString(sum)), string(data))
		w.writeIndex(t, indexFile(2, 20, files("c"), extension("link", append(slices.Clone(sum), make([]byte, 16)...))))
		w.refusedIndex(t, filepath.Join(w.repo, ".git", "sharedindex."+hex.EncodeToString(sum)))
	})
	t.Run("a null base is no shared index", func(t *testing.T) {
		w := newWorld(t)
		w.writeIndex(t, indexFile(2, 20, files("a"), extension("link", make([]byte, 20))))
		if _, err := w.prepare(t, cli.Read, "diff"); err != nil {
			t.Fatal(err)
		}
	})
}
