package wails_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/attachmentfs"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

var pngBytes = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR kleia png")

// protectedZone is Kleia's own folder in the tests of chatWithAttachments.
var protectedZone string

func chatWithAttachments(t *testing.T, limits ports.AttachmentLimits) (*wails.ChatService, *attachmentfs.Store) {
	t.Helper()
	protectedZone = filepath.Join(t.TempDir(), "Kleia")
	protected := []string{protectedZone}
	blobs := attachmentfs.New(filepath.Join(protectedZone, "attachments"))
	keeper := attachment.NewKeeper(nil, blobs, func() ports.AttachmentLimits { return limits })
	return wails.NewChatService(nil, nil, keeper, protected, func() ports.Settings { return ports.Settings{Attachments: limits} }), blobs
}

func sentCodeParams(t *testing.T, err error) (string, map[string]string) {
	t.Helper()
	coded, ok := errcode.As(err)
	if !ok {
		t.Fatalf("not a coded error: %v", err)
	}
	return string(coded.Code), coded.Params
}

func TestAttachPaths(t *testing.T) {
	svc, blobs := chatWithAttachments(t, ports.AttachmentLimits{MaxFileBytes: 64})
	dir := t.TempDir()
	png := filepath.Join(dir, "photo.png")
	notes := filepath.Join(dir, "notes.md")
	big := filepath.Join(dir, "big.txt")
	_ = os.WriteFile(png, pngBytes, 0o600)
	_ = os.WriteFile(notes, []byte("# Notes"), 0o600)
	_ = os.WriteFile(big, []byte(strings.Repeat("a", 65)), 0o600)
	ctx := context.Background()

	infos, err := svc.AttachPaths(ctx, []string{notes, png})
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 2 || infos[0].Name != "notes.md" || infos[0].Kind != "text" || infos[1].Name != "photo.png" ||
		infos[1].Kind != "image" || infos[1].MediaType != "image/png" || infos[1].Size != int64(len(pngBytes)) {
		t.Errorf("infos %+v", infos)
	}
	if data, err := blobs.Get(ctx, infos[1].ID); err != nil || string(data) != string(pngBytes) {
		t.Errorf("blob %q, %v", data, err)
	}

	for _, tc := range []struct {
		path, code string
		params     map[string]string
	}{
		{dir, "attachment.is_directory", map[string]string{"name": filepath.Base(dir)}},
		{filepath.Join(dir, "gone.txt"), "attachment.unreadable", map[string]string{"name": "gone.txt"}},
		{big, "attachment.too_large", map[string]string{"name": "big.txt", "size": "65", "limit": "64"}},
	} {
		_, err := svc.AttachPaths(ctx, []string{notes, tc.path})
		code, params := sentCodeParams(t, err)
		if code != tc.code || len(params) != len(tc.params) {
			t.Errorf("%s: %s %v", tc.path, code, params)
		}
		for k, v := range tc.params {
			if params[k] != v {
				t.Errorf("%s: %s=%q, want %q", tc.path, k, params[k], v)
			}
		}
	}
}

// The count and the total size are refused before any file is read: an
// unreadable file in the batch is never opened.
func TestAttachPathsChecksTheMessageFirst(t *testing.T) {
	svc, blobs := chatWithAttachments(t, ports.AttachmentLimits{MaxCount: 2, MaxMessageBytes: 10})
	dir := t.TempDir()
	write := func(name string, size int, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(strings.Repeat("a", size)), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	locked := write("locked.txt", 2, 0o000)
	a, b := write("a.txt", 6, 0o600), write("b.txt", 6, 0o600)
	ctx := context.Background()
	if code, params := sentCodeParams(t, func() error { _, err := svc.AttachPaths(ctx, []string{a, b, locked}); return err }()); code != "attachment.too_many" || params["count"] != "3" {
		t.Errorf("count: %s %v", code, params)
	}
	// Within the limits, the same file is read, and refused.
	if code, params := sentCodeParams(t, func() error { _, err := svc.AttachPaths(ctx, []string{a, locked}); return err }()); code != "attachment.unreadable" || params["name"] != "locked.txt" {
		t.Errorf("a locked file within the limits: %s %v", code, params)
	}
	if code, params := sentCodeParams(t, func() error { _, err := svc.AttachPaths(ctx, []string{b, a}); return err }()); code != "attachment.message_too_large" || params["size"] != "12" {
		t.Errorf("total: %s %v", code, params)
	}
	if list, _ := blobs.List(ctx); len(list) != 0 {
		t.Errorf("stored %v", list)
	}
}

// A FIFO is refused without being opened: opening it would block.
func TestAttachPathsRefusesWhatIsNotAFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no FIFO on Windows")
	}
	svc, _ := chatWithAttachments(t, ports.AttachmentLimits{})
	fifo := filepath.Join(t.TempDir(), "pipe")
	if err := mkfifo(fifo); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := svc.AttachPaths(context.Background(), []string{fifo}); done <- err }()
	select {
	case err := <-done:
		if code, params := sentCodeParams(t, err); code != "attachment.unreadable" || params["name"] != "pipe" {
			t.Errorf("fifo: %s %v", code, params)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the FIFO was opened")
	}
}

