package wails_test

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
)

// Signatures of the files the side panel shows itself.
const (
	imageSignature = "\x89PNG\r\n\x1a\nimage"
	pdfSignature   = "%PDF-1.7\nbody"
)

// fileViewFixture is an allowed folder holding a file of each kind, a
// folder outside, the application's own folders, and the service with its
// views and its recorded actions. Narrowing the folders takes effect at
// the next call.
type fileViewFixture struct {
	allowed, outside string
	app              appdirs.Dirs
	mu               sync.Mutex
	folders          []string
	opened, shown    []string
	views            *wails.FileViews
	service          *wails.FilesService
}

type recordingActions struct{ fixture *fileViewFixture }

func (actions recordingActions) OpenFile(path string) error {
	actions.fixture.opened = append(actions.fixture.opened, path)
	return nil
}

func (actions recordingActions) OpenFileManager(path string, selectFile bool) error {
	if !selectFile {
		return errors.New("the file is not selected")
	}
	actions.fixture.shown = append(actions.fixture.shown, path)
	return nil
}

func (fixture *fileViewFixture) settings() ports.Settings {
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	return ports.Settings{AllowedFolders: append([]string(nil), fixture.folders...)}
}

func (fixture *fileViewFixture) narrow(folders ...string) {
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	fixture.folders = folders
}

func (fixture *fileViewFixture) path(name string) string { return filepath.Join(fixture.allowed, name) }

func newFileViewFixture(t *testing.T) *fileViewFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fixture := &fileViewFixture{
		allowed: filepath.Join(root, "Projects"),
		outside: filepath.Join(root, "outside"),
		app:     appdirs.In(filepath.Join(root, "Projects", "app")),
	}
	fixture.folders = []string{fixture.allowed}
	for _, folder := range []string{fixture.allowed, fixture.outside, fixture.app.Data, filepath.Join(fixture.allowed, "folder")} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for path, content := range map[string]string{
		fixture.path("notes.md"):                       "# Notes",
		fixture.path("report.html"):                    "<h1>Report</h1>",
		fixture.path("chart.png"):                      imageSignature,
		fixture.path("invoice.pdf"):                    pdfSignature,
		fixture.path("pitch.pptx"):                     "PK\x03\x04\x00\x00binary",
		fixture.path("run.command"):                    "\x00\x01binary",
		filepath.Join(fixture.outside, "leak.png"):     imageSignature,
		filepath.Join(fixture.app.Data, "secret.png"):  imageSignature,
		filepath.Join(fixture.app.Data, "secret.html"): "<p>secret</p>",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dependencies := files.Deps{Settings: fixture.settings, Protected: fixture.app.Protected()}
	fixture.views = wails.NewFileViews(dependencies.Guard)
	actions := recordingActions{fixture}
	fixture.service = wails.NewFilesService(dependencies, nil, wails.WithFileViews(fixture.views), wails.WithFileActions(actions, actions))
	return fixture
}

func (fixture *fileViewFixture) get(method, token string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	wails.FileViewHandler(fixture.views).ServeHTTP(recorder, httptest.NewRequest(method, wails.FileViewRoute+token, nil))
	return recorder
}

func (fixture *fileViewFixture) token(t *testing.T, name string) string {
	t.Helper()
	view, err := fixture.service.View(fixture.path(name))
	if err != nil || len(view.Token) < 32 {
		t.Fatalf("%s: %+v, %v", name, view, err)
	}
	return view.Token
}

