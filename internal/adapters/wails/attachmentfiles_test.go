package wails_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/attachmentfs"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
)

const textType = "text/plain; charset=utf-8"

var (
	idA = strings.Repeat("aa", 32)
	idB = strings.Repeat("bb", 32)
)

func TestSafeFileName(t *testing.T) {
	for _, c := range []struct{ in, mediaType, want string }{
		{"report.pdf", "application/pdf", "report.pdf"},
		{"PHOTO.JPEG", "image/jpeg", "PHOTO.JPEG"},
		{"../../etc/passwd", textType, "passwd.txt"},
		{`C:\Users\me\notes.txt`, textType, "notes.txt"},
		{".bashrc", textType, "bashrc.txt"},
		{"...", textType, "attachment.txt"},
		{"", "image/png", "attachment.png"},
		{" name.md. ", textType, "name.md"},
		{"a<b>:c\"d|e?f*g\x00h.txt", textType, "abcdefgh.txt"},
		// A pasted image (E17-6): its time stays readable.
		{"Pasted image 14:05.png", "image/png", "Pasted image 14.05.png"},
		{"Image collée 09:41 (2).png", "image/png", "Image collée 09.41 (2).png"},
		{"Pasted text.txt", textType, "Pasted text.txt"},
		{"1:2:3", textType, "1.2.3.txt"},
		{":9", textType, "9.txt"},
		// A script a double-click runs is never kept as one.
		{"run.command", textType, "run.command.txt"},
		{"x.sh", textType, "x.sh.txt"},
		{"x.JS", textType, "x.JS.txt"},
		{"page.html", textType, "page.html.txt"},
		{"x.desktop", textType, "x.desktop.txt"},
		{"photo.png.exe", "image/png", "photo.png.exe.png"},
		{"report.pdf", "image/png", "report.pdf.png"},
		{"data", "application/zip", "data.bin"},
		// Format characters: a right-to-left override, a zero-width space.
		{"photo\u202egnp.js", textType, "photognp.js.txt"},
		{"a\u200b.exe", "image/png", "a.exe.png"},
		{"\ufeffnotes.md", textType, "notes.md"},
		// Windows device names, also before the first dot.
		{"CON.txt", textType, "_CON.txt"},
		{"nul", textType, "_nul.txt"},
		{"aux .tar.txt", textType, "_aux .tar.txt"},
		{"CONIN$.txt", textType, "_CONIN$.txt"},
		{"com1.md", textType, "_com1.md"},
		{"LPT\u00b2.txt", textType, "_LPT\u00b2.txt"},
		{"com10.txt", textType, "com10.txt"},
		{"console.txt", textType, "console.txt"},
	} {
		if got := wails.SafeFileName(c.in, c.mediaType); got != c.want {
			t.Errorf("SafeFileName(%q, %s) = %q, want %q", c.in, c.mediaType, got, c.want)
		}
	}
	for _, name := range []string{strings.Repeat("\u00e9", 100) + ".pdf", strings.Repeat("\u00e9", 100) + ".command"} {
		got := wails.SafeFileName(name, "application/pdf")
		if len(got) > 120 || !strings.HasSuffix(got, ".pdf") || !strings.HasPrefix(got, "\u00e9") || strings.ContainsRune(got, '\uFFFD') {
			t.Errorf("long name %q (%d bytes)", got, len(got))
		}
	}
}

func TestAttachmentCopies(t *testing.T) {
	parent := t.TempDir()
	copies := wails.NewAttachmentCopies(parent)
	if err := copies.Remove(); err != nil {
		t.Fatalf("remove before any copy: %v", err)
	}
	a, err := copies.Write(idA, "same.txt", []byte("a"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := copies.Write(idB, "same.txt", []byte("b"))
	if err != nil {
		t.Fatal(err)
	}
	if a == b || filepath.Base(a) != "same.txt" || filepath.Dir(filepath.Dir(a)) != filepath.Dir(filepath.Dir(b)) {
		t.Fatalf("copies %s, %s", a, b)
	}
	if data, _ := os.ReadFile(a); string(data) != "a" {
		t.Errorf("copy a holds %q", data)
	}
	if info, _ := os.Stat(a); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("copy mode %o", info.Mode().Perm())
	}
	if _, err := copies.Write("../x", "same.txt", nil); err == nil {
		t.Error("an id that is a path")
	}
	// Forget removes the copy of one attachment only.
	copies.Forget(idA)
	copies.Forget("../..")
	if _, err := os.Stat(filepath.Dir(a)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("forgotten copy: %v", err)
	}
	if _, err := os.Stat(b); err != nil {
		t.Errorf("other copy: %v", err)
	}
	if err := copies.Remove(); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(parent); len(entries) != 0 {
		t.Errorf("left %v", entries)
	}
	copies.Forget(idA) // no folder: nothing to do
	// A new copy after a Remove gets a new folder.
	if _, err := copies.Write(idA, "same.txt", []byte("a")); err != nil {
		t.Errorf("after remove: %v", err)
	}
	if _, err := wails.NewAttachmentCopies(filepath.Join(parent, "missing")).Write(idA, "x", nil); err == nil {
		t.Error("copy under a missing folder")
	}
}

func TestAttachmentCopiesSweep(t *testing.T) {
	parent := t.TempDir()
	stale := filepath.Join(parent, "kleia-attachments-123")
	_ = os.MkdirAll(filepath.Join(stale, idA), 0o700)
	_ = os.WriteFile(filepath.Join(parent, "kleia-attachments-file"), nil, 0o600)
	_ = os.Mkdir(filepath.Join(parent, "other"), 0o700)
	copies := wails.NewAttachmentCopies(parent)
	current, err := copies.Write(idA, "x.txt", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := copies.Sweep(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stale copies: %v", err)
	}
	for _, kept := range []string{current, filepath.Join(parent, "kleia-attachments-file"), filepath.Join(parent, "other")} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s: %v", kept, err)
		}
	}
	if err := wails.NewAttachmentCopies(filepath.Join(parent, "missing")).Sweep(); err == nil {
		t.Error("sweep of a missing folder")
	}
}

