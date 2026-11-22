package whispercpp

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/easycraft/kleia/internal/adapters/embedmodel"
)

// manifestName is the file, in an installed runtime, that lists what the
// archive held and the checksum of every file.
const manifestName = "kleia-manifest.json"

// maxFile bounds what is extracted from one file of an archive.
const maxFile = 1 << 30

// errCorrupted means an installed runtime does not match what was verified
// when it was extracted.
var errCorrupted = errors.New("whispercpp: runtime does not match its manifest")

// manifest is written next to an extracted runtime. Archive is the pinned
// checksum of the archive it came from.
type manifest struct {
	Archive    string         `json:"archive"`
	Executable string         `json:"executable"`
	Files      []manifestFile `json:"files"`
}

type manifestFile struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256,omitempty"`
	Link   string `json:"link,omitempty"`
}

// installed returns the executable of the runtime of a, extracted under
// root, when it is there and every file matches its manifest; "" otherwise.
// It is called before every start.
func installed(dir, exeName, archiveSHA string) string {
	data, err := os.ReadFile(filepath.Join(dir, manifestName)) //nolint:gosec // our own runtime folder
	if err != nil {
		return ""
	}
	var m manifest
	if json.Unmarshal(data, &m) != nil || m.Archive != archiveSHA || m.Executable != exeName {
		return ""
	}
	if verify(dir, m) != nil {
		return ""
	}
	return filepath.Join(dir, m.Executable)
}

// verify checks every file of dir against the manifest.
func verify(dir string, m manifest) error {
	for _, f := range m.Files {
		p := filepath.Join(dir, f.Name)
		if f.Link != "" {
			if got, err := os.Readlink(p); err != nil || got != f.Link {
				return fmt.Errorf("link %s: %w", f.Name, errCorrupted)
			}
			continue
		}
		sum, err := fileSHA256(p)
		if err != nil || sum != f.SHA256 {
			return fmt.Errorf("%s: %w", f.Name, errCorrupted)
		}
	}
	return nil
}

// install extracts the archive into a temporary folder, writes its manifest,
// then moves it to dir: a half-written runtime is never started.
func install(archive, dir, exeName, archiveSHA string) (string, error) {
	root := filepath.Dir(dir)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", fmt.Errorf("whispercpp: %w", err)
	}
	tmp, err := os.MkdirTemp(root, filepath.Base(dir)+".tmp-")
	if err != nil {
		return "", fmt.Errorf("whispercpp: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	files, err := extract(archive, tmp)
	if err != nil {
		return "", err
	}
	m := manifest{Archive: archiveSHA, Executable: exeName, Files: files}
	if !hasFile(files, exeName) {
		return "", fmt.Errorf("whispercpp: no %s in the archive: %w", exeName, errCorrupted)
	}
	data, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("whispercpp: manifest: %w", err)
	}
	if err := os.WriteFile(filepath.Join(tmp, manifestName), data, 0o600); err != nil {
		return "", fmt.Errorf("whispercpp: %w", err)
	}
	if err := os.RemoveAll(dir); err != nil {
		return "", fmt.Errorf("whispercpp: removing the old runtime: %w", err)
	}
	if err := os.Rename(tmp, dir); err != nil {
		return "", fmt.Errorf("whispercpp: %w", err)
	}
	return filepath.Join(dir, exeName), nil
}

func hasFile(files []manifestFile, name string) bool {
	for _, f := range files {
		if f.Name == name && f.Link == "" {
			return true
		}
	}
	return false
}

// safeName accepts a bare file name: no separator, no "..".
func safeName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`) && filepath.Base(name) == name
}

// extract flattens a tar.gz or zip archive of our own release into dir:
// regular files and symbolic links to a sibling, by bare name. It returns
// what it wrote, with the checksum of every file.
func extract(archive, dir string) ([]manifestFile, error) {
	var files []manifestFile
	seen := map[string]bool{}
	add := func(name string, r io.Reader, link string) error {
		name = path.Base(strings.ReplaceAll(name, `\`, "/"))
		if !safeName(name) || (link != "" && !safeName(link)) || seen[name] {
			return fmt.Errorf("whispercpp: unsafe or repeated name %q in the archive: %w", name, errCorrupted)
		}
		seen[name] = true
		if link != "" {
			if err := os.Symlink(link, filepath.Join(dir, name)); err != nil {
				return fmt.Errorf("whispercpp: %w", err)
			}
			files = append(files, manifestFile{Name: name, Link: link})
			return nil
		}
		sum, err := writeFile(filepath.Join(dir, name), r)
		if err != nil {
			return err
		}
		files = append(files, manifestFile{Name: name, SHA256: sum})
		return nil
	}
	var err error
	if strings.HasSuffix(archive, ".zip") {
		err = readZip(archive, add)
	} else {
		err = readTarGz(archive, add)
	}
	return files, err
}

type addFunc func(name string, r io.Reader, link string) error

func readTarGz(archive string, add addFunc) error {
	f, err := os.Open(archive) //nolint:gosec // downloaded by us, checked against its pin
	if err != nil {
		return fmt.Errorf("whispercpp: %w", err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("whispercpp: archive: %w", err)
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("whispercpp: archive: %w", err)
		}
		switch hdr.Typeflag {
		case tar.TypeSymlink:
			err = add(hdr.Name, nil, path.Base(hdr.Linkname))
		case tar.TypeReg:
			err = add(hdr.Name, tr, "")
		}
		if err != nil {
			return err
		}
	}
}

func readZip(archive string, add addFunc) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("whispercpp: archive: %w", err)
	}
	defer func() { _ = zr.Close() }()
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return fmt.Errorf("whispercpp: archive %s: %w", f.Name, err)
		}
		err = add(f.Name, r, "")
		_ = r.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func writeFile(target string, r io.Reader) (string, error) {
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700) //nolint:gosec // a bare name, in our own folder
	if err != nil {
		return "", fmt.Errorf("whispercpp: %w", err)
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(r, maxFile+1))
	if err == nil && n > maxFile {
		err = errors.New("file too large")
	}
	if err != nil {
		_ = out.Close()
		return "", fmt.Errorf("whispercpp: %w", err)
	}
	if err := out.Close(); err != nil {
		return "", fmt.Errorf("whispercpp: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func fileSHA256(p string) (string, error) {
	f, err := os.Open(p) //nolint:gosec // a file of our own runtime folder
	if err != nil {
		return "", fmt.Errorf("whispercpp: %w", err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("whispercpp: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// archiveSpec is the download of an asset, in the format of the embedding
// models' downloader.
func archiveSpec(id string, a Asset) embedmodel.Spec {
	file := id + "-" + a.SHA256[:12]
	if strings.HasSuffix(a.URL, ".zip") {
		file += ".zip"
	} else {
		file += ".tar.gz"
	}
	return embedmodel.Spec{ID: id, URL: a.URL, SHA256: a.SHA256, Size: a.Size, File: file}
}
