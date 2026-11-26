package git

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/cli"
)

// maxAlternates is how deep git follows borrowed objects (alternates of
// alternates); deeper ones are refused.
const maxAlternates = 5

// maxFile is the largest repository file Refine reads (.git, commondir,
// alternates, config).
const maxFile = 1 << 20

// repository is a work tree and the git folders it uses, each resolved and
// checked by fsguard.
type repository struct {
	// root is the work tree's top folder.
	root string
	// gitdir is its git folder: root/.git, or the folder a .git file names.
	gitdir string
	// commondir is the repository it shares (a linked work tree's main
	// git folder); gitdir otherwise.
	commondir string
}

// find walks up from dir to the first .git, then confines the work tree
// (with access), the git folder, the shared repository and the borrowed
// objects (for reading: git writes its own folder) to the allowed folders.
// Each is checked before anything in it is read, and only regular files
// are read (readFile). That confines the folders git starts from, not
// every path git reaches from them: the files they hold can name others
// (the index does, see index), and Refine checks those too.
func find(guard *fsguard.Guard, dir string, access fsguard.Access) (*repository, error) {
	root, dotgit, err := discover(dir)
	if err != nil {
		return nil, err
	}
	r := &repository{}
	if r.root, err = confine(guard, root, access); err != nil {
		return nil, err
	}
	gitdir := dotgit
	if info, err := os.Stat(dotgit); err == nil && !info.IsDir() {
		if gitdir, err = readPointer(dotgit, "gitdir: ", filepath.Dir(dotgit)); err != nil {
			return nil, unreadable(dotgit, dir, err)
		}
	}
	if r.gitdir, err = confine(guard, gitdir, fsguard.Read); err != nil {
		return nil, err
	}
	if info, err := os.Stat(r.gitdir); err != nil || !info.IsDir() {
		return nil, notARepository(dir)
	}
	budget := maxEntries
	if err := noLinks(r.gitdir, "", &budget); err != nil {
		return nil, err
	}
	r.commondir = r.gitdir
	if common, err := readPointer(filepath.Join(r.gitdir, "commondir"), "", r.gitdir); err == nil {
		if r.commondir, err = confine(guard, common, fsguard.Read); err != nil {
			return nil, err
		}
		if err := noLinks(r.commondir, r.gitdir, &budget); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, unreadable(filepath.Join(r.gitdir, "commondir"), dir, err)
	}
	return r, confineAlternates(guard, filepath.Join(r.commondir, "objects"), 0, &budget)
}

// maxEntries is how many entries Refine walks in the git folders (and,
// for a write, in the work tree) before it gives up and refuses.
const maxEntries = 200_000

// errTooMany is a folder over the walk's budget.
var errTooMany = errors.New("git: the folder holds too many entries to check")

// noLinks walks a git folder without following links and refuses anything
// but folders and regular files in it: a symbolic link, a junction or
// another reparse point, which git would follow (objects, refs,
// packed-refs, index, HEAD, config…) out of the folder fsguard checked,
// for reading and for writing; a FIFO, a socket or a device, which reading
// would block on or reach another file. skip is a folder already walked ("" for none);
// budget counts the entries left.
func noLinks(root, skip string, budget *int) error {
	if root == skip {
		return nil
	}
	link := ""
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // a missing alternate, or an entry git just removed
		}
		if err != nil {
			return err
		}
		if *budget--; *budget < 0 {
			return errTooMany
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			link = path
			return filepath.SkipAll
		}
		if d.IsDir() && path == skip {
			return filepath.SkipDir
		}
		return nil
	})
	switch {
	case link != "":
		return outsideFolders(link, errors.New("a link or special file in the git folder"))
	case err != nil:
		return outsideFolders(root, err)
	}
	return nil
}

// nested refuses a work tree that holds another repository: a submodule
// (.gitmodules, <commondir>/modules) or an embedded repository (a .git
// below the root). git add and git commit -a look into it, and run what
// its own configuration (a filter, say) names, which Kleia never read. The
// walk does not follow links, and a work tree over the budget is refused
// too: budget is how many entries it walks.
func (r *repository) nested(budget int) error {
	for _, p := range []string{filepath.Join(r.root, ".gitmodules"), filepath.Join(r.commondir, "modules")} {
		if _, err := os.Lstat(p); err == nil {
			return nestedRepository(p)
		}
	}
	top := filepath.Join(r.root, ".git")
	found := ""
	err := filepath.WalkDir(r.root, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if budget--; budget < 0 {
			return errTooMany
		}
		if path == top {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(d.Name(), ".git") {
			found = path
			return filepath.SkipAll
		}
		return nil
	})
	switch {
	case found != "":
		return nestedRepository(found)
	case err != nil:
		return nestedRepository(r.root)
	}
	return nil
}

func nestedRepository(path string) error {
	return cli.Refuse(fmt.Sprintf("the work tree holds another repository (%s): git does not change it, a submodule's or embedded repository's own configuration could run a program", path),
		errcode.GitNestedRepository, "path", path)
}

// discover is the first folder from dir up that holds a .git (a folder or
// a file), and that .git. A bare repository has none.
func discover(dir string) (root, dotgit string, err error) {
	for d := dir; ; {
		p := filepath.Join(d, ".git")
		if _, err := os.Stat(p); err == nil {
			return d, p, nil
		}
		parent := filepath.Dir(d)
		if parent == d {
			return "", "", notARepository(dir)
		}
		d = parent
	}
}