type nopOpener struct{}

func (nopOpener) OpenFile(string) error { return nil }

type pathDialog string

func (d pathDialog) SaveFile(context.Context, string) (string, error) { return string(d), nil }

type failingDialog struct{}

func (failingDialog) SaveFile(context.Context, string) (string, error) {
	return "", errors.New("no window")
}

// brokenBlobs fails every read.
type brokenBlobs struct{}

func (brokenBlobs) Get(context.Context, string) ([]byte, error) { return nil, errors.New("disk") }
func (brokenBlobs) Has(context.Context, string) (bool, error)   { return false, errors.New("disk") }

// savedStore is a conversation store with one conversation holding one
// attachment.
type savedStore struct {
	ports.ConversationStore
	part ports.AttachmentPart
	err  error
}

func (s savedStore) Load(context.Context, ports.ConversationID) (ports.Conversation, error) {
	if s.err != nil {
		return ports.Conversation{}, s.err
	}
	return ports.Conversation{ID: "c", Messages: []ports.Message{
		{Role: ports.RoleUser, At: time.Now(), Parts: []ports.Part{ports.TextPart{Text: "see"}, s.part, s.part}},
	}}, nil
}

func TestAttachmentActionsWithoutTheirDependencies(t *testing.T) {
	ctx := context.Background()
	id := strings.Repeat("ab", 32)
	svc := wails.NewChatService(nil, savedStore{part: ports.AttachmentPart{ID: id}}, nil, nil, nil)
	if code, _ := sentCodeParams(t, svc.OpenAttachment(ctx, "c", id)); code != "internal" {
		t.Errorf("open without opener: %s", code)
	}
	if code, _ := sentCodeParams(t, svc.SaveAttachment(ctx, "c", id)); code != "internal" {
		t.Errorf("save without dialog: %s", code)
	}
	svc = wails.NewChatService(nil, savedStore{part: ports.AttachmentPart{ID: id}}, nil, nil, nil,
		wails.WithOpener(nopOpener{}, wails.NewAttachmentCopies(t.TempDir())))
	if code, _ := sentCodeParams(t, svc.OpenAttachment(ctx, "c", id)); code != "internal" {
		t.Errorf("open without blobs: %s", code)
	}
}

func TestAttachmentActionFailures(t *testing.T) {
	ctx := context.Background()
	blobs := attachmentfs.New(filepath.Join(t.TempDir(), "attachments"))
	id, _ := blobs.Put(ctx, pngBytes)
	part := ports.AttachmentPart{ID: id, Name: "photo.png", Kind: ports.AttachmentImage}

	// A store failure is internal, never not found.
	svc := wails.NewChatService(nil, savedStore{part: part, err: errors.New("db")}, nil, nil, nil,
		wails.WithBlobs(blobs), wails.WithSaveDialog(pathDialog("")))
	if code, _ := sentCodeParams(t, svc.SaveAttachment(ctx, "c", id)); code != "internal" {
		t.Errorf("store failure: %s", code)
	}
	// A blob store failure too.
	svc = wails.NewChatService(nil, savedStore{part: part}, nil, nil, nil, wails.WithBlobs(brokenBlobs{}), wails.WithSaveDialog(pathDialog("")))
	if code, _ := sentCodeParams(t, svc.SaveAttachment(ctx, "c", id)); code != "internal" {
		t.Errorf("blob failure: %s", code)
	}
	// A dialog that fails.
	svc = wails.NewChatService(nil, savedStore{part: part}, nil, nil, nil, wails.WithBlobs(blobs), wails.WithSaveDialog(failingDialog{}))
	if code, _ := sentCodeParams(t, svc.SaveAttachment(ctx, "c", id)); code != "internal" {
		t.Errorf("dialog failure: %s", code)
	}
	// A destination folder that does not exist: save_failed, with its name.
	dest := filepath.Join(t.TempDir(), "missing", "copy.png")
	svc = wails.NewChatService(nil, savedStore{part: part}, nil, nil, nil, wails.WithBlobs(blobs), wails.WithSaveDialog(pathDialog(dest)))
	if code, params := sentCodeParams(t, svc.SaveAttachment(ctx, "c", id)); code != "attachment.save_failed" || params["name"] != "copy.png" {
		t.Errorf("unwritable: %s %v", code, params)
	}
	// A copy that cannot be written: open_failed.
	svc = wails.NewChatService(nil, savedStore{part: part}, nil, nil, nil, wails.WithBlobs(blobs),
		wails.WithOpener(nopOpener{}, wails.NewAttachmentCopies(filepath.Join(t.TempDir(), "missing"))))
	if code, params := sentCodeParams(t, svc.OpenAttachment(ctx, "c", id)); code != "attachment.open_failed" || params["name"] != "photo.png" {
		t.Errorf("copy failure: %s %v", code, params)
	}
}

