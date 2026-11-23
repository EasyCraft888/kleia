package wails

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/ports"
)

// The attachments of the thread (E17-7): which ones still have their bytes,
// and the user's Open and Save as actions on them. Each action is the user's
// own, on a file the user attached: it is not a tool call, so it goes
// neither through the security core nor to the journal, as attaching does
// not.

// AttachmentBlobs reads the stored bytes of the attachments
// (ports.AttachmentStore).
type AttachmentBlobs interface {
	Get(ctx context.Context, id string) ([]byte, error)
	Has(ctx context.Context, id string) (bool, error)
}

// FileOpener opens a file with the system's default application for it.
type FileOpener interface {
	OpenFile(path string) error
}

// SaveDialog is the native dialog where the user chooses where to save a
// file, with name proposed. It returns the chosen path; empty when the user
// cancels.
type SaveDialog interface {
	SaveFile(ctx context.Context, name string) (string, error)
}

// WithBlobs gives the service the stored bytes: Open tells which
// attachments are available, OpenAttachment and SaveAttachment read them.
// Without it, every attachment of an opened conversation is shown available
// and the actions fail.
func WithBlobs(blobs AttachmentBlobs) ChatOption {
	return func(s *ChatService) { s.blobs = blobs }
}

// WithOpener gives OpenAttachment the system's default application and the
// folder of the copies it opens; without it, OpenAttachment fails.
func WithOpener(opener FileOpener, copies *AttachmentCopies) ChatOption {
	return func(s *ChatService) { s.opener, s.copies = opener, copies }
}

// WithSaveDialog gives SaveAttachment its native dialog; without it,
// SaveAttachment fails.
func WithSaveDialog(dialog SaveDialog) ChatOption {
	return func(s *ChatService) { s.saveDialog = dialog }
}

func notFound(id string) error {
	return fmt.Errorf("chat: %w", errcode.New(errcode.AttachmentNotFound, "id", id))
}

// find resolves an id within one conversation: an attachment of one of its
// saved messages (the latest holding it), else one the user registered for
// the message being written or sent there (the composer, Keeper.Held). An
// id of another conversation is not found.
func (s *ChatService) find(ctx context.Context, conversation, id string) (ports.AttachmentPart, error) {
	if !attachment.IsID(id) {
		return ports.AttachmentPart{}, notFound(id)
	}
	if conversation != "" {
		c, err := s.store.Load(ctx, ports.ConversationID(conversation))
		switch {
		case err == nil:
			if part, ok := latestPart(c.Messages, id); ok {
				return part, nil
			}
		case !errors.Is(err, ports.ErrConversationNotFound):
			return ports.AttachmentPart{}, fmt.Errorf("chat: %w", err)
		}
	}
	if s.attachments != nil {
		if held := s.attachments.Held([]string{id}); len(held) == 1 {
			return held[0], nil
		}
	}
	return ports.AttachmentPart{}, notFound(id)
}

// latestPart is the attachment id as the latest message holding it has it.
func latestPart(msgs []ports.Message, id string) (ports.AttachmentPart, bool) {
	for i := len(msgs) - 1; i >= 0; i-- {
		for _, p := range msgs[i].Parts {
			if a, ok := p.(ports.AttachmentPart); ok && a.ID == id {
				return a, true
			}
		}
	}
	return ports.AttachmentPart{}, false
}

// bytesOf returns the part of id in the conversation and its stored bytes.
func (s *ChatService) bytesOf(ctx context.Context, conversation, id string) (ports.AttachmentPart, []byte, error) {
	if s.blobs == nil {
		return ports.AttachmentPart{}, nil, errors.New("chat: no attachment store")
	}
	part, err := s.find(ctx, conversation, id)
	if err != nil {
		return ports.AttachmentPart{}, nil, err
	}
	data, err := s.blobs.Get(ctx, id)
	if errors.Is(err, ports.ErrAttachmentNotFound) {
		return ports.AttachmentPart{}, nil, notFound(id)
	}
	if err != nil {
		return ports.AttachmentPart{}, nil, fmt.Errorf("chat: %w", err)
	}
	return part, data, nil
}

// OpenAttachment copies an attachment of the conversation, under its
// original name made safe for its detected type (SafeFileName: a text file
// named run.command is copied as run.command.txt, never run as a script), to
// the temporary folder of the session, and opens the copy with the system's
// default application. The id is one of a saved message of the
// conversation or one registered for the message being written there;
// otherwise, or when its bytes are gone, attachment.not_found. A copy that
// cannot be written or opened is attachment.open_failed.
func (s *ChatService) OpenAttachment(ctx context.Context, conversation, id string) error {
	if err := s.closed(); err != nil {
		return err
	}
	if s.opener == nil || s.copies == nil {
		return fail(errors.New("chat: no file opener"))
	}
	part, data, err := s.bytesOf(ctx, conversation, id)
	if err != nil {
		return fail(err)
	}
	path, err := s.copies.Write(id, SafeFileName(part.Name, part.MediaType), data)
	if err != nil {
		return fail(openFailed(part.Name, err))
	}
	if err := s.opener.OpenFile(path); err != nil {
		return fail(openFailed(part.Name, err))
	}
	return nil
}

func openFailed(name string, err error) error {
	return fmt.Errorf("chat: %w", errcode.Wrap(errcode.AttachmentOpenFailed, err, "name", name))
}

