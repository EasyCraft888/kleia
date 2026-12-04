package wails

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/easycraft/kleia/internal/domain/artifact"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
)

// FileView is what the side panel does with a file the user clicks.
type FileView struct {
	Path string `json:"path"` // resolved absolute path
	Name string `json:"name"`
	Size int64  `json:"size"` // bytes
	// Kind is FileKindText, FileKindPage, FileKindImage, FileKindPDF or
	// FileKindOther.
	Kind string `json:"kind"`
	// Token serves an image or a PDF at FileViewRoute; absent otherwise.
	Token string `json:"token,omitempty"`
}

// sniffBytes is what View reads of a file to recognise an image or a PDF:
// their signatures are within the first bytes.
const sniffBytes = 512

// View tells the side panel what a file of the allowed folders is: a text
// it previews, a page for the artifact viewer, an image or a PDF it shows
// from FileViewRoute (with their token, within MaxFileViewBytes), or any
// other file, opened in its default application. A refusal is the
// Preview's code: files.no_folder, files.outside_folders,
// files.protected_zone or files.not_found.
func (service *FilesService) View(path string) (FileView, error) {
	resolved, info, err := service.regularFile(path)
	if err != nil {
		return FileView{}, fail(err)
	}
	view := FileView{Path: resolved, Name: filepath.Base(resolved), Size: info.Size(), Kind: service.kindOf(resolved, info.Size())}
	if view.Kind == FileKindImage || view.Kind == FileKindPDF {
		token, err := service.views.token(resolved)
		if err != nil {
			return FileView{}, fail(err)
		}
		view.Token = token
	}
	return view, nil
}

// kindOf is the kind of a regular file: a page by its name, an image or a
// PDF by its bytes when it can be served, a text when the preview reads
// it, any other file otherwise.
func (service *FilesService) kindOf(resolved string, size int64) string {
	if kind, _ := artifact.KindOf(resolved); kind == ports.ArtifactPage {
		return FileKindPage
	}
	head, err := readHead(resolved)
	if err != nil {
		return FileKindOther
	}
	mediaType, _, _ := attachment.Detect(head)
	if kind, ok := servedKind(mediaType); ok {
		if service.views == nil || size > MaxFileViewBytes {
			return FileKindOther
		}
		return kind
	}
	if _, err := service.dependencies.Preview(resolved); err == nil {
		return FileKindText
	}
	return FileKindOther
}

// readHead reads the first sniffBytes of a file.
func readHead(path string) ([]byte, error) {
	file, err := os.Open(path) // #nosec G304 -- path checked by fsguard
	if err != nil {
		return nil, fmt.Errorf("files: %w", err)
	}
	defer func() { _ = file.Close() }()
	head, err := io.ReadAll(io.LimitReader(file, sniffBytes))
	if err != nil {
		return nil, fmt.Errorf("files: %w", err)
	}
	return head, nil
}

// Open opens a file of the allowed folders in its default application.
// Only a file a double-click shows is opened, never one it runs: a name
// whose extension is not a document's, an image's, an audio or a video's
// (openableExtensions) is files.not_openable. A refusal of the folders is
// the Preview's code.
func (service *FilesService) Open(path string) error {
	if service.opener == nil {
		return fail(errors.New("files: no file opener"))
	}
	resolved, _, err := service.regularFile(path)
	if err != nil {
		return fail(err)
	}
	if !openableExtensions[strings.ToLower(filepath.Ext(resolved))] {
		return fail(errcode.New(errcode.FilesNotOpenable, "name", filepath.Base(resolved)))
	}
	if err := service.opener.OpenFile(resolved); err != nil {
		return fail(fmt.Errorf("files: open %s: %w", resolved, err))
	}
	return nil
}

// ShowInFolder shows a file of the allowed folders in the system's file
// manager. A refusal of the folders is the Preview's code.
func (service *FilesService) ShowInFolder(path string) error {
	if service.manager == nil {
		return fail(errors.New("files: no file manager"))
	}
	resolved, _, err := service.regularFile(path)
	if err != nil {
		return fail(err)
	}
	if err := service.manager.OpenFileManager(resolved, true); err != nil {
		return fail(fmt.Errorf("files: show %s: %w", resolved, err))
	}
	return nil
}

// regularFile resolves a path of the allowed folders, for reading, to an
// existing regular file: the Preview's codes for a refused or missing path,
// files.not_found for a folder or a special file.
func (service *FilesService) regularFile(path string) (string, fs.FileInfo, error) {
	guard, err := service.dependencies.Guard()
	if err != nil {
		return "", nil, previewError(fmt.Errorf("files: %w", err))
	}
	resolved, err := files.CheckAccess(guard, path, fsguard.Read)
	if err != nil {
		return "", nil, previewError(fmt.Errorf("files: %w", err))
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", nil, previewError(fmt.Errorf("files: %w", err))
	}
	if !info.Mode().IsRegular() {
		return "", nil, fmt.Errorf("files: %s: %w", resolved, errcode.New(errcode.FilesNotFound))
	}
	return resolved, info, nil
}

// openableExtensions are the extensions Open opens: the ones an attachment
// keeps for its type (typeExtensions), documents, images, audio and video
// that a double-click shows. A script, a program, an installer or a link
// is never among them.
var openableExtensions = func() map[string]bool {
	extensions := map[string]bool{}
	for _, list := range typeExtensions {
		for _, extension := range list {
			extensions[extension] = true
		}
	}
	return extensions
}()
