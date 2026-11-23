package wails

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"time"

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
	// Available: the bytes are stored. A registered attachment is; one of an
	// opened conversation whose blob is gone is not (E17-7).
	Available bool `json:"available"`
	// Pages is the page count of a document, when known.
	Pages int `json:"pages,omitempty"`
	// DurationSeconds is the length of an audio or video file, when known.
	DurationSeconds float64 `json:"durationSeconds,omitempty"`
	// Lines is the line count of a text file, when known (E17-9).
	Lines int `json:"lines,omitempty"`
	// Overflow is set, when the file is registered, for a text over the
	// text budget of the settings: the user chooses before sending.
	Overflow *TextOverflow `json:"overflow,omitempty"`
	// Derived is how a sent text over the budget reached the model.
	Derived *DerivedInfo `json:"derived,omitempty"`
	// NoText is set, when the file is registered, for a PDF with no
	// selectable text: a model that does not read PDFs natively cannot
	// read it (E17-10).
	NoText bool `json:"noText,omitempty"`
	// Sheets are the sheets of a spreadsheet the model reads the first rows
	// of only (E17-11): known when the file is registered, and kept with a
	// sent message.
	Sheets []SheetCutInfo `json:"sheets,omitempty"`
}

// SheetCutInfo is a sheet cut to the row limit: the model reads shown of
// its total rows.
type SheetCutInfo struct {
	Sheet string `json:"sheet"`
	Shown int    `json:"shown"`
	Total int    `json:"total"`
}

func sheetCuts(cuts []ports.SheetCut) []SheetCutInfo {
	if len(cuts) == 0 {
		return nil
	}
	out := make([]SheetCutInfo, len(cuts))
	for i, c := range cuts {
		out[i] = SheetCutInfo{Sheet: c.Sheet, Shown: c.Shown, Total: c.Total}
	}
	return out
}

// TextOverflow is a text over the text budget: its decoded size and the
// budget, in bytes, its lines and the lines its head keeps.
type TextOverflow struct {
	Size      int64 `json:"size"`
	Limit     int64 `json:"limit"`
	Lines     int   `json:"lines"`
	KeptLines int   `json:"keptLines"`
}

// DerivedInfo is what the model read of a text over the budget: its head
// of lines lines ("truncated"), or a summary of chunks chunks ("summary").
type DerivedInfo struct {
	Mode   string `json:"mode"`
	Lines  int    `json:"lines,omitempty"`
	Chunks int    `json:"chunks,omitempty"`
}

// Registrar registers the attachments of a message to come, gives the
// ones registered, and frees one the user removed (attachment.Keeper).
type Registrar interface {
	Register(ctx context.Context, files ...attachment.File) ([]ports.AttachmentPart, error)
	Held(ids []string) []ports.AttachmentPart
	Unregister(ctx context.Context, id, name string) error
}

// pastedName names bytes the interface gave without a name, with the
// extension of their declared type when it is a common one.
const pastedName = "pasted"

var pastedExtensions = map[string]string{
	"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp", "text/plain": ".txt",
}

func attachmentInfo(p ports.AttachmentPart) AttachmentInfo {
	return AttachmentInfo{
		ID: p.ID, Name: p.Name, MediaType: p.MediaType, Size: p.Size, Kind: string(p.Kind), Available: true,
		Pages: p.Pages, DurationSeconds: p.Duration.Seconds(), Lines: p.Lines, Derived: derivedInfo(p.Derived),
		Sheets: sheetCuts(p.Sheets),
	}
}

func derivedInfo(d *ports.AttachmentDerived) *DerivedInfo {
	if d == nil {
		return nil
	}
	return &DerivedInfo{Mode: string(d.Mode), Lines: d.Lines, Chunks: d.Chunks}
}

// registeredInfo is a file just registered, with its overflow when it is a
// document whose text is over the text budget of the settings (the model's
// window is checked at Send), and, for a PDF, whether it has no text, for a
// spreadsheet the sheets cut to the row limit.
func (s *ChatService) registeredInfo(ctx context.Context, p ports.AttachmentPart, data []byte) AttachmentInfo {
	info := attachmentInfo(p)
	if !attachment.IsDocument(p.Kind) || attachment.IsTranscribed(p.Kind) {
		// An audio or a video is measured once transcribed (Transcribe).
		return info
	}
	doc, err := attachment.ReadDocument(ctx, s.extractor, s.limits(), p, data)
	if coded, ok := errcode.As(err); ok && coded.Code == errcode.AttachmentNoTextLayer {
		info.NoText = true
	}
	if err != nil {
		return info
	}
	info.Sheets = sheetCuts(doc.Sheets)
	if over, isOver := attachment.CheckText(doc.Text, attachment.TextBudget(s.limits(), 0)); isOver {
		info.Overflow = &TextOverflow{Size: over.Size, Limit: over.Limit, Lines: over.Lines, KeptLines: over.KeptLines}
	}
	return info
}

