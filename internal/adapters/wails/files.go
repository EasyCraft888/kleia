package wails

import (
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/files"
)

// FilePreview is a text file as the preview of the side panel shows it.
type FilePreview struct {
	Path string `json:"path"` // resolved absolute path
	Name string `json:"name"`
	Size int64  `json:"size"` // size of the whole file, in bytes
	// Content is the text, at most files.MaxReadBytes.
	Content   string `json:"content"`
	Truncated bool   `json:"truncated"`
	// Downloaded marks a file that came from the Internet: the interface
	// shows it as untrusted data.
	Downloaded bool `json:"downloaded"`
}

// FilesService previews the files the user clicks in a result of the files
// module. It is a direct action of the user: read-only, through the same
// folder rules as the module, nothing is sent to the model.
type FilesService struct {
	gated
	deps files.Deps
}

// NewFilesService creates the service on the files module's dependencies.
func NewFilesService(deps files.Deps) *FilesService {
	return &FilesService{deps: deps}
}

// Preview reads a text file of the allowed folders. A refusal is an error
// code: files.no_folder, files.outside_folders, files.protected_zone,
// files.not_found or files.not_text.
func (s *FilesService) Preview(path string) (FilePreview, error) {
	if err := s.closed(); err != nil {
		return FilePreview{}, err
	}
	res, err := s.deps.Preview(path)
	if err != nil {
		return FilePreview{}, fail(previewError(err))
	}
	return FilePreview{
		Path: res.Path, Name: filepath.Base(res.Path), Size: res.Size,
		Content: res.Content, Truncated: res.Truncated, Downloaded: res.Downloaded,
	}, nil
}

// previewError gives a failed preview its code; any other error stays
// internal.
func previewError(err error) error {
	var code errcode.Code
	switch {
	case errors.Is(err, fsguard.ErrNoFolder):
		code = errcode.FilesNoFolder
	case errors.Is(err, fsguard.ErrProtected):
		code = errcode.FilesProtectedZone
	case errors.Is(err, files.ErrRefused):
		code = errcode.FilesOutsideFolders
	case errors.Is(err, files.ErrNotText):
		code = errcode.FilesNotText
	case errors.Is(err, fs.ErrNotExist):
		code = errcode.FilesNotFound
	default:
		return err
	}
	return errcode.Wrap(code, err)
}