// SaveAttachment asks, in the native save dialog with the original name
// proposed (made safe as OpenAttachment does), where to save an attachment
// of the conversation, then writes its bytes there, atomically, with the
// mode of the file it replaces or 0644. A cancelled dialog does nothing.
// The user chose the place, so the allowed folders of the files module do
// not apply; Kleia's own folders are refused with
// attachment.save_protected. An unknown id, or one whose bytes are gone, is
// attachment.not_found; a failed write attachment.save_failed.
func (s *ChatService) SaveAttachment(ctx context.Context, conversation, id string) error {
	if err := s.closed(); err != nil {
		return err
	}
	if s.saveDialog == nil {
		return fail(errors.New("chat: no save dialog"))
	}
	part, data, err := s.bytesOf(ctx, conversation, id)
	if err != nil {
		return fail(err)
	}
	dest, err := s.saveDialog.SaveFile(ctx, SafeFileName(part.Name, part.MediaType))
	if err != nil {
		return fail(fmt.Errorf("chat: save dialog: %w", err))
	}
	if dest == "" {
		return nil
	}
	name := filepath.Base(dest)
	resolved, err := fsguard.OutsideProtected(dest, s.protected)
	if errors.Is(err, fsguard.ErrProtected) {
		return fail(fmt.Errorf("chat: %w", errcode.Wrap(errcode.AttachmentSaveProtected, err, "name", name)))
	}
	if err != nil {
		return fail(fmt.Errorf("chat: %w", errcode.Wrap(errcode.AttachmentSaveFailed, err, "name", name)))
	}
	if err := writeFileAtomic(resolved, data, savedMode(resolved)); err != nil {
		return fail(fmt.Errorf("chat: %w", errcode.Wrap(errcode.AttachmentSaveFailed, err, "name", name)))
	}
	return nil
}

// savedMode is the mode of a saved attachment: that of the file it
// replaces, else readable by all as a file the user creates.
func savedMode(path string) fs.FileMode {
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		return info.Mode().Perm()
	}
	return 0o644
}

// markAvailable tells, for each attachment of the turns, whether its bytes
// are stored: one check per distinct id. A check that fails leaves the
// attachment shown available: its action reports the failure.
func (s *ChatService) markAvailable(ctx context.Context, msgs []ChatMessage) {
	if s.blobs == nil {
		return
	}
	known := map[string]bool{}
	for i := range msgs {
		for j := range msgs[i].Attachments {
			a := &msgs[i].Attachments[j]
			has, seen := known[a.ID]
			if !seen {
				var err error
				if has, err = s.blobs.Has(ctx, a.ID); err != nil {
					slog.Warn("attachment availability", "id", a.ID, "err", err)
					has = true
				}
				known[a.ID] = has
			}
			a.Available = has
		}
	}
}

// copiesPrefix names the copies folders under the temporary folder.
const copiesPrefix = "kleia-attachments-"

// AttachmentCopies is the folder of the copies of the attachments the user
// opened in this session: created under the system's temporary folder on
// the first copy, removed when the application quits. Sweep removes, at
// startup, the folders an earlier session left (a crash); Forget removes
// the copy of an attachment whose blob is deleted.
type AttachmentCopies struct {
	parent string
	mu     sync.Mutex
	dir    string
}

// NewAttachmentCopies returns the copies folder, to create under parent;
// empty: the system's temporary folder.
func NewAttachmentCopies(parent string) *AttachmentCopies {
	return &AttachmentCopies{parent: parent}
}

// Write writes a copy of the bytes of the attachment id, named name (made
// safe by the caller, SafeFileName), readable by the user only, and returns
// its path. Each attachment has its own subfolder: two attachments with the
// same name never overwrite each other.
func (c *AttachmentCopies) Write(id, name string, data []byte) (string, error) {
	if !attachment.IsID(id) {
		return "", fmt.Errorf("copies: invalid id %q", id)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dir == "" {
		dir, err := os.MkdirTemp(c.parent, copiesPrefix+"*")
		if err != nil {
			return "", fmt.Errorf("copies: %w", err)
		}
		c.dir = dir
	}
	sub := filepath.Join(c.dir, id)
	if err := os.MkdirAll(sub, 0o700); err != nil {
		return "", fmt.Errorf("copies: %w", err)
	}
	path := filepath.Join(sub, filepath.Base(name))
	if err := writeFileAtomic(path, data, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// Forget removes the copy of the attachment id, if any: its blob is
// deleted (attachment.WithOnDelete).
func (c *AttachmentCopies) Forget(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dir == "" || !attachment.IsID(id) {
		return
	}
	if err := os.RemoveAll(filepath.Join(c.dir, id)); err != nil {
		slog.Warn("attachment copy", "id", id, "err", err)
	}
}

// Sweep removes, at startup, the copies folders of earlier sessions under
// the temporary folder: a session that crashed left them. The current
// session's folder is kept.
func (c *AttachmentCopies) Sweep() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	parent := c.parent
	if parent == "" {
		parent = os.TempDir()
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		return fmt.Errorf("copies: %w", err)
	}
	var errs []error
	for _, e := range entries {
		path := filepath.Join(parent, e.Name())
		if !e.IsDir() || !strings.HasPrefix(e.Name(), copiesPrefix) || path == c.dir {
			continue
		}
		if err := os.RemoveAll(path); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("copies: %w", errors.Join(errs...))
	}
	return nil
}

// Remove deletes the copies folder and everything in it (at quit).
func (c *AttachmentCopies) Remove() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dir == "" {
		return nil
	}
	if err := os.RemoveAll(c.dir); err != nil {
		return fmt.Errorf("copies: %w", err)
	}
	c.dir = ""
	return nil
}

// writeFileAtomic writes data to a temporary file of the destination
// folder, synced, with mode, then renames it into place: the file is whole
// or not there.
func writeFileAtomic(path string, data []byte, mode fs.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".kleia-*")
	if err != nil {
		return fmt.Errorf("write: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	return nil
}