func (s *ChatService) limits() ports.AttachmentLimits {
	if s.settings == nil {
		return ports.AttachmentLimits{}
	}
	return s.settings().Attachments
}

// AttachResult is the outcome of one file the user attached: its metadata
// once registered, or the code of its refusal. Name is the file's name
// either way.
type AttachResult struct {
	Name       string          `json:"name"`
	Attachment *AttachmentInfo `json:"attachment,omitempty"`
	Error      *ErrorPayload   `json:"error,omitempty"`
}

// attachPaths registers files by path, one by one, in order: the files
// PickFiles and AttachDropped get on Kleia's side. It is not bound: the
// interface never hands paths in. a refused file is reported in its result and the
// others are kept. accepted are the ids the message already holds (the
// composer's attachments): the count and the total size include them and
// the files kept before, so attachment.too_many and
// attachment.message_too_large refuse the files that come after the limit.
// A file is refused with the codes of the attachment rules
// (attachment.too_large, attachment.unsupported_type, attachment.too_many,
// attachment.message_too_large), a folder with attachment.is_directory, a
// file that cannot be read (or is not a regular file) with
// attachment.unreadable, and a file in Kleia's own folders with
// files.protected_zone. The count and the sizes are checked before the file
// is read. The user chose these paths, so the allowed folders of the files
// module do not apply. The ids of the kept files go to Send.
func (s *ChatService) attachPaths(ctx context.Context, paths, accepted []string) ([]AttachResult, error) {
	if s.attachments == nil {
		return nil, fail(errors.New("chat: no attachment registrar"))
	}
	limits := attachment.EffectiveLimits(s.limits())
	held := s.attachments.Held(accepted)
	results := make([]AttachResult, 0, len(paths))
	for _, path := range paths {
		part, info, err := s.attachPath(ctx, limits, held, path)
		r := AttachResult{Name: filepath.Base(path)}
		if err != nil {
			r.Error = payload(err)
		} else {
			r.Attachment, r.Name = &info, part.Name
			held = append(held, part)
		}
		results = append(results, r)
	}
	return results, nil
}

// attachPath registers one path, checked against the attachments the
// message holds.
func (s *ChatService) attachPath(ctx context.Context, limits ports.AttachmentLimits, held []ports.AttachmentPart, path string) (ports.AttachmentPart, AttachmentInfo, error) {
	p, err := s.pick(path)
	if err != nil {
		return ports.AttachmentPart{}, AttachmentInfo{}, err
	}
	if err := checkWith(limits, held, p.name, p.size); err != nil {
		return ports.AttachmentPart{}, AttachmentInfo{}, err
	}
	f, err := readPicked(p, limits)
	if err != nil {
		return ports.AttachmentPart{}, AttachmentInfo{}, err
	}
	// The file grew since its Stat.
	if err := checkWith(limits, held, f.Name, int64(len(f.Data))); err != nil {
		return ports.AttachmentPart{}, AttachmentInfo{}, err
	}
	parts, err := s.attachments.Register(ctx, f)
	if err != nil {
		return ports.AttachmentPart{}, AttachmentInfo{}, fmt.Errorf("chat: %w", err)
	}
	return parts[0], s.registeredInfo(ctx, parts[0], f.Data), nil
}

// checkWith checks a file of size bytes added to the held attachments.
func checkWith(limits ports.AttachmentLimits, held []ports.AttachmentPart, name string, size int64) error {
	parts := append(slices.Clone(held), ports.AttachmentPart{Name: name, Size: size})
	if err := attachment.CheckMessage(limits, parts); err != nil {
		return fmt.Errorf("chat: %w", err)
	}
	return nil
}

// FilePicker opens the native dialog where the user picks files to attach,
// several at once. It returns their paths; none when the user cancels.
type FilePicker interface {
	PickFiles(ctx context.Context) ([]string, error)
}

// PickingEvent is emitted when the user has picked files in the native
// dialog, before they are registered: the composer shows them loading.
const PickingEvent = "attachments:picking"

// Picking is the data of PickingEvent: the files of the batch, in order.
type Picking struct {
	Batch string   `json:"batch"`
	Names []string `json:"names"`
}