// Kleia's own folders are never attached, whatever the path.
func TestAttachPathsRefusesProtectedZones(t *testing.T) {
	svc, _ := chatWithAttachments(t, ports.AttachmentLimits{})
	config := filepath.Join(protectedZone, "config.yaml")
	if err := os.MkdirAll(protectedZone, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte("version: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "innocent.yaml")
	if err := os.Symlink(config, link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{config, link} {
		_, err := svc.AttachPaths(context.Background(), []string{p})
		if code, params := sentCodeParams(t, err); code != "files.protected_zone" || params["name"] != filepath.Base(p) {
			t.Errorf("%s: %s %v", p, code, params)
		}
	}
}

func TestAttachBytes(t *testing.T) {
	svc, _ := chatWithAttachments(t, ports.AttachmentLimits{})
	ctx := context.Background()
	info, err := svc.AttachBytes(ctx, "", "image/png", pngBytes)
	if err != nil || info.Name != "pasted.png" || info.Kind != "image" {
		t.Errorf("unnamed paste: %+v, %v", info, err)
	}
	// The declared type is not trusted: the content decides.
	info, err = svc.AttachBytes(ctx, "../clip.txt", "text/plain", pngBytes)
	if err != nil || info.Name != "clip.txt" || info.MediaType != "image/png" {
		t.Errorf("named paste: %+v, %v", info, err)
	}
	info, err = svc.AttachBytes(ctx, "", "application/x-unknown", []byte("hello"))
	if err != nil || info.Name != "pasted" {
		t.Errorf("unknown type: %+v, %v", info, err)
	}
	if code, _ := sentCodeParams(t, func() error { _, err := svc.AttachBytes(ctx, "x.bin", "", []byte{0, 1, 2}); return err }()); code != "attachment.unsupported_type" {
		t.Errorf("unsupported: %s", code)
	}
	bare := wails.NewChatService(nil, nil, nil, nil, nil)
	if code, _ := sentCodeParams(t, func() error { _, err := bare.AttachBytes(ctx, "a.txt", "", []byte("a")); return err }()); code != "internal" {
		t.Errorf("without registrar: %s", code)
	}
}

type failingBlobs struct{}

func (failingBlobs) Get(context.Context, string) ([]byte, error) {
	return nil, errors.New("disk failure")
}

func serve(h http.Handler, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, target, nil))
	return rec
}

func TestAttachmentHandler(t *testing.T) {
	blobs := attachmentfs.New(filepath.Join(t.TempDir(), "attachments"))
	ctx := context.Background()
	img, _ := blobs.Put(ctx, pngBytes)
	pdf, _ := blobs.Put(ctx, []byte("%PDF-1.7\n%%EOF\n"))
	h := wails.AttachmentHandler(blobs)

	rec := serve(h, http.MethodGet, wails.AttachmentRoute+img+"?name=holiday%3B%20photo.png")
	if rec.Code != http.StatusOK || rec.Body.String() != string(pngBytes) {
		t.Fatalf("image: %d %q", rec.Code, rec.Body.String())
	}
	hd := rec.Header()
	if hd.Get("Content-Type") != "image/png" || hd.Get("X-Content-Type-Options") != "nosniff" ||
		hd.Get("Content-Disposition") != "inline; filename*=UTF-8''holiday%3B%20photo.png" || hd.Get("Content-Security-Policy") != "" {
		t.Errorf("image headers %v", hd)
	}
	rec = serve(h, http.MethodHead, wails.AttachmentRoute+pdf)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/pdf" ||
		!strings.Contains(rec.Header().Get("Content-Security-Policy"), "sandbox") ||
		rec.Header().Get("Content-Disposition") != "inline; filename*=UTF-8''"+pdf {
		t.Errorf("pdf: %d %v", rec.Code, rec.Header())
	}

	// A name never breaks out of the header: CR, LF and quotes are encoded.
	rec = serve(h, http.MethodGet, wails.AttachmentRoute+img+"?name=a%0D%0ASet-Cookie:%20x%22.png")
	if got := rec.Header().Get("Content-Disposition"); got != "inline; filename*=UTF-8''a%0D%0ASet-Cookie%3A%20x%22.png" || rec.Header().Get("Set-Cookie") != "" {
		t.Errorf("encoded name %q, headers %v", got, rec.Header())
	}

	for _, target := range []string{
		wails.AttachmentRoute + strings.Repeat("0", 64), // well formed, not stored
		wails.AttachmentRoute + "../config.yaml",
		wails.AttachmentRoute + img[:2] + "/" + img,
		wails.AttachmentRoute,
		"/elsewhere/" + img,
	} {
		if rec := serve(h, http.MethodGet, target); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", target, rec.Code)
		}
	}
	if rec := serve(h, http.MethodPost, wails.AttachmentRoute+img); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("post: %d", rec.Code)
	}
	if rec := serve(wails.AttachmentHandler(failingBlobs{}), http.MethodGet, wails.AttachmentRoute+img); rec.Code != http.StatusInternalServerError {
		t.Errorf("store failure: %d", rec.Code)
	}
}

func TestAttachmentMiddleware(t *testing.T) {
	assets := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("frontend")) })
	h := wails.AssetMiddleware(wails.AttachmentHandler(failingBlobs{}))(assets)
	if rec := serve(h, http.MethodGet, "/index.html"); rec.Body.String() != "frontend" {
		t.Errorf("assets: %q", rec.Body.String())
	}
	if rec := serve(h, http.MethodGet, wails.AttachmentRoute+"nope"); rec.Code != http.StatusNotFound {
		t.Errorf("attachment: %d", rec.Code)
	}
	if wails.AssetMiddleware(nil) != nil {
		t.Error("a middleware without attachments")
	}
}

func TestTranscriptCarriesAttachments(t *testing.T) {
	att := ports.AttachmentPart{ID: "p", Name: "report.pdf", MediaType: "application/pdf", Size: 12, Kind: ports.AttachmentPDF}
	got := wails.Transcript([]ports.Message{{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{att}}})
	want := wails.AttachmentInfo{ID: "p", Name: "report.pdf", MediaType: "application/pdf", Size: 12, Kind: "pdf"}
	if len(got) != 1 || got[0].Text != "" || len(got[0].Attachments) != 1 || got[0].Attachments[0] != want {
		t.Errorf("%+v", got)
	}
}
