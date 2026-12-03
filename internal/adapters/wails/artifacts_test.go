package wails_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// artifactFixture is an artifacts folder holding page.html, an allowed
// folder, a folder outside, and the application's own folders.
type artifactFixture struct {
	artifacts, allowed, outside string
	app                         appdirs.Dirs
	opened, shown               []string
	service                     *wails.ArtifactService
}

type recordingOpener struct{ fixture *artifactFixture }

func (opener recordingOpener) OpenFile(path string) error {
	opener.fixture.opened = append(opener.fixture.opened, path)
	return nil
}

func (opener recordingOpener) OpenFileManager(path string, selectFile bool) error {
	if !selectFile {
		return errors.New("the file is not selected")
	}
	opener.fixture.shown = append(opener.fixture.shown, path)
	return nil
}

func newArtifactFixture(t *testing.T) *artifactFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fixture := &artifactFixture{
		artifacts: filepath.Join(root, "Documents", "Kleia"),
		allowed:   filepath.Join(root, "Projects"),
		outside:   filepath.Join(root, "outside"),
		app:       appdirs.In(filepath.Join(root, "Projects", "app")),
	}
	for _, folder := range []string{fixture.artifacts, fixture.allowed, fixture.outside, fixture.app.Data} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for path, content := range map[string]string{
		filepath.Join(fixture.artifacts, "page.html"):  "<p>one</p>",
		filepath.Join(fixture.artifacts, "notes.txt"):  "text",
		filepath.Join(fixture.artifacts, "tool.sh"):    "#!/bin/sh",
		filepath.Join(fixture.allowed, "budget.xlsx"):  "xlsx",
		filepath.Join(fixture.outside, "leak.html"):    "<p>leak</p>",
		filepath.Join(fixture.app.Data, "secret.html"): "<p>secret</p>",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	settings := ports.Settings{AllowedFolders: []string{fixture.allowed}, ArtifactsFolder: fixture.artifacts}
	opener := recordingOpener{fixture}
	fixture.service = wails.NewArtifactService(wails.ArtifactDeps{
		Settings:  func() ports.Settings { return settings },
		Protected: fixture.app.Protected(),
		Opener:    opener,
		Files:     opener,
	})
	return fixture
}

func (fixture *artifactFixture) get(t *testing.T, method, token string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	wails.ArtifactViewHandler(fixture.service).ServeHTTP(recorder, httptest.NewRequest(method, wails.ArtifactViewRoute+token, nil))
	return recorder
}

func TestArtifactViewServesThePageUnderItsPolicy(t *testing.T) {
	fixture := newArtifactFixture(t)
	page := filepath.Join(fixture.artifacts, "page.html")
	token, err := fixture.service.ViewToken(page)
	if err != nil || len(token) < 32 {
		t.Fatalf("token %q, %v", token, err)
	}
	if again, err := fixture.service.ViewToken(page); err != nil || again != token {
		t.Errorf("the same page has another token: %q, %v", again, err)
	}
	answer := fixture.get(t, http.MethodGet, token)
	want := "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval' blob: data:; style-src 'unsafe-inline' data:; img-src data: blob:; font-src data:; media-src data: blob:; connect-src 'none'; frame-src 'none'; form-action 'none'; base-uri 'none'"
	if got := answer.Header().Values("Content-Security-Policy"); len(got) != 1 || got[0] != want {
		t.Errorf("policy %q", got)
	}
	if answer.Code != http.StatusOK || answer.Body.String() != "<p>one</p>" || answer.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("answer %d %q %v", answer.Code, answer.Body.String(), answer.Header())
	}
	// Read at request time: a reload shows the file as it is now.
	if err := os.WriteFile(page, []byte("<p>two</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if answer := fixture.get(t, http.MethodGet, token); answer.Body.String() != "<p>two</p>" {
		t.Errorf("after a change: %q", answer.Body.String())
	}
	if answer := fixture.get(t, http.MethodHead, token); answer.Code != http.StatusOK || answer.Body.Len() != 0 {
		t.Errorf("HEAD: %d %q", answer.Code, answer.Body.String())
	}
	if answer := fixture.get(t, http.MethodPost, token); answer.Code != http.StatusMethodNotAllowed || answer.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST: %d %v", answer.Code, answer.Header())
	}
	if answer := fixture.get(t, http.MethodGet, "unknown"); answer.Code != http.StatusNotFound {
		t.Errorf("unknown token: %d", answer.Code)
	}
	// A page gone since its token is not found.
	if err := os.Remove(page); err != nil {
		t.Fatal(err)
	}
	if answer := fixture.get(t, http.MethodGet, token); answer.Code != http.StatusNotFound {
		t.Errorf("a page gone: %d", answer.Code)
	}
}

func TestViewTokenRefusals(t *testing.T) {
	fixture := newArtifactFixture(t)
	cases := map[string]errcode.Code{
		filepath.Join(fixture.outside, "leak.html"):    errcode.FilesOutsideFolders,
		filepath.Join(fixture.app.Data, "secret.html"): errcode.FilesProtectedZone,
		filepath.Join(fixture.artifacts, "gone.html"):  errcode.FilesNotFound,
		filepath.Join(fixture.artifacts, "notes.txt"):  errcode.ArtifactUnsupportedKind,
		filepath.Join(fixture.allowed, "budget.xlsx"):  errcode.ArtifactUnsupportedKind,
		fixture.artifacts: errcode.ArtifactUnsupportedKind,
	}
	for path, want := range cases {
		token, err := fixture.service.ViewToken(path)
		if coded, ok := errcode.As(err); !ok || coded.Code != want {
			t.Errorf("%s: token %q, %v, want %s", path, token, err, want)
		}
	}
}

func TestArtifactCardActions(t *testing.T) {
	fixture := newArtifactFixture(t)
	page := filepath.Join(fixture.artifacts, "page.html")
	if status := fixture.service.Status(page); !status.Exists || status.Size != int64(len("<p>one</p>")) {
		t.Errorf("status %+v", status)
	}
	for _, path := range []string{filepath.Join(fixture.artifacts, "gone.html"), filepath.Join(fixture.outside, "leak.html"), fixture.artifacts} {
		if status := fixture.service.Status(path); status.Exists {
			t.Errorf("%s: %+v", path, status)
		}
	}
	if err := fixture.service.Open(page); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.ShowInFolder(filepath.Join(fixture.allowed, "budget.xlsx")); err != nil {
		t.Fatal(err)
	}
	if len(fixture.opened) != 1 || fixture.opened[0] != page || len(fixture.shown) != 1 {
		t.Errorf("opened %v, shown %v", fixture.opened, fixture.shown)
	}
	// Never a program, nor a file outside.
	for _, path := range []string{filepath.Join(fixture.artifacts, "tool.sh"), filepath.Join(fixture.outside, "leak.html")} {
		if err := fixture.service.Open(path); err == nil {
			t.Errorf("%s opened", path)
		}
		if err := fixture.service.ShowInFolder(path); err == nil {
			t.Errorf("%s shown", path)
		}
	}
	idle := wails.NewArtifactService(wails.ArtifactDeps{})
	if idle.Open(page) == nil || idle.ShowInFolder(page) == nil {
		t.Error("no opener, no file manager: the actions must fail")
	}
}
