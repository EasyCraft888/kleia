package files

import (
	"context"
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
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
	// Origins tells an artifact whose reading contaminates (ADR 0088,
	// "Reading an artifact back"). Nil: no file is one.
	Origins ports.ArtifactOrigins
	// Staged are the files code runs produced: files.create writes one
	// given by its handle (from). Nil: no handle is known.
	Staged ports.StagedFiles
	// Writers are the other tools whose successful result data names the
	// file they wrote in "path" (artifact.create, artifact.update): the
	// Files tab lists their files too. Set by the composition root, since
	// the artifact module imports this one.
	Writers []string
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

// fromArtifact reports whether the file at path, resolved, is an artifact
// whose reading contaminates (ADR 0088); content reads its whole content,
// only when it has a record. An origin that cannot be read contaminates.
func (d Deps) fromArtifact(ctx context.Context, path string, content func() ([]byte, error)) bool {
	if d.Origins == nil {
		return false
	}
	contaminating, err := d.Origins.Contaminating(ctx, path, content)
	return contaminating || err != nil
}

// artifactSources are the taint sources of reading the file at path,
// resolved: ports.SourceArtifact for an artifact whose reading contaminates,
// none otherwise. Only a file with a record is read again, whole, up to the
// size limit of an attachment: a larger file cannot match its record, and
// one that cannot be read again counts as contaminating.
func (d Deps) artifactSources(ctx context.Context, path string) []ports.TaintSource {
	content := func() ([]byte, error) { return readWhole(path, maxFileBytes(d.limits())) }
	if d.fromArtifact(ctx, path, content) {
		return []ports.TaintSource{ports.SourceArtifact}
	}
	return nil
}

// limits are the attachment limits of the current settings.
func (d Deps) limits() ports.AttachmentLimits {
	if d.Settings == nil {
		return ports.AttachmentLimits{}
	}
	return d.Settings().Attachments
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
// ErrProtected, ErrNoFolder), coded (files.no_folder, files.outside_folders,
// files.protected_zone, with the path) so the interface can tell the user
// why (F1-9).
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
	var code errcode.Code
	switch {
	case errors.Is(err, fsguard.ErrNoFolder):
		code, reason = errcode.FilesNoFolder, "no folder is allowed; the user can allow folders in the settings"
	case errors.Is(err, fsguard.ErrProtected):
		code, reason = errcode.FilesProtectedZone, "the path is in a protected zone of the application"
	case errors.Is(err, fsguard.ErrOutside):
		code, reason = errcode.FilesOutsideFolders, "the path is outside the allowed folders"
	default:
		return &refusedError{path: path, reason: "the path cannot be resolved", cause: err}
	}
	return &refusedError{path: path, reason: reason, cause: errcode.Wrap(code, err, "path", path)}
}