func TestOpenTellsAvailability(t *testing.T) {
	ctx := context.Background()
	blobs := attachmentfs.New(filepath.Join(t.TempDir(), "attachments"))
	id, _ := blobs.Put(ctx, pngBytes)
	part := ports.AttachmentPart{ID: id, Name: "photo.png", Kind: ports.AttachmentImage, Size: 3, Pages: 4, Duration: 90 * time.Second}
	sessions, err := session.New(session.Deps{Store: savedStore{part: part}, Models: staticModels{}})
	if err != nil {
		t.Fatal(err)
	}
	svc := wails.NewChatService(sessions, savedStore{part: part}, nil, nil, nil, wails.WithBlobs(blobs))
	state, err := svc.Open(ctx, "c")
	if err != nil {
		t.Fatal(err)
	}
	got := state.Messages[0].Attachments
	if len(got) != 2 || !got[0].Available || got[0].Pages != 4 || got[0].DurationSeconds != 90 {
		t.Fatalf("attachments %+v", got)
	}
	_ = blobs.Delete(ctx, id)
	state, _ = svc.Open(ctx, "c")
	if a := state.Messages[0].Attachments; a[0].Available || a[1].Available {
		t.Errorf("after delete %+v", a)
	}
	// A check that fails leaves the attachment shown available.
	svc = wails.NewChatService(sessions, savedStore{part: part}, nil, nil, nil, wails.WithBlobs(brokenBlobs{}))
	state, _ = svc.Open(ctx, "c")
	if a := state.Messages[0].Attachments; !a[0].Available {
		t.Errorf("failed check %+v", a)
	}
}

// An id is looked up in its conversation; an unknown conversation, or none
// (a chat not created yet), only finds the attachments registered.
func TestAttachmentLookupIsScoped(t *testing.T) {
	ctx := context.Background()
	blobs := attachmentfs.New(filepath.Join(t.TempDir(), "attachments"))
	id, _ := blobs.Put(ctx, pngBytes)
	part := ports.AttachmentPart{ID: id, Name: "photo.png", MediaType: "image/png", Kind: ports.AttachmentImage}
	dest := filepath.Join(t.TempDir(), "photo.png")
	for _, c := range []struct {
		conversation string
		store        savedStore
		want         string
	}{
		{"c", savedStore{part: part}, ""},
		{"", savedStore{part: part}, "attachment.not_found"},
		{"gone", savedStore{part: part, err: ports.ErrConversationNotFound}, "attachment.not_found"},
		{"c", savedStore{part: ports.AttachmentPart{ID: strings.Repeat("cd", 32)}}, "attachment.not_found"},
	} {
		svc := wails.NewChatService(nil, c.store, nil, nil, nil, wails.WithBlobs(blobs), wails.WithSaveDialog(pathDialog(dest)))
		err := svc.SaveAttachment(ctx, c.conversation, id)
		if c.want == "" {
			if err != nil {
				t.Errorf("%s: %v", c.conversation, err)
			}
			continue
		}
		if code, _ := sentCodeParams(t, err); code != c.want {
			t.Errorf("%s: %s", c.conversation, code)
		}
	}
}

// Save as into a git folder would let git run what it holds: refused with
// attachment.save_protected, nothing written (ADR 0078).
func TestSaveIntoGitFolderRefused(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", "") // empty: ignored, like a relative one
	ctx := context.Background()
	blobs := attachmentfs.New(filepath.Join(t.TempDir(), "attachments"))
	id, _ := blobs.Put(ctx, pngBytes)
	part := ports.AttachmentPart{ID: id, Name: "photo.png", MediaType: "image/png", Kind: ports.AttachmentImage}
	hooks := filepath.Join(t.TempDir(), "repo", ".git", "hooks")
	if err := os.MkdirAll(hooks, 0o700); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(hooks, "pre-commit")
	svc := wails.NewChatService(nil, savedStore{part: part}, nil, nil, nil, wails.WithBlobs(blobs), wails.WithSaveDialog(pathDialog(dest)))
	if code, params := sentCodeParams(t, svc.SaveAttachment(ctx, "c", id)); code != "attachment.save_protected" || params["name"] != "pre-commit" {
		t.Errorf("save into .git: %s %v", code, params)
	}
	if _, err := os.Stat(dest); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("written: %v", err)
	}
}