// PickFiles opens the native file dialog, with multiple selection, and
// registers the files the user picked as attachPaths does, one by one, in
// order, against the accepted ids. The WebView never supplies the paths.
// batch names the call in the PickingEvent emitted once the dialog closes.
// A cancelled dialog returns no result.
func (s *ChatService) PickFiles(ctx context.Context, batch string, accepted []string) ([]AttachResult, error) {
	if err := s.closed(); err != nil {
		return nil, err
	}
	if s.picker == nil {
		return nil, fail(errors.New("chat: no file picker"))
	}
	paths, err := s.picker.PickFiles(ctx)
	if err != nil {
		return nil, fail(fmt.Errorf("chat: file dialog: %w", err))
	}
	if len(paths) == 0 {
		return []AttachResult{}, nil
	}
	if s.emit != nil {
		names := make([]string, len(paths))
		for i, p := range paths {
			names[i] = filepath.Base(p)
		}
		s.emit(PickingEvent, Picking{Batch: batch, Names: names})
	}
	return s.attachPaths(ctx, paths, accepted)
}

// RemoveAttachment frees the attachment the user removed from the
// composer before sending, by its id and its file name (the same bytes may
// be attached as two files): its bytes are deleted once nothing holds or
// references them. An id or a name registered by no one is a no-op.
func (s *ChatService) RemoveAttachment(ctx context.Context, id, name string) error {
	if err := s.closed(); err != nil {
		return err
	}
	if s.attachments == nil {
		return fail(errors.New("chat: no attachment registrar"))
	}
	if err := s.attachments.Unregister(ctx, id, name); err != nil {
		return fail(fmt.Errorf("chat: %w", err))
	}
	return nil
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

// AttachBytes registers bytes the interface holds, a paste (E17-6), with
// their name and the media type the clipboard declares, against the
// accepted ids the message already holds, as attachPaths does: the count
// and the total size include them. A refusal is reported in the result,
// with the codes of the attachment rules, as a failure to store the bytes
// is (internal). The declared type is not trusted:
// the content decides the media type and the kind (ADR 0030); the declared
// type only names bytes that come without a name ("pasted.png"). The
// interface names what it pastes ("Pasted image 14:05.png").
func (s *ChatService) AttachBytes(ctx context.Context, name, mediaType string, data []byte, accepted []string) (AttachResult, error) {
	if err := s.closed(); err != nil {
		return AttachResult{}, err
	}
	if s.attachments == nil {
		return AttachResult{}, fail(errors.New("chat: no attachment registrar"))
	}
	if name == "" {
		base, _, _ := mime.ParseMediaType(mediaType)
		name = pastedName + pastedExtensions[base]
	}
	name = filepath.Base(name)
	r := AttachResult{Name: name}
	limits := attachment.EffectiveLimits(s.limits())
	err := checkWith(limits, s.attachments.Held(accepted), name, int64(len(data)))
	var parts []ports.AttachmentPart
	if err == nil {
		parts, err = s.attachments.Register(ctx, attachment.File{Name: name, Data: data})
	}
	if err != nil {
		r.Error = payload(fmt.Errorf("chat: %w", err))
		return r, nil
	}
	info := s.registeredInfo(ctx, parts[0], data)
	r.Attachment, r.Name = &info, parts[0].Name
	return r, nil
}

// AttachmentLimitsView is what the composer needs of the attachment
// settings: the length, in characters, above which a pasted text is
// attached as a text file instead of filling the field, and the sizes it
// checks before reading a pasted file, in bytes (E17-6), and the longest
// audio, in seconds, at which a dictation stops by itself (E17-14).
type AttachmentLimitsView struct {
	PasteTextChars  int   `json:"pasteTextChars"`
	MaxFileBytes    int64 `json:"maxFileBytes"`
	MaxMessageBytes int64 `json:"maxMessageBytes"`
	MaxAudioSeconds int64 `json:"maxAudioSeconds"`
}

// AttachmentLimits returns the attachment settings the composer applies
// itself, the defaults filled in.
func (s *ChatService) AttachmentLimits() (AttachmentLimitsView, error) {
	if err := s.closed(); err != nil {
		return AttachmentLimitsView{}, err
	}
	l := attachment.EffectiveLimits(s.limits())
	return AttachmentLimitsView{
		PasteTextChars: l.PasteTextChars, MaxFileBytes: l.MaxFileBytes, MaxMessageBytes: l.MaxMessageBytes,
		MaxAudioSeconds: int64(l.MaxAudioDuration / time.Second),
	}, nil
}
