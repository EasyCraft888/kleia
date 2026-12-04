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
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, image.NewNRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		panic(err)
	}
	return buffer.Bytes()[:33]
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

func sentCodeParameters(t *testing.T, err error) (string, map[string]string) {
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

func flatten(parameters map[string]string) []string {
	out := make([]string, 0, 2*len(parameters))
	for key, value := range parameters {
		out = append(out, key, value)
	}
	return out
}

func TestAttachPaths(t *testing.T) {
	service, blobs := chatWithAttachments(t, ports.AttachmentLimits{MaxFileBytes: 64})
	directory := t.TempDir()
	png := filepath.Join(directory, "photo.png")
	notes := filepath.Join(directory, "notes.md")
	big := filepath.Join(directory, "big.txt")
	_ = os.WriteFile(png, pngBytes, 0o600)
	_ = os.WriteFile(notes, []byte("# Notes"), 0o600)
	_ = os.WriteFile(big, []byte(strings.Repeat("a", 65)), 0o600)
	ctx := context.Background()

	results, err := service.AttachPaths(ctx, []string{notes, png}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || results[0].Attachment == nil || results[1].Attachment == nil {
		t.Fatalf("results %+v", results)
	}
	first, second := results[0].Attachment, results[1].Attachment
	if first.Name != "notes.md" || first.Kind != "text" || second.Name != "photo.png" || results[1].Name != "photo.png" ||
		second.Kind != "image" || second.MediaType != "image/png" || second.Size != int64(len(pngBytes)) {
		t.Errorf("infos %+v %+v", first, second)
	}
	if data, err := blobs.Get(ctx, second.ID); err != nil || string(data) != string(pngBytes) {
		t.Errorf("blob %q, %v", data, err)
	}

	for _, testCase := range []struct {
		path, code string
		parameters map[string]string
	}{
		{directory, "attachment.is_directory", map[string]string{"name": filepath.Base(directory)}},
		{filepath.Join(directory, "gone.txt"), "attachment.unreadable", map[string]string{"name": "gone.txt"}},
		{big, "attachment.too_large", map[string]string{"name": "big.txt", "size": "65", "limit": "64"}},
	} {
		// The refused file is reported; the others are kept.
		results, err := service.AttachPaths(ctx, []string{notes, testCase.path, png}, nil)
		if err != nil || len(results) != 3 || results[0].Attachment == nil || results[2].Attachment == nil {
			t.Fatalf("%s: %+v, %v", testCase.path, results, err)
		}
		result := results[1]
		if result.Attachment != nil || result.Error == nil || result.Name != filepath.Base(testCase.path) {
			t.Fatalf("%s: %+v", testCase.path, result)
		}
		if string(result.Error.Code) != testCase.code || len(result.Error.Params) != len(testCase.parameters) {
			t.Errorf("%s: %s %v", testCase.path, result.Error.Code, result.Error.Params)
		}
		for key, value := range testCase.parameters {
			if result.Error.Params[key] != value {
				t.Errorf("%s: %s=%q, want %q", testCase.path, key, result.Error.Params[key], value)
			}
		}
	}
	bare := wails.NewChatService(nil, nil, nil, nil, nil)
	if code, _ := sentCodeParameters(t, func() error { _, err := bare.AttachPaths(ctx, []string{notes}, nil); return err }()); code != "internal" {
		t.Errorf("without registrar: %s", code)
	}
}

// The count and the total size include the attachments the message already
// holds and the files kept before; they are refused before the file is
// read: an unreadable file over the count is never opened.
func TestAttachPathsChecksTheMessageFirst(t *testing.T) {
	service, blobs := chatWithAttachments(t, ports.AttachmentLimits{MaxCount: 3, MaxMessageBytes: 10})
	directory := t.TempDir()
	write := func(name string, size int, mode os.FileMode) string {
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, []byte(strings.Repeat(name[:1], size)), mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	locked := write("locked.txt", 2, 0o000)
	firstPath, secondPath, thirdPath := write("a.txt", 2, 0o600), write("b.txt", 6, 0o600), write("c.txt", 2, 0o600)
	ctx := context.Background()
	first, err := service.AttachPaths(ctx, []string{firstPath}, nil)
	if err != nil || first[0].Attachment == nil {
		t.Fatalf("first: %+v, %v", first, err)
	}
	accepted := []string{first[0].Attachment.ID, "not-registered"}

	results, err := service.AttachPaths(ctx, []string{secondPath, secondPath, thirdPath, locked}, accepted)
	if err != nil || len(results) != 4 {
		t.Fatalf("%+v, %v", results, err)
	}
	want := []struct{ code, param, value string }{
		{"", "", ""},
		{"attachment.message_too_large", "size", "14"},
		{"", "", ""},
		{"attachment.too_many", "count", "4"},
	}
	for i, expected := range want {
		result := results[i]
		switch {
		case expected.code == "" && result.Attachment == nil:
			t.Errorf("%d refused: %+v", i, result.Error)
		case expected.code != "" && (result.Error == nil || string(result.Error.Code) != expected.code || result.Error.Params[expected.param] != expected.value):
			t.Errorf("%d: %+v, want %s %s=%s", i, result.Error, expected.code, expected.param, expected.value)
		}
	}
	if runtime.GOOS == "windows" {
		return // no Unix modes: locked.txt is readable there
	}
	// Within the limits, the same locked file is read, and refused.
	results, err = service.AttachPaths(ctx, []string{locked}, nil)
	code, parameters := sentCodeParameters(t, refusal(t, results, err))
	if code != "attachment.unreadable" || parameters["name"] != "locked.txt" {
		t.Errorf("a locked file within the limits: %s %v", code, parameters)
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
	service, _ := chatWithAttachments(t, ports.AttachmentLimits{})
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
		results, err := service.AttachPaths(context.Background(), []string{fifo}, nil)
		done <- outcome{results, err}
	}()
	select {
	case result := <-done:
		if code, parameters := sentCodeParameters(t, refusal(t, result.results, result.err)); code != "attachment.unreadable" || parameters["name"] != "pipe" {
			t.Errorf("fifo: %s %v", code, parameters)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the FIFO was opened")
	}
}

// Kleia's own folders are never attached, whatever the path.
func TestAttachPathsRefusesProtectedZones(t *testing.T) {
	service, _ := chatWithAttachments(t, ports.AttachmentLimits{})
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
	for _, path := range []string{config, link} {
		results, err := service.AttachPaths(context.Background(), []string{path}, nil)
		if code, parameters := sentCodeParameters(t, refusal(t, results, err)); code != "files.protected_zone" || parameters["name"] != filepath.Base(path) {
			t.Errorf("%s: %s %v", path, code, parameters)
		}
	}
}

// pasted is the attachment of an AttachBytes call, or the code of its
// refusal as an error.
func pasted(ctx context.Context, service *wails.ChatService, name, mediaType string, data []byte, accepted ...string) (wails.AttachmentInfo, error) {
	result, err := service.AttachBytes(ctx, name, mediaType, data, accepted)
	switch {
	case err != nil:
		return wails.AttachmentInfo{}, err
	case result.Error != nil:
		return wails.AttachmentInfo{}, errcode.New(result.Error.Code, flatten(result.Error.Params)...)
	case result.Attachment == nil || result.Name != result.Attachment.Name:
		return wails.AttachmentInfo{}, fmt.Errorf("result %+v", result)
	}
	return *result.Attachment, nil
}

func TestAttachBytes(t *testing.T) {
	service, _ := chatWithAttachments(t, ports.AttachmentLimits{})
	ctx := context.Background()
	info, err := pasted(ctx, service, "", "image/png", pngBytes)
	if err != nil || info.Name != "pasted.png" || info.Kind != "image" {
		t.Errorf("unnamed paste: %+v, %v", info, err)
	}
	// The declared type is not trusted: the content decides.
	info, err = pasted(ctx, service, "../clip.txt", "text/plain", pngBytes)
	if err != nil || info.Name != "clip.txt" || info.MediaType != "image/png" {
		t.Errorf("named paste: %+v, %v", info, err)
	}
	info, err = pasted(ctx, service, "", "application/x-unknown", []byte("hello"))
	if err != nil || info.Name != "pasted" {
		t.Errorf("unknown type: %+v, %v", info, err)
	}
	result, err := service.AttachBytes(ctx, "x.bin", "", []byte{0, 1, 2}, nil)
	if err != nil || result.Name != "x.bin" || result.Attachment != nil || result.Error == nil || result.Error.Code != "attachment.binary" {
		t.Errorf("unsupported: %+v, %v", result, err)
	}
	bare := wails.NewChatService(nil, nil, nil, nil, nil)
	if code, _ := sentCodeParameters(t, func() error { _, err := bare.AttachBytes(ctx, "a.txt", "", []byte("a"), nil); return err }()); code != "internal" {
		t.Errorf("without registrar: %s", code)
	}
}

// A paste counts the attachments the message already holds (E17-6): the
// bytes past a limit are refused in their result, and not stored.
func TestAttachBytesCountsTheAcceptedAttachments(t *testing.T) {
	service, blobs := chatWithAttachments(t, ports.AttachmentLimits{MaxCount: 2, MaxMessageBytes: 3 << 20})
	ctx := context.Background()
	first, err := pasted(ctx, service, "a.txt", "", []byte("one\n"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := pasted(ctx, service, "Pasted image 14:05.png", "image/png", pngBytes, first.ID)
	if err != nil || second.Name != "Pasted image 14:05.png" {
		t.Fatalf("second: %+v, %v", second, err)
	}
	_, err = pasted(ctx, service, "c.txt", "", []byte("three\n"), first.ID, second.ID)
	if code, parameters := sentCodeParameters(t, err); code != "attachment.too_many" || parameters["count"] != "3" || parameters["limit"] != "2" {
		t.Errorf("third: %s %v", code, parameters)
	}
	big := bytes.Repeat([]byte("a"), 2<<20)
	one, err := pasted(ctx, service, "one.txt", "", big)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pasted(ctx, service, "two.txt", "", bytes.Repeat([]byte("b"), 2<<20), one.ID)
	if code, parameters := sentCodeParameters(t, err); code != "attachment.message_too_large" || parameters["limit"] != "3145728" {
		t.Errorf("total: %s %v", code, parameters)
	}
	stored, err := blobs.List(ctx)
	if err != nil || len(stored) != 3 {
		t.Errorf("stored %v, %v", stored, err)
	}
	// An id the message does not hold counts for nothing.
	if _, err := pasted(ctx, service, "d.txt", "", []byte("four\n"), "unknown", first.ID); err != nil {
		t.Errorf("unknown id: %v", err)
	}
}

// The composer applies the threshold of pasted text and the size limits
// itself; a zero setting is the default.
func TestAttachmentLimits(t *testing.T) {
	service, _ := chatWithAttachments(t, ports.AttachmentLimits{})
	if got := service.AttachmentLimits(); got != (wails.AttachmentLimitsView{PasteTextChars: 5000, MaxFileBytes: 32 << 20, MaxMessageBytes: 64 << 20, MaxAudioSeconds: 3600}) {
		t.Errorf("default: %+v", got)
	}
	service, _ = chatWithAttachments(t, ports.AttachmentLimits{PasteTextChars: 120, MaxFileBytes: 1 << 20, MaxAudioDuration: 2 * time.Minute})
	if got := service.AttachmentLimits(); got.PasteTextChars != 120 || got.MaxFileBytes != 1<<20 || got.MaxAudioSeconds != 120 {
		t.Errorf("set: %+v", got)
	}
	if got := wails.NewChatService(nil, nil, nil, nil, nil).AttachmentLimits(); got.PasteTextChars != 5000 {
		t.Errorf("no settings: %+v", got)
	}
}

type failingBlobs struct{}

func (failingBlobs) Get(context.Context, string) ([]byte, error) {
	return nil, errors.New("disk failure")
}

func serve(handler http.Handler, method, target string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequestWithContext(context.Background(), method, target, nil))
	return recorder
}

func TestAttachmentHandler(t *testing.T) {
	blobs := attachmentfs.New(filepath.Join(t.TempDir(), "attachments"))
	ctx := context.Background()
	imageID, _ := blobs.Put(ctx, pngBytes)
	pdf, _ := blobs.Put(ctx, []byte("%PDF-1.7\n%%EOF\n"))
	handler := wails.AttachmentHandler(blobs)

	recorder := serve(handler, http.MethodGet, wails.AttachmentRoute+imageID+"?name=holiday%3B%20photo.png")
	if recorder.Code != http.StatusOK || recorder.Body.String() != string(pngBytes) {
		t.Fatalf("image: %d %q", recorder.Code, recorder.Body.String())
	}
	header := recorder.Header()
	if header.Get("Content-Type") != "image/png" || header.Get("X-Content-Type-Options") != "nosniff" ||
		header.Get("Content-Disposition") != "inline; filename*=UTF-8''holiday%3B%20photo.png" || header.Get("Content-Security-Policy") != "" {
		t.Errorf("image headers %v", header)
	}
	recorder = serve(handler, http.MethodHead, wails.AttachmentRoute+pdf)
	if recorder.Code != http.StatusOK || recorder.Header().Get("Content-Type") != "application/pdf" ||
		!strings.Contains(recorder.Header().Get("Content-Security-Policy"), "sandbox") ||
		recorder.Header().Get("Content-Disposition") != "inline; filename*=UTF-8''"+pdf {
		t.Errorf("pdf: %d %v", recorder.Code, recorder.Header())
	}

	// A name never breaks out of the header: CR, LF and quotes are encoded.
	recorder = serve(handler, http.MethodGet, wails.AttachmentRoute+imageID+"?name=a%0D%0ASet-Cookie:%20x%22.png")
	if got := recorder.Header().Get("Content-Disposition"); got != "inline; filename*=UTF-8''a%0D%0ASet-Cookie%3A%20x%22.png" || recorder.Header().Get("Set-Cookie") != "" {
		t.Errorf("encoded name %q, headers %v", got, recorder.Header())
	}

	for _, target := range []string{
		wails.AttachmentRoute + strings.Repeat("0", 64), // well formed, not stored
		wails.AttachmentRoute + "../config.yaml",
		wails.AttachmentRoute + imageID[:2] + "/" + imageID,
		wails.AttachmentRoute,
		"/elsewhere/" + imageID,
	} {
		if recorder := serve(handler, http.MethodGet, target); recorder.Code != http.StatusNotFound {
			t.Errorf("%s: %d", target, recorder.Code)
		}
	}
	if recorder := serve(handler, http.MethodPost, wails.AttachmentRoute+imageID); recorder.Code != http.StatusMethodNotAllowed {
		t.Errorf("post: %d", recorder.Code)
	}
	if recorder := serve(wails.AttachmentHandler(failingBlobs{}), http.MethodGet, wails.AttachmentRoute+imageID); recorder.Code != http.StatusInternalServerError {
		t.Errorf("store failure: %d", recorder.Code)
	}
}

func TestAttachmentMiddleware(t *testing.T) {
	assets := http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) { _, _ = writer.Write([]byte("frontend")) })
	handler := wails.AssetMiddleware(wails.AttachmentHandler(failingBlobs{}), wails.ArtifactViewHandler(wails.NewArtifactService(wails.ArtifactDeps{})),
		wails.FileViewHandler(wails.NewFileViews(nil)))(assets)
	if recorder := serve(handler, http.MethodGet, "/index.html"); recorder.Body.String() != "frontend" {
		t.Errorf("assets: %q", recorder.Body.String())
	}
	if recorder := serve(handler, http.MethodGet, wails.AttachmentRoute+"nope"); recorder.Code != http.StatusNotFound {
		t.Errorf("attachment: %d", recorder.Code)
	}
	if recorder := serve(handler, http.MethodGet, wails.ArtifactViewRoute+"nope"); recorder.Code != http.StatusNotFound {
		t.Errorf("artifact view: %d", recorder.Code)
	}
	if recorder := serve(handler, http.MethodGet, wails.FileViewRoute+"nope"); recorder.Code != http.StatusNotFound {
		t.Errorf("file view: %d", recorder.Code)
	}
	if recorder := serve(wails.AssetMiddleware(wails.AttachmentHandler(failingBlobs{}), nil, nil)(assets), http.MethodGet, wails.ArtifactViewRoute+"nope"); recorder.Body.String() != "frontend" {
		t.Errorf("no viewer: %q", recorder.Body.String())
	}
	if recorder := serve(wails.AssetMiddleware(nil, nil, wails.FileViewHandler(wails.NewFileViews(nil)))(assets), http.MethodGet, wails.ArtifactViewRoute+"nope"); recorder.Body.String() != "frontend" {
		t.Errorf("file views only: %q", recorder.Body.String())
	}
	if wails.AssetMiddleware(nil, nil, nil) != nil {
		t.Error("a middleware without attachments nor viewer")
	}
}

func TestTranscriptCarriesAttachments(t *testing.T) {
	part := ports.AttachmentPart{ID: "p", Name: "report.pdf", MediaType: "application/pdf", Size: 12, Kind: ports.AttachmentPDF}
	got := wails.Transcript([]ports.Message{{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{part}}}, nil)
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

func (fake *fakePicker) PickFiles(context.Context) ([]string, error) {
	fake.calls++
	return fake.paths, fake.err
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
	service := wails.NewChatService(nil, nil, keeper, nil, settings, wails.WithFilePicker(picker, emit))
	return service, blobs, &emitted
}

func TestPickFiles(t *testing.T) {
	directory := t.TempDir()
	png, notes, binary := filepath.Join(directory, "photo.png"), filepath.Join(directory, "notes.md"), filepath.Join(directory, "data.bin")
	_ = os.WriteFile(png, pngBytes, 0o600)
	_ = os.WriteFile(notes, []byte("# Notes"), 0o600)
	_ = os.WriteFile(binary, []byte{0, 1, 2}, 0o600)
	picker := &fakePicker{paths: []string{png, binary, notes}}
	service, blobs, emitted := pickingChat(t, ports.AttachmentLimits{}, picker)
	ctx := context.Background()

	results, err := service.PickFiles(ctx, "b1", nil)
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
	if picking, ok := (*emitted)[0].(wails.Picking); !ok || picking.Batch != "b1" || strings.Join(picking.Names, ",") != "photo.png,data.bin,notes.md" {
		t.Errorf("picking %+v", (*emitted)[0])
	}
	if list, _ := blobs.List(ctx); len(list) != 2 {
		t.Errorf("stored %v", list)
	}

	// Cancelled: no result, no event.
	picker.paths = nil
	if results, err := service.PickFiles(ctx, "b2", nil); err != nil || len(results) != 0 || len(*emitted) != 1 {
		t.Errorf("cancelled: %+v, %v, %v", results, err, *emitted)
	}
	picker.err = errors.New("no window")
	if code, _ := sentCodeParameters(t, func() error { _, err := service.PickFiles(ctx, "b3", nil); return err }()); code != "internal" {
		t.Errorf("dialog failure: %s", code)
	}
	bare := wails.NewChatService(nil, nil, nil, nil, nil)
	if code, _ := sentCodeParameters(t, func() error { _, err := bare.PickFiles(ctx, "b4", nil); return err }()); code != "internal" {
		t.Errorf("without picker: %s", code)
	}
}

// The ids the composer already holds count: the picked files over the
// limit are refused one by one, in pick order.
func TestPickFilesCountsTheAccepted(t *testing.T) {
	directory := t.TempDir()
	var paths []string
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		path := filepath.Join(directory, name)
		_ = os.WriteFile(path, []byte(name), 0o600)
		paths = append(paths, path)
	}
	picker := &fakePicker{paths: paths[:1]}
	service, _, _ := pickingChat(t, ports.AttachmentLimits{MaxCount: 2}, picker)
	ctx := context.Background()
	first, err := service.PickFiles(ctx, "b1", nil)
	if err != nil || first[0].Attachment == nil {
		t.Fatalf("%+v, %v", first, err)
	}
	picker.paths = paths[1:]
	results, err := service.PickFiles(ctx, "b2", []string{first[0].Attachment.ID})
	if err != nil || len(results) != 2 || results[0].Attachment == nil || results[1].Error == nil ||
		results[1].Error.Code != "attachment.too_many" || results[1].Error.Params["count"] != "3" || results[1].Error.Params["limit"] != "2" {
		t.Errorf("%+v, %v", results, err)
	}
}

func TestRemoveAttachment(t *testing.T) {
	directory := t.TempDir()
	png := filepath.Join(directory, "photo.png")
	_ = os.WriteFile(png, pngBytes, 0o600)
	service, blobs, _ := pickingChat(t, ports.AttachmentLimits{}, &fakePicker{paths: []string{png}})
	ctx := context.Background()
	results, err := service.PickFiles(ctx, "b1", nil)
	if err != nil || results[0].Attachment == nil {
		t.Fatalf("%+v, %v", results, err)
	}
	id := results[0].Attachment.ID
	if err := service.RemoveAttachment(ctx, id, "photo.png"); err != nil {
		t.Fatal(err)
	}
	if _, err := blobs.Get(ctx, id); !errors.Is(err, ports.ErrAttachmentNotFound) {
		t.Errorf("the blob of a removed attachment: %v", err)
	}
	if err := service.RemoveAttachment(ctx, id, "photo.png"); err != nil {
		t.Errorf("removed twice: %v", err)
	}
	bare := wails.NewChatService(nil, nil, nil, nil, nil)
	if code, _ := sentCodeParameters(t, bare.RemoveAttachment(ctx, id, "photo.png")); code != "internal" {
		t.Errorf("without registrar: %s", code)
	}
}