func TestFileViewKinds(t *testing.T) {
	fixture := newFileViewFixture(t)
	cases := map[string]string{
		"notes.md":    wails.FileKindText,
		"report.html": wails.FileKindPage,
		"chart.png":   wails.FileKindImage,
		"invoice.pdf": wails.FileKindPDF,
		"pitch.pptx":  wails.FileKindOther,
		"run.command": wails.FileKindOther,
	}
	for name, want := range cases {
		view, err := fixture.service.View(fixture.path(name))
		if err != nil || view.Kind != want || view.Name != name || view.Path != fixture.path(name) {
			t.Errorf("%s: %+v, %v, want %s", name, view, err, want)
			continue
		}
		served := want == wails.FileKindImage || want == wails.FileKindPDF
		if served != (view.Token != "") {
			t.Errorf("%s: token %q", name, view.Token)
		}
	}
	if view, _ := fixture.service.View(fixture.path("notes.md")); view.Size != int64(len("# Notes")) {
		t.Errorf("size %d", view.Size)
	}
	// The same file keeps its token.
	if again := fixture.token(t, "chart.png"); again != fixture.token(t, "chart.png") {
		t.Error("a new token for the same file")
	}
	// Without views, nothing is served: an image opens in its application.
	bare := wails.NewFilesService(files.Deps{Settings: fixture.settings}, nil)
	if view, err := bare.View(fixture.path("chart.png")); err != nil || view.Kind != wails.FileKindOther || view.Token != "" {
		t.Errorf("without views: %+v, %v", view, err)
	}
}

func TestFileViewOverTheCapIsOpened(t *testing.T) {
	fixture := newFileViewFixture(t)
	large := fixture.path("large.png")
	file, err := os.Create(large)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(imageSignature); err != nil {
		t.Fatal(err)
	}
	// A sparse file: over the cap without writing it.
	if err := file.Truncate(wails.MaxFileViewBytes + 1); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if view, err := fixture.service.View(large); err != nil || view.Kind != wails.FileKindOther || view.Token != "" {
		t.Errorf("over the cap: %+v, %v", view, err)
	}
}

func TestFileViewRefusals(t *testing.T) {
	fixture := newFileViewFixture(t)
	cases := map[string]errcode.Code{
		filepath.Join(fixture.outside, "leak.png"):    errcode.FilesOutsideFolders,
		filepath.Join(fixture.app.Data, "secret.png"): errcode.FilesProtectedZone,
		fixture.path("gone.png"):                      errcode.FilesNotFound,
		fixture.path("folder"):                        errcode.FilesNotFound,
	}
	for path, want := range cases {
		view, err := fixture.service.View(path)
		if coded, ok := errcode.As(err); !ok || coded.Code != want {
			t.Errorf("%s: %+v, %v, want %s", path, view, err, want)
		}
	}
	fixture.narrow()
	if _, err := fixture.service.View(fixture.path("chart.png")); !hasCode(err, errcode.FilesNoFolder) {
		t.Errorf("no folder: %v", err)
	}
}

func TestFileViewServesAnImageAndAPDF(t *testing.T) {
	fixture := newFileViewFixture(t)
	cases := []struct{ name, mediaType, policy, body string }{
		{"chart.png", "image/png", "default-src 'none'; sandbox", imageSignature},
		{"invoice.pdf", "application/pdf", "default-src 'none'", pdfSignature},
	}
	for _, served := range cases {
		answer := fixture.get(http.MethodGet, fixture.token(t, served.name))
		header := answer.Header()
		if answer.Code != http.StatusOK || answer.Body.String() != served.body {
			t.Errorf("%s: %d %q", served.name, answer.Code, answer.Body.String())
		}
		if header.Get("Content-Type") != served.mediaType || header.Get("X-Content-Type-Options") != "nosniff" ||
			header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: headers %v", served.name, header)
		}
		if policies := header.Values("Content-Security-Policy"); len(policies) != 1 || policies[0] != served.policy {
			t.Errorf("%s: policy %q", served.name, policies)
		}
	}
	token := fixture.token(t, "chart.png")
	if answer := fixture.get(http.MethodHead, token); answer.Code != http.StatusOK || answer.Body.Len() != 0 {
		t.Errorf("HEAD: %d %q", answer.Code, answer.Body.String())
	}
	if answer := fixture.get(http.MethodPost, token); answer.Code != http.StatusMethodNotAllowed || answer.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST: %d %v", answer.Code, answer.Header())
	}
	// Read at each request: the file can change.
	if err := os.WriteFile(fixture.path("chart.png"), []byte(imageSignature+" again"), 0o600); err != nil {
		t.Fatal(err)
	}
	if answer := fixture.get(http.MethodGet, token); !bytes.HasSuffix(answer.Body.Bytes(), []byte(" again")) {
		t.Errorf("after a change: %q", answer.Body.String())
	}
}

