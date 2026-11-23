package wails_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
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

// pngBytes is the header of a real 2×2 PNG (signature and IHDR, 33
// bytes, under the 64-byte limit of the tests): an image attachment is
// checked from its header when it is registered (E17-8).
var pngBytes = func() []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		panic(err)
	}
	return b.Bytes()[:33]
}()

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

// refusal is the error of the only result of an AttachPaths call.
func refusal(t *testing.T, results []wails.AttachResult, err error) error {
	t.Helper()
	if err != nil {
		return err
	}
	if len(results) != 1 || results[0].Error == nil {
		t.Fatalf("not refused: %+v", results)
	}
	return errcode.New(results[0].Error.Code, flatten(results[0].Error.Params)...)
}

func flatten(params map[string]string) []string {
	out := make([]string, 0, 2*len(params))
	for k, v := range params {
		out = append(out, k, v)
	}
	return out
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

	results, err := wails.AttachPaths(svc, ctx, []string{notes, png}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || results[0].Attachment == nil || results[1].Attachment == nil {
		t.Fatalf("results %+v", results)
	}
	a, b := results[0].Attachment, results[1].Attachment
	if a.Name != "notes.md" || a.Kind != "text" || b.Name != "photo.png" || results[1].Name != "photo.png" ||
		b.Kind != "image" || b.MediaType != "image/png" || b.Size != int64(len(pngBytes)) {
		t.Errorf("infos %+v %+v", a, b)
	}
	if data, err := blobs.Get(ctx, b.ID); err != nil || string(data) != string(pngBytes) {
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
		// The refused file is reported; the others are kept.
		results, err := wails.AttachPaths(svc, ctx, []string{notes, tc.path, png}, nil)
		if err != nil || len(results) != 3 || results[0].Attachment == nil || results[2].Attachment == nil {
			t.Fatalf("%s: %+v, %v", tc.path, results, err)
		}
		r := results[1]
		if r.Attachment != nil || r.Error == nil || r.Name != filepath.Base(tc.path) {
			t.Fatalf("%s: %+v", tc.path, r)
		}
		if string(r.Error.Code) != tc.code || len(r.Error.Params) != len(tc.params) {
			t.Errorf("%s: %s %v", tc.path, r.Error.Code, r.Error.Params)
		}
		for k, v := range tc.params {
			if r.Error.Params[k] != v {
				t.Errorf("%s: %s=%q, want %q", tc.path, k, r.Error.Params[k], v)
			}
		}
	}
	bare := wails.NewChatService(nil, nil, nil, nil, nil)
	if code, _ := sentCodeParams(t, func() error { _, err := wails.AttachPaths(bare, ctx, []string{notes}, nil); return err }()); code != "internal" {
		t.Errorf("without registrar: %s", code)
	}
}

// The count and the total size include the attachments the message already
// holds and the files kept before; they are refused before the file is
// read: an unreadable file over the count is never opened.
func TestAttachPathsChecksTheMessageFirst(t *testing.T) {
	svc, blobs := chatWithAttachments(t, ports.AttachmentLimits{MaxCount: 3, MaxMessageBytes: 10})
	dir := t.TempDir()
	write := func(name string, size int, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(strings.Repeat(name[:1], size)), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	locked := write("locked.txt", 2, 0o000)
	a, b, c := write("a.txt", 2, 0o600), write("b.txt", 6, 0o600), write("c.txt", 2, 0o600)
	ctx := context.Background()
	first, err := wails.AttachPaths(svc, ctx, []string{a}, nil)
	if err != nil || first[0].Attachment == nil {
		t.Fatalf("first: %+v, %v", first, err)
	}
	accepted := []string{first[0].Attachment.ID, "not-registered"}

	results, err := wails.AttachPaths(svc, ctx, []string{b, b, c, locked}, accepted)
	if err != nil || len(results) != 4 {
		t.Fatalf("%+v, %v", results, err)
	}
	want := []struct{ code, param, value string }{
		{"", "", ""},
		{"attachment.message_too_large", "size", "14"},
		{"", "", ""},
		{"attachment.too_many", "count", "4"},
	}
	for i, w := range want {
		r := results[i]
		switch {
		case w.code == "" && r.Attachment == nil:
			t.Errorf("%d refused: %+v", i, r.Error)
		case w.code != "" && (r.Error == nil || string(r.Error.Code) != w.code || r.Error.Params[w.param] != w.value):
			t.Errorf("%d: %+v, want %s %s=%s", i, r.Error, w.code, w.param, w.value)
		}
	}
	if runtime.GOOS == "windows" {
		return // no Unix modes: locked.txt is readable there
	}
	// Within the limits, the same locked file is read, and refused.
	results, err = wails.AttachPaths(svc, ctx, []string{locked}, nil)
	code, params := sentCodeParams(t, refusal(t, results, err))
	if code != "attachment.unreadable" || params["name"] != "locked.txt" {
		t.Errorf("a locked file within the limits: %s %v", code, params)
	}
	if list, _ := blobs.List(ctx); len(list) != 3 {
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
	type outcome struct {
		results []wails.AttachResult
		err     error
	}
	done := make(chan outcome, 1)
	go func() {
		results, err := wails.AttachPaths(svc, context.Background(), []string{fifo}, nil)
		done <- outcome{results, err}
	}()
	select {
	case o := <-done:
		if code, params := sentCodeParams(t, refusal(t, o.results, o.err)); code != "attachment.unreadable" || params["name"] != "pipe" {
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
		results, err := wails.AttachPaths(svc, context.Background(), []string{p}, nil)
		if code, params := sentCodeParams(t, refusal(t, results, err)); code != "files.protected_zone" || params["name"] != filepath.Base(p) {
			t.Errorf("%s: %s %v", p, code, params)
		}
	}
}

// pasted is the attachment of an AttachBytes call, or the code of its
// refusal as an error.
func pasted(ctx context.Context, svc *wails.ChatService, name, mediaType string, data []byte, accepted ...string) (wails.AttachmentInfo, error) {
	r, err := svc.AttachBytes(ctx, name, mediaType, data, accepted)
	switch {
	case err != nil:
		return wails.AttachmentInfo{}, err
	case r.Error != nil:
		return wails.AttachmentInfo{}, errcode.New(r.Error.Code, flatten(r.Error.Params)...)
	case r.Attachment == nil || r.Name != r.Attachment.Name:
		return wails.AttachmentInfo{}, fmt.Errorf("result %+v", r)
	}
	return *r.Attachment, nil
}

func TestAttachBytes(t *testing.T) {
	svc, _ := chatWithAttachments(t, ports.AttachmentLimits{})
	ctx := context.Background()
	info, err := pasted(ctx, svc, "", "image/png", pngBytes)
	if err != nil || info.Name != "pasted.png" || info.Kind != "image" {
		t.Errorf("unnamed paste: %+v, %v", info, err)
	}
	// The declared type is not trusted: the content decides.
	info, err = pasted(ctx, svc, "../clip.txt", "text/plain", pngBytes)
	if err != nil || info.Name != "clip.txt" || info.MediaType != "image/png" {
		t.Errorf("named paste: %+v, %v", info, err)
	}
	info, err = pasted(ctx, svc, "", "application/x-unknown", []byte("hello"))
	if err != nil || info.Name != "pasted" {
		t.Errorf("unknown type: %+v, %v", info, err)
	}
	r, err := svc.AttachBytes(ctx, "x.bin", "", []byte{0, 1, 2}, nil)
	if err != nil || r.Name != "x.bin" || r.Attachment != nil || r.Error == nil || r.Error.Code != "attachment.binary" {
		t.Errorf("unsupported: %+v, %v", r, err)
	}
	bare := wails.NewChatService(nil, nil, nil, nil, nil)
	if code, _ := sentCodeParams(t, func() error { _, err := bare.AttachBytes(ctx, "a.txt", "", []byte("a"), nil); return err }()); code != "internal" {
		t.Errorf("without registrar: %s", code)
	}
}

// A paste counts the attachments the message already holds (E17-6): the
// bytes past a limit are refused in their result, and not stored.
func TestAttachBytesCountsTheAcceptedAttachments(t *testing.T) {
	svc, blobs := chatWithAttachments(t, ports.AttachmentLimits{MaxCount: 2, MaxMessageBytes: 3 << 20})
	ctx := context.Background()
	first, err := pasted(ctx, svc, "a.txt", "", []byte("one\n"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := pasted(ctx, svc, "Pasted image 14:05.png", "image/png", pngBytes, first.ID)
	if err != nil || second.Name != "Pasted image 14:05.png" {
		t.Fatalf("second: %+v, %v", second, err)
	}
	_, err = pasted(ctx, svc, "c.txt", "", []byte("three\n"), first.ID, second.ID)
	if code, params := sentCodeParams(t, err); code != "attachment.too_many" || params["count"] != "3" || params["limit"] != "2" {
		t.Errorf("third: %s %v", code, params)
	}
	big := bytes.Repeat([]byte("a"), 2<<20)
	one, err := pasted(ctx, svc, "one.txt", "", big)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pasted(ctx, svc, "two.txt", "", bytes.Repeat([]byte("b"), 2<<20), one.ID)
	if code, params := sentCodeParams(t, err); code != "attachment.message_too_large" || params["limit"] != "3145728" {
		t.Errorf("total: %s %v", code, params)
	}
	stored, err := blobs.List(ctx)
	if err != nil || len(stored) != 3 {
		t.Errorf("stored %v, %v", stored, err)
	}
	// An id the message does not hold counts for nothing.
	if _, err := pasted(ctx, svc, "d.txt", "", []byte("four\n"), "unknown", first.ID); err != nil {
		t.Errorf("unknown id: %v", err)
	}
}

// The composer applies the threshold of pasted text and the size limits
// itself; a zero setting is the default.
func TestAttachmentLimits(t *testing.T) {
	svc, _ := chatWithAttachments(t, ports.AttachmentLimits{})
	if got := noErr(svc.AttachmentLimits()); got != (wails.AttachmentLimitsView{PasteTextChars: 5000, MaxFileBytes: 32 << 20, MaxMessageBytes: 64 << 20, MaxAudioSeconds: 3600}) {
		t.Errorf("default: %+v", got)
	}
	svc, _ = chatWithAttachments(t, ports.AttachmentLimits{PasteTextChars: 120, MaxFileBytes: 1 << 20, MaxAudioDuration: 2 * time.Minute})
	if got := noErr(svc.AttachmentLimits()); got.PasteTextChars != 120 || got.MaxFileBytes != 1<<20 || got.MaxAudioSeconds != 120 {
		t.Errorf("set: %+v", got)
	}
	if got := noErr(wails.NewChatService(nil, nil, nil, nil, nil).AttachmentLimits()); got.PasteTextChars != 5000 {
		t.Errorf("no settings: %+v", got)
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
	h := wails.AssetMiddleware(wails.AttachmentHandler(failingBlobs{}), nil)(assets)
	if rec := serve(h, http.MethodGet, "/index.html"); rec.Body.String() != "frontend" {
		t.Errorf("assets: %q", rec.Body.String())
	}
	if rec := serve(h, http.MethodGet, wails.AttachmentRoute+"nope"); rec.Code != http.StatusNotFound {
		t.Errorf("attachment: %d", rec.Code)
	}
	if wails.AssetMiddleware(nil, nil) != nil {
		t.Error("a middleware without attachments")
	}
}

func TestTranscriptCarriesAttachments(t *testing.T) {
	att := ports.AttachmentPart{ID: "p", Name: "report.pdf", MediaType: "application/pdf", Size: 12, Kind: ports.AttachmentPDF}
	got := wails.Transcript([]ports.Message{{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{att}}})
	// Available until Open checks the store (E17-7).
	want := wails.AttachmentInfo{ID: "p", Name: "report.pdf", MediaType: "application/pdf", Size: 12, Kind: "pdf", Available: true}
	if len(got) != 1 || got[0].Text != "" || len(got[0].Attachments) != 1 || !reflect.DeepEqual(got[0].Attachments[0], want) {
		t.Errorf("%+v", got)
	}
}

// fakePicker is the native dialog of the tests: it returns paths, or fails.
type fakePicker struct {
	paths []string
	err   error
	calls int
}

func (p *fakePicker) PickFiles(context.Context) ([]string, error) {
	p.calls++
	return p.paths, p.err
}

// noReferences is a conversation store whose messages reference no
// attachment.
type noReferences struct{ ports.ConversationStore }

func (noReferences) AttachmentIDs(context.Context) ([]string, error) { return nil, nil }

func pickingChat(t *testing.T, limits ports.AttachmentLimits, picker wails.FilePicker) (*wails.ChatService, *attachmentfs.Store, *[]any) {
	t.Helper()
	blobs := attachmentfs.New(filepath.Join(t.TempDir(), "attachments"))
	keeper := attachment.NewKeeper(noReferences{}, blobs, func() ports.AttachmentLimits { return limits })
	var emitted []any
	emit := func(name string, data any) {
		if name == wails.PickingEvent {
			emitted = append(emitted, data)
		}
	}
	settings := func() ports.Settings { return ports.Settings{Attachments: limits} }
	svc := wails.NewChatService(nil, nil, keeper, nil, settings, wails.WithFilePicker(picker, emit))
	return svc, blobs, &emitted
}

func TestPickFiles(t *testing.T) {
	dir := t.TempDir()
	png, notes, bin := filepath.Join(dir, "photo.png"), filepath.Join(dir, "notes.md"), filepath.Join(dir, "data.bin")
	_ = os.WriteFile(png, pngBytes, 0o600)
	_ = os.WriteFile(notes, []byte("# Notes"), 0o600)
	_ = os.WriteFile(bin, []byte{0, 1, 2}, 0o600)
	picker := &fakePicker{paths: []string{png, bin, notes}}
	svc, blobs, emitted := pickingChat(t, ports.AttachmentLimits{}, picker)
	ctx := context.Background()

	results, err := svc.PickFiles(ctx, "b1", nil)
	if err != nil || len(results) != 3 {
		t.Fatalf("%+v, %v", results, err)
	}
	if results[0].Attachment == nil || results[0].Attachment.Kind != "image" || results[2].Attachment == nil ||
		results[1].Error == nil || results[1].Error.Code != "attachment.binary" || results[1].Name != "data.bin" {
		t.Errorf("results %+v", results)
	}
	if len(*emitted) != 1 {
		t.Fatalf("emitted %v", *emitted)
	}
	if p, ok := (*emitted)[0].(wails.Picking); !ok || p.Batch != "b1" || strings.Join(p.Names, ",") != "photo.png,data.bin,notes.md" {
		t.Errorf("picking %+v", (*emitted)[0])
	}
	if list, _ := blobs.List(ctx); len(list) != 2 {
		t.Errorf("stored %v", list)
	}

	// Cancelled: no result, no event.
	picker.paths = nil
	if results, err := svc.PickFiles(ctx, "b2", nil); err != nil || len(results) != 0 || len(*emitted) != 1 {
		t.Errorf("cancelled: %+v, %v, %v", results, err, *emitted)
	}
	picker.err = errors.New("no window")
	if code, _ := sentCodeParams(t, func() error { _, err := svc.PickFiles(ctx, "b3", nil); return err }()); code != "internal" {
		t.Errorf("dialog failure: %s", code)
	}
	bare := wails.NewChatService(nil, nil, nil, nil, nil)
	if code, _ := sentCodeParams(t, func() error { _, err := bare.PickFiles(ctx, "b4", nil); return err }()); code != "internal" {
		t.Errorf("without picker: %s", code)
	}
}

// The ids the composer already holds count: the picked files over the
// limit are refused one by one, in pick order.
func TestPickFilesCountsTheAccepted(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
		p := filepath.Join(dir, n)
		_ = os.WriteFile(p, []byte(n), 0o600)
		paths = append(paths, p)
	}
	picker := &fakePicker{paths: paths[:1]}
	svc, _, _ := pickingChat(t, ports.AttachmentLimits{MaxCount: 2}, picker)
	ctx := context.Background()
	first, err := svc.PickFiles(ctx, "b1", nil)
	if err != nil || first[0].Attachment == nil {
		t.Fatalf("%+v, %v", first, err)
	}
	picker.paths = paths[1:]
	results, err := svc.PickFiles(ctx, "b2", []string{first[0].Attachment.ID})
	if err != nil || len(results) != 2 || results[0].Attachment == nil || results[1].Error == nil ||
		results[1].Error.Code != "attachment.too_many" || results[1].Error.Params["count"] != "3" || results[1].Error.Params["limit"] != "2" {
		t.Errorf("%+v, %v", results, err)
	}
}

func TestRemoveAttachment(t *testing.T) {
	dir := t.TempDir()
	png := filepath.Join(dir, "photo.png")
	_ = os.WriteFile(png, pngBytes, 0o600)
	svc, blobs, _ := pickingChat(t, ports.AttachmentLimits{}, &fakePicker{paths: []string{png}})
	ctx := context.Background()
	results, err := svc.PickFiles(ctx, "b1", nil)
	if err != nil || results[0].Attachment == nil {
		t.Fatalf("%+v, %v", results, err)
	}
	id := results[0].Attachment.ID
	if err := svc.RemoveAttachment(ctx, id, "photo.png"); err != nil {
		t.Fatal(err)
	}
	if _, err := blobs.Get(ctx, id); !errors.Is(err, ports.ErrAttachmentNotFound) {
		t.Errorf("the blob of a removed attachment: %v", err)
	}
	if err := svc.RemoveAttachment(ctx, id, "photo.png"); err != nil {
		t.Errorf("removed twice: %v", err)
	}
	bare := wails.NewChatService(nil, nil, nil, nil, nil)
	if code, _ := sentCodeParams(t, bare.RemoveAttachment(ctx, id, "photo.png")); code != "internal" {
		t.Errorf("without registrar: %s", code)
	}
}
