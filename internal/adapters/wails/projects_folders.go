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
func WithProjectFolders(service *ProjectService, allowed func() []string, protected []string, pick func() (string, error)) *ProjectService {
	service.folders = projectFolders{allowed: allowed, protected: protected, pick: pick}
	return service
}

// SetFolders replaces the working folders of a project; the files tools of
// its conversations reach only them, among the allowed folders.
// project.folder_not_allowed, project.folder_protected or
// project.folder_invalid {folder} for a folder it cannot have.
func (service *ProjectService) SetFolders(ctx context.Context, id string, folders []string) (ProjectView, error) {
	project, err := service.projects.SetFolders(ctx, ports.ProjectID(id), folders, service.folderBounds())
	if err != nil {
		return ProjectView{}, fail(err)
	}
	service.changed(false)
	return projectView(project), nil
}

// OutsideFolders are the project's working folders no longer inside the
// user's allowed folders (or now protected): the Folders section marks
// them, since SetFolders refuses a list that still holds them.
func (service *ProjectService) OutsideFolders(ctx context.Context, id string) ([]string, error) {
	project, err := service.projects.Get(ctx, ports.ProjectID(id))
	if err != nil {
		return nil, fail(err)
	}
	return nonNil(service.folderBounds().Outside(project.Folders)), nil
}

// folderBounds are the bounds of the working folders now.
func (service *ProjectService) folderBounds() projectsvc.FolderBounds {
	var allowed []string
	if service.folders.allowed != nil {
		allowed = service.folders.allowed()
	}
	return projectsvc.FolderBounds{Allowed: allowed, Protected: service.folders.protected}
}

// PickFolder opens the native folder picker, to add a working folder: ""
// when the user cancels or there is no picker.
func (service *ProjectService) PickFolder() (string, error) {
	if service.folders.pick == nil {
		return "", nil
	}
	path, err := service.folders.pick()
	if err != nil {
		return "", fail(err)
	}
	return path, nil
}