func TestFileViewNotFound(t *testing.T) {
	fixture := newFileViewFixture(t)
	if answer := fixture.get(http.MethodGet, "unknown"); answer.Code != http.StatusNotFound {
		t.Errorf("unknown token: %d", answer.Code)
	}
	// A file removed after its token.
	removed := fixture.token(t, "invoice.pdf")
	if err := os.Remove(fixture.path("invoice.pdf")); err != nil {
		t.Fatal(err)
	}
	if answer := fixture.get(http.MethodGet, removed); answer.Code != http.StatusNotFound {
		t.Errorf("removed: %d", answer.Code)
	}
	// A file replaced by one that is no longer an image.
	replaced := fixture.token(t, "chart.png")
	if err := os.WriteFile(fixture.path("chart.png"), []byte("<script>alert(1)</script>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if answer := fixture.get(http.MethodGet, replaced); answer.Code != http.StatusNotFound {
		t.Errorf("replaced: %d %q", answer.Code, answer.Body.String())
	}
	// A file outside the folders once they narrowed.
	if err := os.WriteFile(fixture.path("chart.png"), []byte(imageSignature), 0o600); err != nil {
		t.Fatal(err)
	}
	if answer := fixture.get(http.MethodGet, replaced); answer.Code != http.StatusOK {
		t.Fatalf("restored: %d", answer.Code)
	}
	fixture.narrow(fixture.outside)
	if answer := fixture.get(http.MethodGet, replaced); answer.Code != http.StatusNotFound {
		t.Errorf("after narrowing: %d", answer.Code)
	}
}

func TestFileActionsGoThroughTheGuard(t *testing.T) {
	fixture := newFileViewFixture(t)
	if err := fixture.service.Open(fixture.path("pitch.pptx")); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.ShowInFolder(fixture.path("pitch.pptx")); err != nil {
		t.Fatal(err)
	}
	if len(fixture.opened) != 1 || fixture.opened[0] != fixture.path("pitch.pptx") ||
		len(fixture.shown) != 1 || fixture.shown[0] != fixture.path("pitch.pptx") {
		t.Errorf("opened %v, shown %v", fixture.opened, fixture.shown)
	}
	// Never a file outside, in a protected zone or gone.
	for path, want := range map[string]errcode.Code{
		filepath.Join(fixture.outside, "leak.png"):     errcode.FilesOutsideFolders,
		filepath.Join(fixture.app.Data, "secret.html"): errcode.FilesProtectedZone,
		fixture.path("gone.pptx"):                      errcode.FilesNotFound,
	} {
		if err := fixture.service.Open(path); !hasCode(err, want) {
			t.Errorf("open %s: %v, want %s", path, err, want)
		}
		if err := fixture.service.ShowInFolder(path); !hasCode(err, want) {
			t.Errorf("show %s: %v, want %s", path, err, want)
		}
	}
	// Never a program: it is only shown in its folder.
	if err := fixture.service.Open(fixture.path("run.command")); !hasCode(err, errcode.FilesNotOpenable) {
		t.Errorf("a program opened: %v", err)
	}
	if err := fixture.service.ShowInFolder(fixture.path("run.command")); err != nil {
		t.Errorf("show a program: %v", err)
	}
	if len(fixture.opened) != 1 || len(fixture.shown) != 2 {
		t.Errorf("opened %v, shown %v", fixture.opened, fixture.shown)
	}
	idle := wails.NewFilesService(files.Deps{Settings: fixture.settings}, nil)
	if idle.Open(fixture.path("pitch.pptx")) == nil || idle.ShowInFolder(fixture.path("pitch.pptx")) == nil {
		t.Error("no opener, no file manager: the actions must fail")
	}
}
