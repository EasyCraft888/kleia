package fsguard

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

// maxLinks is the number of symbolic links a resolution follows before it
// gives up, as the systems do (ELOOP).
const maxLinks = 40

// errLinkLoop is a resolution that followed too many links.
var errLinkLoop = errors.New("too many symbolic links")

// walk resolves an absolute, cleaned path component by component: each
// existing component is checked with Lstat, a symbolic link is read and
// its target (relative to the link's folder) replaces it, also when the
// target does not exist (a dangling link resolves to its target). The part
// that does not exist yet is appended as written. It returns the final path
// and every path a link was met at, with the path it pointed to, so that a
// rule on the names (".git") also sees the links passed through.
func walk(lexical string, notDirMissing bool) (string, []string, error) {
	vol := filepath.VolumeName(lexical)
	root := vol + string(filepath.Separator)
	cur := root
	queue := split(lexical[len(vol):])
	var via []string
	hops := 0
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		switch name {
		case ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
			continue
		}
		next := filepath.Join(cur, name)
		info, err := os.Lstat(next)
		if err != nil {
			missing := errors.Is(err, fs.ErrNotExist) || (notDirMissing && errors.Is(err, syscall.ENOTDIR))
			if !missing {
				return "", nil, fmt.Errorf("resolution: %w", err)
			}
			return filepath.Join(append([]string{normalExisting(cur), name}, queue...)...), via, nil
		}
		if !isLink(info.Mode()) {
			cur = next
			continue
		}
		if hops++; hops > maxLinks {
			return "", nil, fmt.Errorf("resolution: %s: %w", lexical, errLinkLoop)
		}
		target, err := os.Readlink(next)
		if err != nil {
			// A reparse point Readlink cannot read (a Windows mount point):
			// the system resolves that prefix.
			real, everr := filepath.EvalSymlinks(next)
			if everr != nil {
				return "", nil, fmt.Errorf("resolution: %w", errors.Join(err, everr))
			}
			via = append(via, next, real)
			cur = real
			continue
		}
		via = append(via, next)
		if filepath.IsAbs(target) {
			tvol := filepath.VolumeName(target)
			cur = tvol + string(filepath.Separator)
			target = target[len(tvol):]
		}
		via = append(via, filepath.Join(cur, target))
		queue = append(split(target), queue...)
	}
	return normalExisting(cur), via, nil
}

// split cuts a path into its components.
func split(p string) []string {
	return strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == filepath.Separator })
}

// isLink reports whether an entry is a link to follow: a symbolic link, or
// on Windows a reparse point Go reports as irregular (a junction).
func isLink(mode fs.FileMode) bool {
	return mode&fs.ModeSymlink != 0 || (runtime.GOOS == "windows" && mode&fs.ModeIrregular != 0)
}

// normalExisting is an existing path without links as the system names it:
// on Windows, short (8.3) names and case are normalised by EvalSymlinks.
func normalExisting(p string) string {
	if runtime.GOOS != "windows" {
		return p
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
}
