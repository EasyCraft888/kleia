package skillfs

import (
	"archive/zip"

	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/easycraft/kleia/internal/domain/skill"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// ReadSource reads the files of a skill to import (E18-7): a folder, or a
// zip archive (.zip, .skill). When everything sits in one top folder (the
// usual shape of an archive of a folder), that folder is the skill. Nothing
// is written; the files are then checked by skill.Parse.
func ReadSource(p string) ([]ports.SkillFile, error) {
	fi, err := os.Stat(p)
	if err != nil {
		return nil, refuse(errcode.SkillsMissingManifest)
	}
	var files []ports.SkillFile
	if fi.IsDir() {
		files, err = ReadFolder(p)
	} else {
		files, err = readArchive(p)
	}
	if err != nil {
		return nil, err
	}
	return unwrap(files), nil
}

// readArchive reads a zip archive within the limits of a skill: the sizes
// it declares are checked before reading, and reading stops at them, so an
// archive that lies about its sizes is never read whole.
func readArchive(p string) ([]ports.SkillFile, error) {
	r, err := zip.OpenReader(p)
	if err != nil {
		return nil, refuse(errcode.SkillsInvalidFile, "path", filepath.Base(p))
	}
	defer func() { _ = r.Close() }()
	var files []ports.SkillFile
	var total int64
	for _, f := range r.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if f.FileInfo().IsDir() || skill.Skipped(name) {
			continue
		}
		if !f.Mode().IsRegular() {
			return nil, refuse(errcode.SkillsInvalidFile, "path", name)
		}
		if len(files) >= skill.MaxFiles+1 { // a top folder may hold them all
			return nil, refuse(errcode.SkillsTooLarge, "limit", skill.LimitFiles)
		}
		size := int64(f.UncompressedSize64)       //nolint:gosec // G115: checked against the limits below
		if size < 0 || size > skill.MaxFileSize { // the largest file a skill may hold
			return nil, refuse(errcode.SkillsTooLarge, "limit", skill.LimitFile, "path", name)
		}
		if total += size; total > skill.MaxTotalSize {
			return nil, refuse(errcode.SkillsTooLarge, "limit", skill.LimitTotal)
		}
		content, err := readEntry(f, size)
		if err != nil {
			return nil, err
		}
		files = append(files, ports.SkillFile{Path: name, Content: content})
	}
	return files, nil
}

func readEntry(f *zip.File, size int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, refuse(errcode.SkillsInvalidFile, "path", f.Name)
	}
	defer func() { _ = rc.Close() }()
	content, err := io.ReadAll(io.LimitReader(rc, size+1))
	if err != nil || int64(len(content)) > size {
		return nil, refuse(errcode.SkillsInvalidFile, "path", f.Name)
	}
	return content, nil
}

// unwrap removes a top folder that holds every file, when SKILL.md is not
// already at the root.
func unwrap(files []ports.SkillFile) []ports.SkillFile {
	top := ""
	for _, f := range files {
		if f.Path == skill.ManifestFile {
			return files
		}
		first, _, ok := strings.Cut(path.Clean(f.Path), "/")
		if !ok || (top != "" && first != top) {
			return files
		}
		top = first
	}
	if top == "" {
		return files
	}
	out := make([]ports.SkillFile, len(files))
	for i, f := range files {
		out[i] = ports.SkillFile{Path: strings.TrimPrefix(path.Clean(f.Path), top+"/"), Content: f.Content}
	}
	return out
}

// SourceName is the name an imported skill shows as its source.
func SourceName(p string) string { return filepath.Base(p) }
