package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/easycraft/kleia/internal/errcode"
)

// maxLinkWalk is how many entries the runner walks in one local location
// before it gives up and refuses the call.
const maxLinkWalk = 200_000

// errTooLarge stops a walk past maxLinkWalk entries.
var errTooLarge = errors.New("too many entries")

// checkLinks refuses a call whose local destination, or local source of a
// destructive command (a move deletes it), holds a symbolic link, a
// junction or an irregular file: fsguard checked the location's root only,
// and the program writes its descendants through what it finds there. The
// walk follows no link; a location that does not exist yet holds nothing.
func checkLinks(call *Call) error {
	for _, l := range call.Locals {
		if l.Kind != LocationOut && call.Command.Effect != Destructive {
			continue
		}
		if err := linkFree(l.Path, maxLinkWalk); err != nil {
			return err
		}
	}
	return nil
}

// linkFree walks root, without following links, and refuses the first
// entry that is neither a folder nor a regular file, an entry it cannot
// read, and a tree of more than limit entries.
func linkFree(root string, limit int) error {
	if _, err := os.Lstat(root); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	n := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return &linkError{path: path, cause: err}
		}
		if n++; n > limit {
			return errTooLarge
		}
		if t := d.Type(); t != 0 && t != fs.ModeDir {
			return &linkError{path: path}
		}
		return nil
	})
	var le *linkError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errTooLarge):
		return refuse(fmt.Sprintf("%s holds more than %d entries: too many to check for links", root, limit),
			errcode.CLILocationHasLinks, "path", root)
	case errors.As(err, &le) && le.cause != nil:
		return refuse(fmt.Sprintf("%s cannot be read to check it for links", le.path), errcode.CLILocationHasLinks, "path", le.path)
	case errors.As(err, &le):
		return refuse(fmt.Sprintf("%s is a link or a special file: the program would write through it", le.path),
			errcode.CLILocationHasLinks, "path", le.path)
	default:
		return refuse(fmt.Sprintf("%s cannot be checked for links", root), errcode.CLILocationHasLinks, "path", root)
	}
}

// linkError is the entry a walk stopped on.
type linkError struct {
	path  string
	cause error
}

func (e *linkError) Error() string { return e.path }
