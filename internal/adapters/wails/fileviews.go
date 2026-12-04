package wails

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
)

// FileViewRoute is the path under which Kleia's asset handler serves an
// image or a PDF of the allowed folders to the side panel, by token:
// /file-view/<token>. It is served in-process, as the frontend assets are:
// no network listener (ADR 0006).
const FileViewRoute = "/file-view/"

// MaxFileViewBytes is the largest file the side panel shows itself; a
// larger image or PDF opens in its default application.
const MaxFileViewBytes = 50 << 20

// fileViewPolicy confines a served PDF: it loads nothing. An image is also
// sandboxed (attachmentCSP); a PDF is not, for WebKit's own PDF view.
const fileViewPolicy = "default-src 'none'"

// The kinds of FileView: what the side panel does with a file.
const (
	FileKindText  = "text"  // the text preview (FilesService.Preview)
	FileKindPage  = "page"  // the artifact page viewer (.html, .htm)
	FileKindImage = "image" // served at FileViewRoute, shown in the panel
	FileKindPDF   = "pdf"   // served at FileViewRoute, in a frame
	FileKindOther = "other" // opened in its default application
)

// errNotServed refuses to serve a file that is not, or no longer, an image
// or a PDF within MaxFileViewBytes.
var errNotServed = errors.New("file view: not an image or a PDF within the size cap")

// FileViews holds the tokens of the files the side panel shows, by token
// and by path, while the application runs, and serves them
// (FileViewHandler). Each request checks the path again through the guard.
type FileViews struct {
	guard  func() (*fsguard.Guard, error)
	mu     sync.Mutex
	tokens map[string]string
	paths  map[string]string
}

// NewFileViews creates the tokens of the side panel, served through the
// files tools' guard: the allowed folders are read on each request.
func NewFileViews(guard func() (*fsguard.Guard, error)) *FileViews {
	return &FileViews{guard: guard, tokens: map[string]string{}, paths: map[string]string{}}
}

// token returns the token of a resolved path; the same path keeps its token.
func (views *FileViews) token(resolved string) (string, error) {
	views.mu.Lock()
	defer views.mu.Unlock()
	if token, ok := views.paths[resolved]; ok {
		return token, nil
	}
	token, err := randomToken()
	if err != nil {
		return "", err
	}
	views.tokens[token] = resolved
	views.paths[resolved] = token
	return token, nil
}

// pathOf is the path of a token; false for an unknown one.
func (views *FileViews) pathOf(token string) (string, bool) {
	views.mu.Lock()
	defer views.mu.Unlock()
	path, ok := views.tokens[token]
	return path, ok
}

// servedKind is the kind of a detected media type the side panel shows
// itself; false for any other.
func servedKind(mediaType string) (string, bool) {
	switch kind, _ := attachment.KindOf(mediaType); kind {
	case ports.AttachmentImage:
		return FileKindImage, true
	case ports.AttachmentPDF:
		return FileKindPDF, true
	default:
		return "", false
	}
}

// read reads the file of a path, checked again (the folders may have
// narrowed): its bytes, its media type and its kind, or errNotServed.
func (views *FileViews) read(path string) ([]byte, string, string, error) {
	guard, err := views.guard()
	if err != nil {
		return nil, "", "", fmt.Errorf("file view: %w", err)
	}
	resolved, err := files.CheckAccess(guard, path, fsguard.Read)
	if err != nil {
		return nil, "", "", fmt.Errorf("file view: %w", err)
	}
	file, err := os.Open(resolved) // #nosec G304 -- path checked by fsguard
	if err != nil {
		return nil, "", "", fmt.Errorf("file view: %w", err)
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return nil, "", "", fmt.Errorf("file view: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > MaxFileViewBytes {
		return nil, "", "", errNotServed
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxFileViewBytes+1))
	if err != nil {
		return nil, "", "", fmt.Errorf("file view: %w", err)
	}
	if len(data) > MaxFileViewBytes {
		return nil, "", "", errNotServed
	}
	mediaType, _, _ := attachment.Detect(data)
	kind, ok := servedKind(mediaType)
	if !ok {
		return nil, "", "", errNotServed
	}
	return data, mediaType, kind, nil
}

// FileViewHandler serves GET and HEAD FileViewRoute<token>: the image or
// PDF of the token, read from disk at each request (the file can change),
// with the media type detected from its bytes, never sniffed nor cached,
// loading nothing. An unknown token, a file gone, refused by the folders
// now, or no longer an image or a PDF within MaxFileViewBytes, is not
// found.
func FileViewHandler(views *FileViews) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet && request.Method != http.MethodHead {
			writer.Header().Set("Allow", "GET, HEAD")
			http.Error(writer, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		token, ok := strings.CutPrefix(request.URL.Path, FileViewRoute)
		path, known := views.pathOf(token)
		if !ok || !known {
			http.NotFound(writer, request)
			return
		}
		data, mediaType, kind, err := views.read(path)
		if err != nil {
			if !errors.Is(err, errNotServed) && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, files.ErrRefused) {
				slog.Error("file view", "err", err)
			}
			http.NotFound(writer, request)
			return
		}
		header := writer.Header()
		header.Set("Content-Type", mediaType)
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Cache-Control", "no-store")
		header.Set("Referrer-Policy", "no-referrer")
		if kind == FileKindImage {
			header.Set("Content-Security-Policy", attachmentCSP)
		} else {
			header.Set("Content-Security-Policy", fileViewPolicy)
		}
		http.ServeContent(writer, request, "", time.Time{}, bytes.NewReader(data))
	})
}
