package wails

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/ports"
)

// AttachmentInfo is an attachment as the interface shows it: metadata only.
// Its bytes are served by the asset handler, at AttachmentURL(id).
type AttachmentInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	MediaType string `json:"mediaType"`
	Size      int64  `json:"size"`
	Kind      string `json:"kind"` // image, text, pdf, office, audio, video
}

// Registrar registers the attachments of a message to come
// (attachment.Keeper).
type Registrar interface {
	Register(ctx context.Context, files ...attachment.File) ([]ports.AttachmentPart, error)
}

// pastedName names bytes the interface gave without a name, with the
// extension of their declared type when it is a common one.
const pastedName = "pasted"

var pastedExtensions = map[string]string{
	"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp", "text/plain": ".txt",
}

func attachmentInfo(p ports.AttachmentPart) AttachmentInfo {
	return AttachmentInfo{ID: p.ID, Name: p.Name, MediaType: p.MediaType, Size: p.Size, Kind: string(p.Kind)}
}

func attachmentInfos(parts []ports.AttachmentPart) []AttachmentInfo {
	out := make([]AttachmentInfo, len(parts))
	for i, p := range parts {
		out[i] = attachmentInfo(p)
	}
	return out
}

func (s *ChatService) limits() ports.AttachmentLimits {
	if s.settings == nil {
		return ports.AttachmentLimits{}
	}
	return s.settings().Attachments
}

func (s *ChatService) register(ctx context.Context, files ...attachment.File) ([]AttachmentInfo, error) {
	if s.attachments == nil {
		return nil, errors.New("chat: no attachment registrar")
	}
	parts, err := s.attachments.Register(ctx, files...)
	if err != nil {
		return nil, fmt.Errorf("chat: %w", err)
	}
	return attachmentInfos(parts), nil
}

// AttachPaths registers the files the user picked in the native dialog or
// dropped on the window, together: one refused file refuses them all, with
// the codes of the attachment rules (attachment.too_large,
// attachment.unsupported_type, attachment.too_many,
// attachment.message_too_large), a folder with attachment.is_directory, a
// file that cannot be read (or is not a regular file) with
// attachment.unreadable, and a file in Kleia's own folders with
// files.protected_zone. The count and the total size are checked before
// any file is read. The user chose these paths, so the allowed folders of
// the files module do not apply. It returns their metadata, in order; the
// ids go to Send.
func (s *ChatService) AttachPaths(ctx context.Context, paths []string) ([]AttachmentInfo, error) {
	limits := attachment.EffectiveLimits(s.limits())
	picked := make([]pickedFile, 0, len(paths))
	sizes := make([]ports.AttachmentPart, 0, len(paths))
	for _, path := range paths {
		p, err := s.pick(path)
		if err != nil {
			return nil, fail(err)
		}
		picked = append(picked, p)
		sizes = append(sizes, ports.AttachmentPart{Name: p.name, Size: p.size})
	}
	if err := attachment.CheckMessage(limits, sizes); err != nil {
		return nil, fail(fmt.Errorf("chat: %w", err))
	}
	files := make([]attachment.File, 0, len(picked))
	for _, p := range picked {
		f, err := readPicked(p, limits)
		if err != nil {
			return nil, fail(err)
		}
		files = append(files, f)
	}
	infos, err := s.register(ctx, files...)
	if err != nil {
		return nil, fail(err)
	}
	return infos, nil
}

// pickedFile is a path the user picked, resolved, with the size it had.
type pickedFile struct {
	name, path string
	size       int64
}

func unreadable(name string, err error) error {
	return fmt.Errorf("chat: %w", errcode.Wrap(errcode.AttachmentUnreadable, err, "name", name))
}

// pick resolves a picked path and checks what it is, without opening it: a
// FIFO or a device is never opened.
func (s *ChatService) pick(path string) (pickedFile, error) {
	name := filepath.Base(path)
	resolved, err := fsguard.OutsideProtected(path, s.protected)
	if errors.Is(err, fsguard.ErrProtected) {
		return pickedFile{}, fmt.Errorf("chat: %w", errcode.Wrap(errcode.FilesProtectedZone, err, "name", name))
	}
	if err != nil {
		return pickedFile{}, unreadable(name, err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return pickedFile{}, unreadable(name, err)
	}
	if info.IsDir() {
		return pickedFile{}, fmt.Errorf("chat: %w", errcode.New(errcode.AttachmentIsDirectory, "name", name))
	}
	if !info.Mode().IsRegular() {
		return pickedFile{}, unreadable(name, errors.New("not a regular file"))
	}
	return pickedFile{name: name, path: resolved, size: info.Size()}, nil
}

// readPicked reads a picked file through one handle: what is read is what
// was checked, and never more than the per-file limit.
func readPicked(p pickedFile, limits ports.AttachmentLimits) (attachment.File, error) {
	f, err := os.Open(p.path) //nolint:gosec // G304: a path the user picked or dropped, outside Kleia's protected zones
	if err != nil {
		return attachment.File{}, unreadable(p.name, err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return attachment.File{}, unreadable(p.name, err)
	}
	if !info.Mode().IsRegular() {
		return attachment.File{}, unreadable(p.name, errors.New("not a regular file"))
	}
	if err := attachment.CheckSize(limits, p.name, info.Size()); err != nil {
		return attachment.File{}, fmt.Errorf("chat: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(f, limits.MaxFileBytes+1))
	if err != nil {
		return attachment.File{}, unreadable(p.name, err)
	}
	// The file grew since its Stat.
	if err := attachment.CheckSize(limits, p.name, int64(len(data))); err != nil {
		return attachment.File{}, fmt.Errorf("chat: %w", err)
	}
	return attachment.File{Name: p.name, Data: data}, nil
}

// AttachBytes registers bytes the interface holds (a paste), with their
// name and the media type the clipboard declares. The declared type is not
// trusted: the content decides the media type and the kind (ADR 0014); the
// declared type only names bytes that come without a name ("pasted.png").
func (s *ChatService) AttachBytes(ctx context.Context, name, mediaType string, data []byte) (AttachmentInfo, error) {
	if name == "" {
		base, _, _ := mime.ParseMediaType(mediaType)
		name = pastedName + pastedExtensions[base]
	}
	infos, err := s.register(ctx, attachment.File{Name: filepath.Base(name), Data: data})
	if err != nil {
		return AttachmentInfo{}, fail(err)
	}
	return infos[0], nil
}
