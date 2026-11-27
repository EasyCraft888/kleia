package wails

import (
	"context"

	projectsvc "github.com/easycraft/kleia/internal/domain/project"
	"github.com/easycraft/kleia/internal/ports"
)

// projectFolders are what the working folders of a project are checked
// against (E30-5): the user's allowed folders, read at each save, and the
// application's protected zones; and the native folder picker.
type projectFolders struct {
	allowed   func() []string
	protected []string
	pick      func() (string, error)
}

// WithProjectFolders lets the Folders section of a project save its
// working folders, within allowed (the user's allowed folders, read at
// each save) and outside protected, and choose one with pick (nil: no
// picker). A function, not a method: Wails would bind a method.
func WithProjectFolders(s *ProjectService, allowed func() []string, protected []string, pick func() (string, error)) *ProjectService {
	s.folders = projectFolders{allowed: allowed, protected: protected, pick: pick}
	return s
}

// SetFolders replaces the working folders of a project; the files tools of
// its conversations reach only them, among the allowed folders.
// project.folder_not_allowed, project.folder_protected or
// project.folder_invalid {folder} for a folder it cannot have.
func (s *ProjectService) SetFolders(ctx context.Context, id string, folders []string) (ProjectView, error) {
	p, err := s.projects.SetFolders(ctx, ports.ProjectID(id), folders, s.folderBounds())
	if err != nil {
		return ProjectView{}, fail(err)
	}
	s.changed(false)
	return projectView(p), nil
}

// OutsideFolders are the project's working folders no longer inside the
// user's allowed folders (or now protected): the Folders section marks
// them, since SetFolders refuses a list that still holds them.
func (s *ProjectService) OutsideFolders(ctx context.Context, id string) ([]string, error) {
	p, err := s.projects.Get(ctx, ports.ProjectID(id))
	if err != nil {
		return nil, fail(err)
	}
	return nonNil(s.folderBounds().Outside(p.Folders)), nil
}

// folderBounds are the bounds of the working folders now.
func (s *ProjectService) folderBounds() projectsvc.FolderBounds {
	var allowed []string
	if s.folders.allowed != nil {
		allowed = s.folders.allowed()
	}
	return projectsvc.FolderBounds{Allowed: allowed, Protected: s.folders.protected}
}

// PickFolder opens the native folder picker, to add a working folder: ""
// when the user cancels or there is no picker.
func (s *ProjectService) PickFolder() (string, error) {
	if s.folders.pick == nil {
		return "", nil
	}
	path, err := s.folders.pick()
	if err != nil {
		return "", fail(err)
	}
	return path, nil
}
