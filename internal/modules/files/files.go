package files

import (
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/ports"
)

// Tool names.
const (
	SearchName = "files.search"
	ReadName   = "files.read"
	CreateName = "files.create"
	MoveName   = "files.move"
	DeleteName = "files.delete"
)

// DeleteView is the view of the validation dialog for files.delete: the
// list of the paths, each one can be kept.
const DeleteView ports.ViewType = "files"

// Defaults are the module's permission levels when no rule of the user
// matches: reading, creating and moving run on their own, deleting asks the
// user (the files view lists exactly what disappears).
func Defaults() []ports.PermissionRule {
	return []ports.PermissionRule{
		{Pattern: SearchName, Level: ports.LevelAuto},
		{Pattern: ReadName, Level: ports.LevelAuto},
		{Pattern: CreateName, Level: ports.LevelAuto},
		{Pattern: MoveName, Level: ports.LevelAuto},
		{Pattern: DeleteName, Level: ports.LevelConfirm},
	}
}

// ErrRefused wraps every refusal of a path: outside the allowed folders, in a
// protected zone, or no folder allowed. The message tells the model why.
var ErrRefused = errors.New("access refused")

// Deps are the module's dependencies.
type Deps struct {
	// Settings returns the current settings (config.Current): the allowed
	// folders are read on each call.
	Settings func() ports.Settings
	// Protected are the zones of the application, never accessible
	// (appdirs.Dirs.Protected).
	Protected []string
	// Downloaded reports whether a file came from the Internet
	// (DownloadDetector). Nil: no file is.
	Downloaded func(path string) bool
	// Extractor reads the text of the PDF, Office and image files files.read
	// is asked to read (the router of document analysis, the one attachments
	// use). Nil: no document can be read.
	Extractor ports.TextExtractor
}

// Handlers returns the module's tools.
func Handlers(d Deps) []command.Handler {
	return []command.Handler{
		&Search{deps: d}, &Read{deps: d},
		&Create{deps: d}, &Move{deps: d}, &Delete{deps: d},
	}
}

// allowed are the user's allowed folders and the artifacts folder
// (ports.Settings.Folders), read from the current settings.
func (d Deps) allowed() []string {
	if d.Settings == nil {
		return nil
	}
	return d.Settings().Folders()
}

// Guard builds the path guard from the allowed folders of the running call:
// the files tools', and email.send's for its attachments (ADR 0085).
func (d Deps) Guard() (*fsguard.Guard, error) {
	g, err := fsguard.New(d.allowed(), d.Protected)
	if err != nil {
		return nil, fmt.Errorf("the allowed folders cannot be read: %w", err)
	}
	return g, nil
}

func (d Deps) downloaded(path string) bool {
	return d.Downloaded != nil && d.Downloaded(path)
}

// check resolves a path through the guard for reading; a refusal carries its
// reason in English, for the model.
func check(g *fsguard.Guard, path string) (string, error) {
	return CheckAccess(g, path, fsguard.Read)
}

// CheckAccess resolves a path through the guard for an access; a refusal
// wraps ErrRefused and carries its reason in English, for the model. The
// artifact tools refuse a folder with it, in the same words.
func CheckAccess(g *fsguard.Guard, path string, access fsguard.Access) (string, error) {
	resolved, err := g.Check(path, access)
	if err == nil {
		return resolved, nil
	}
	return "", refusal(path, err)
}

// refusedError is the refusal of a path: its text tells the model why, and
// it wraps ErrRefused and the guard's own error (fsguard.ErrOutside,
// ErrProtected, ErrNoFolder) so the interface can give it a code.
type refusedError struct {
	path, reason string
	cause        error
}

func (e *refusedError) Error() string {
	return e.path + ": " + ErrRefused.Error() + ": " + e.reason
}

func (e *refusedError) Unwrap() []error { return []error{ErrRefused, e.cause} }

func refusal(path string, err error) error {
	var reason string
	switch {
	case errors.Is(err, fsguard.ErrNoFolder):
		reason = "no folder is allowed; the user can allow folders in the settings"
	case errors.Is(err, fsguard.ErrProtected):
		reason = "the path is in a protected zone of the application"
	case errors.Is(err, fsguard.ErrOutside):
		reason = "the path is outside the allowed folders"
	default:
		reason = "the path cannot be resolved"
	}
	return &refusedError{path: path, reason: reason, cause: err}
}
