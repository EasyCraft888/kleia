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
func ReadSource(path string) ([]ports.SkillFile, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, refuse(errcode.SkillsMissingManifest)
	}
	var files []ports.SkillFile
	if info.IsDir() {
		files, err = ReadFolder(path)
	} else {
		files, err = readArchive(path)
	}
	if err != nil {
		return nil, err
	}
	return unwrap(files), nil
}

// readArchive reads a zip archive within the limits of a skill: the sizes
// it declares are checked before reading, and reading stops at them, so an
// archive that lies about its sizes is never read whole.
func readArchive(path string) ([]ports.SkillFile, error) {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return nil, refuse(errcode.SkillsInvalidFile, "path", filepath.Base(path))
	}
	defer func() { _ = archive.Close() }()
	var files []ports.SkillFile
	var total int64
	for _, entry := range archive.File {
		name := strings.ReplaceAll(entry.Name, "\\", "/")
		if entry.FileInfo().IsDir() || skill.Skipped(name) {
			continue
		}
		if !entry.Mode().IsRegular() {
			return nil, refuse(errcode.SkillsInvalidFile, "path", name)
		}
		if len(files) >= skill.MaxFiles+1 { // a top folder may hold them all
			return nil, refuse(errcode.SkillsTooLarge, "limit", skill.LimitFiles)
		}
		size := int64(entry.UncompressedSize64)   //nolint:gosec // G115: checked against the limits below
		if size < 0 || size > skill.MaxFileSize { // the largest file a skill may hold
			return nil, refuse(errcode.SkillsTooLarge, "limit", skill.LimitFile, "path", name)
		}
		if total += size; total > skill.MaxTotalSize {
			return nil, refuse(errcode.SkillsTooLarge, "limit", skill.LimitTotal)
		}
		content, err := readEntry(entry, size)
		if err != nil {
			return nil, err
		}
		files = append(files, ports.SkillFile{Path: name, Content: content})
	}
	return files, nil
}

func readEntry(entry *zip.File, size int64) ([]byte, error) {
	reader, err := entry.Open()
	if err != nil {
		return nil, refuse(errcode.SkillsInvalidFile, "path", entry.Name)
	}
	defer func() { _ = reader.Close() }()
	content, err := io.ReadAll(io.LimitReader(reader, size+1))
	if err != nil || int64(len(content)) > size {
		return nil, refuse(errcode.SkillsInvalidFile, "path", entry.Name)
	}
	return content, nil
}

// unwrap removes a top folder that holds every file, when SKILL.md is not
// already at the root.
func unwrap(files []ports.SkillFile) []ports.SkillFile {
	top := ""
	for _, file := range files {
		if file.Path == skill.ManifestFile {
			return files
		}
		first, _, ok := strings.Cut(path.Clean(file.Path), "/")
		if !ok || (top != "" && first != top) {
			return files
		}
		top = first
	}
	if top == "" {
		return files
	}
	out := make([]ports.SkillFile, len(files))
	for i, file := range files {
		out[i] = ports.SkillFile{Path: strings.TrimPrefix(path.Clean(file.Path), top+"/"), Content: file.Content}
	}
	return out
}

// SourceName is the name an imported skill shows as its source.
func SourceName(path string) string { return filepath.Base(path) }