// confineAlternates checks the object folders the objects folder borrows
// from (objects/info/alternates), and theirs, and walks each as noLinks
// does: alternates are read only once the folder that names them has been
// walked.
func confineAlternates(guard *fsguard.Guard, objects string, depth int, budget *int) error {
	data, err := readSmall(filepath.Join(objects, "info", "alternates"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return outsideFolders(objects, err)
	}
	if strings.ContainsRune(string(data), '\r') {
		return outsideFolders(objects, errors.New("alternates holds a carriage return"))
	}
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, `"`) {
			// git reads what follows the closing quote as another entry,
			// and a quote it cannot read as a plain path: either way Kleia
			// would check another path than git uses.
			unquoted, ok := unquoteC(line)
			if !ok {
				return outsideFolders(objects, errors.New("alternates holds a line git reads otherwise"))
			}
			line = unquoted
		}
		if !filepath.IsAbs(line) {
			line = filepath.Join(objects, line)
		}
		if depth >= maxAlternates {
			return outsideFolders(line, errors.New("alternates nested too deep"))
		}
		resolved, err := confine(guard, line, fsguard.Read)
		if err != nil {
			return err
		}
		if err := noLinks(resolved, "", budget); err != nil {
			return err
		}
		if err := confineAlternates(guard, resolved, depth+1, budget); err != nil {
			return err
		}
	}
	return nil
}

// readPointer reads a file holding a path after prefix (.git's
// "gitdir: …", commondir's bare path); a relative path is relative to
// base. The file must be that one line, ended or not by a newline: git
// keeps the rest of the file in the path, and Kleia would check another.
func readPointer(file, prefix, base string) (string, error) {
	data, err := readSmall(file)
	if err != nil {
		return "", err
	}
	line := strings.TrimSuffix(string(data), "\n")
	if strings.ContainsAny(line, "\r\n") || strings.TrimRight(line, " \t") != line {
		return "", fmt.Errorf("%w: %s", errAmbiguous, file)
	}
	path, ok := strings.CutPrefix(line, prefix)
	if !ok || path == "" {
		return "", fmt.Errorf("git: %s does not name a folder", file)
	}
	path = filepath.FromSlash(path)
	if !filepath.IsAbs(path) {
		path = filepath.Join(base, path)
	}
	return path, nil
}

// errAmbiguous is a repository file git would read otherwise than Kleia.
var errAmbiguous = errors.New("git: the file holds more than one path, a carriage return or trailing spaces")

// unquoteC reads a path quoted as git quotes it (unquote_c_style), and
// tells whether the closing quote ends the line.
func unquoteC(line string) (string, bool) {
	var b strings.Builder
	for i := 1; i < len(line); i++ {
		c := line[i]
		switch c {
		case '"':
			return b.String(), i == len(line)-1
		case '\\':
			i++
			if i >= len(line) {
				return "", false
			}
			if r, ok := cEscapes[line[i]]; ok {
				b.WriteByte(r)
				continue
			}
			if i+2 >= len(line) || line[i] < '0' || line[i] > '3' || !isOctal(line[i+1]) || !isOctal(line[i+2]) {
				return "", false
			}
			b.WriteByte((line[i]-'0')<<6 | (line[i+1]-'0')<<3 | (line[i+2] - '0'))
			i += 2
		default:
			b.WriteByte(c)
		}
	}
	return "", false
}

var cEscapes = map[byte]byte{'a': '\a', 'b': '\b', 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t', 'v': '\v', '\\': '\\', '"': '"'}

func isOctal(c byte) bool { return c >= '0' && c <= '7' }

// readSmall reads a repository file, refusing one over maxFile.
func readSmall(path string) ([]byte, error) { return readFile(path, maxFile) }

// readFile reads a regular file of the repository, refusing anything else
// (a FIFO would block Refine for ever, a link lead elsewhere) and one over
// limit bytes. It opens without blocking where it can, and checks what it
// opened.
func readFile(path string, limit int64) ([]byte, error) {
	if info, err := os.Lstat(path); err != nil {
		return nil, fmt.Errorf("git: %w", err)
	} else if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("git: %s is not a regular file", path)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|openNonBlocking, 0) //nolint:gosec // a file of a repository the guard allowed
	if err != nil {
		return nil, fmt.Errorf("git: %w", err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	switch {
	case err != nil:
		return nil, fmt.Errorf("git: %w", err)
	case !info.Mode().IsRegular():
		return nil, fmt.Errorf("git: %s is not a regular file", path)
	case info.Size() > limit:
		return nil, fmt.Errorf("git: %s is over %d bytes", path, limit)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	switch {
	case err != nil:
		return nil, fmt.Errorf("git: %w", err)
	case int64(len(data)) > limit:
		return nil, fmt.Errorf("git: %s is over %d bytes", path, limit)
	}
	return data, nil
}

// confine checks a part of the repository and returns it resolved.
func confine(guard *fsguard.Guard, path string, access fsguard.Access) (string, error) {
	resolved, err := guard.Check(path, access)
	if err != nil {
		return "", outsideFolders(path, err)
	}
	return resolved, nil
}

func outsideFolders(path string, err error) error {
	if errors.Is(err, fsguard.ErrProtected) {
		return cli.Refuse(fmt.Sprintf("%s is in a protected zone of the application", path), errcode.FilesProtectedZone, "path", path)
	}
	return cli.Refuse(fmt.Sprintf("the repository reaches %s, outside the allowed folders: git does not run on it", path),
		errcode.GitRepoOutsideFolders, "path", path)
}

// unreadable refuses a repository whose pointer file does not read: one
// git would read otherwise reaches who knows where, any other is not a
// repository.
func unreadable(file, dir string, err error) error {
	if errors.Is(err, errAmbiguous) {
		return outsideFolders(file, err)
	}
	return notARepository(dir)
}

func notARepository(dir string) error {
	return cli.Refuse(fmt.Sprintf("%s is not in a git work tree (a bare repository has none)", dir),
		errcode.GitNotARepository, "path", dir)
}
