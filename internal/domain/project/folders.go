package project

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/ports"
)

// FolderBounds are what a project's working folders must stay within: the
// user's allowed folders, outside the application's protected zones.
type FolderBounds struct {
	Allowed   []string
	Protected []string
}

// SetFolders replaces the working folders of a project (E30-5, ADR 0082).
// Each is saved absolute and cleaned ("~" expanded), once; it must be
// inside one of the allowed folders (project.folder_not_allowed {folder}),
// outside the protected zones (project.folder_protected {folder}) and
// absolute (project.folder_invalid {folder}). An empty list does not narrow
// the files tools. The folders are read live at each call of the files
// tools, which keep only those still allowed then.
func (s *Service) SetFolders(ctx context.Context, id ports.ProjectID, folders []string, b FolderBounds) (ports.Project, error) {
	clean := make([]string, 0, len(folders))
	for _, f := range folders {
		folder, err := fsguard.Folder(strings.TrimSpace(f), b.Allowed, b.Protected)
		if err != nil {
			return ports.Project{}, folderRefusal(f, err)
		}
		if !slices.Contains(clean, folder) {
			clean = append(clean, folder)
		}
	}
	return s.update(ctx, id, func(p *ports.Project) error { p.Folders = clean; return nil })
}

// Outside are the folders, among a project's saved ones, that are no
// longer within the bounds (an allowed folder removed in the settings
// since): the files tools skip them, and SetFolders refuses a list that
// still holds them, so the user removes them.
func (b FolderBounds) Outside(folders []string) []string {
	var out []string
	for _, f := range folders {
		if _, err := fsguard.Folder(f, b.Allowed, b.Protected); err != nil {
			out = append(out, f)
		}
	}
	return out
}

// folderRefusal gives a refused working folder its code.
func folderRefusal(folder string, err error) error {
	switch {
	case errors.Is(err, fsguard.ErrProtected):
		return refuse(errcode.ProjectFolderProtected, "folder", folder)
	case errors.Is(err, fsguard.ErrOutside):
		return refuse(errcode.ProjectFolderNotAllowed, "folder", folder)
	default:
		return refuse(errcode.ProjectFolderInvalid, "folder", folder)
	}
}
