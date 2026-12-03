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
	for i, cut := range cuts {
		out[i] = SheetCutInfo{Sheet: cut.Sheet, Shown: cut.Shown, Total: cut.Total}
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

func attachmentInfo(part ports.AttachmentPart) AttachmentInfo {
	return AttachmentInfo{
		ID: part.ID, Name: part.Name, MediaType: part.MediaType, Size: part.Size, Kind: string(part.Kind), Available: true,
		Pages: part.Pages, DurationSeconds: part.Duration.Seconds(), Lines: part.Lines, Derived: derivedInfo(part.Derived),
		Sheets: sheetCuts(part.Sheets),
	}
}

func derivedInfo(derived *ports.AttachmentDerived) *DerivedInfo {
	if derived == nil {
		return nil
	}
	return &DerivedInfo{Mode: string(derived.Mode), Lines: derived.Lines, Chunks: derived.Chunks}
}

// registeredInfo is a file just registered, with its overflow when it is a
// document whose text is over the text budget of the settings (the model's
// window is checked at Send), and, for a PDF, whether it has no text, for a
// spreadsheet the sheets cut to the row limit.
func (service *ChatService) registeredInfo(ctx context.Context, part ports.AttachmentPart, data []byte) AttachmentInfo {
	info := attachmentInfo(part)
	if !attachment.IsDocument(part.Kind) || attachment.IsTranscribed(part.Kind) {
		// An audio or a video is measured once transcribed (Transcribe).
		return info
	}
	document, err := attachment.ReadDocument(ctx, service.extractor, service.limits(), part, data)
	// A scan, or a PDF kept for a model that reads PDFs while no module
	// reads its type (E38-9): its chip warns that its text is not read.
	if coded, ok := errcode.As(err); ok && (coded.Code == errcode.AttachmentNoTextLayer ||
		coded.Code == errcode.DocumentAnalysisNotConfigured && part.Kind == ports.AttachmentPDF) {
		info.NoText = true
	}
	if err != nil {
		return info
	}
	info.Sheets = sheetCuts(document.Sheets)
	if over, isOver := attachment.CheckText(document.Text, attachment.TextBudget(service.limits(), 0)); isOver {
		info.Overflow = &TextOverflow{Size: over.Size, Limit: over.Limit, Lines: over.Lines, KeptLines: over.KeptLines}
	}
	return info
}

func (service *ChatService) limits() ports.AttachmentLimits {
	if service.settings == nil {
		return ports.AttachmentLimits{}
	}
	return service.settings().Attachments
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
func (service *ChatService) attachPaths(ctx context.Context, paths, accepted []string) ([]AttachResult, error) {
	if service.attachments == nil {
		return nil, fail(errors.New("chat: no attachment registrar"))
	}
	limits := attachment.EffectiveLimits(service.limits())
	held := service.attachments.Held(accepted)
	results := make([]AttachResult, 0, len(paths))
	for _, path := range paths {
		part, info, err := service.attachPath(ctx, limits, held, path)
		result := AttachResult{Name: filepath.Base(path)}
		if err != nil {
			result.Error = payload(err)
		} else {
			result.Attachment, result.Name = &info, part.Name
			held = append(held, part)
		}
		results = append(results, result)
	}
	return results, nil
}

// attachPath registers one path, checked against the attachments the
// message holds.
func (service *ChatService) attachPath(ctx context.Context, limits ports.AttachmentLimits, held []ports.AttachmentPart, path string) (ports.AttachmentPart, AttachmentInfo, error) {
	picked, err := service.pick(path)
	if err != nil {
		return ports.AttachmentPart{}, AttachmentInfo{}, err
	}
	if err := checkWith(limits, held, picked.name, picked.size); err != nil {
		return ports.AttachmentPart{}, AttachmentInfo{}, err
	}
	file, err := readPicked(picked, limits)
	if err != nil {
		return ports.AttachmentPart{}, AttachmentInfo{}, err
	}
	// The file grew since its Stat.
	if err := checkWith(limits, held, file.Name, int64(len(file.Data))); err != nil {
		return ports.AttachmentPart{}, AttachmentInfo{}, err
	}
	parts, err := service.attachments.Register(ctx, file)
	if err != nil {
		return ports.AttachmentPart{}, AttachmentInfo{}, fmt.Errorf("chat: %w", err)
	}
	service.checkOrigin(ctx, parts[0].ID, picked.path, file.Data)
	return parts[0], service.registeredInfo(ctx, parts[0], file.Data), nil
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
func (service *ChatService) PickFiles(ctx context.Context, batch string, accepted []string) ([]AttachResult, error) {
	if service.picker == nil {
		return nil, fail(errors.New("chat: no file picker"))
	}
	paths, err := service.picker.PickFiles(ctx)
	if err != nil {
		return nil, fail(fmt.Errorf("chat: file dialog: %w", err))
	}
	if len(paths) == 0 {
		return []AttachResult{}, nil
	}
	if service.emit != nil {
		names := make([]string, len(paths))
		for i, path := range paths {
			names[i] = filepath.Base(path)
		}
		service.emit(PickingEvent, Picking{Batch: batch, Names: names})
	}
	return service.attachPaths(ctx, paths, accepted)
}

// RemoveAttachment frees the attachment the user removed from the
// composer before sending, by its id and its file name (the same bytes may
// be attached as two files): its bytes are deleted once nothing holds or
// references them. An id or a name registered by no one is a no-op.
func (service *ChatService) RemoveAttachment(ctx context.Context, id, name string) error {
	if service.attachments == nil {
		return fail(errors.New("chat: no attachment registrar"))
	}
	if err := service.attachments.Unregister(ctx, id, name); err != nil {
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
func (service *ChatService) pick(path string) (pickedFile, error) {
	name := filepath.Base(path)
	resolved, err := fsguard.OutsideProtected(path, service.protected)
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
func readPicked(picked pickedFile, limits ports.AttachmentLimits) (attachment.File, error) {
	file, err := os.Open(picked.path) //nolint:gosec // G304: a path the user picked or dropped, outside Kleia's protected zones
	if err != nil {
		return attachment.File{}, unreadable(picked.name, err)
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return attachment.File{}, unreadable(picked.name, err)
	}
	if !info.Mode().IsRegular() {
		return attachment.File{}, unreadable(picked.name, errors.New("not a regular file"))
	}
	if err := attachment.CheckSize(limits, picked.name, info.Size()); err != nil {
		return attachment.File{}, fmt.Errorf("chat: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(file, limits.MaxFileBytes+1))
	if err != nil {
		return attachment.File{}, unreadable(picked.name, err)
	}
	// The file grew since its Stat.
	if err := attachment.CheckSize(limits, picked.name, int64(len(data))); err != nil {
		return attachment.File{}, fmt.Errorf("chat: %w", err)
	}
	return attachment.File{Name: picked.name, Data: data}, nil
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
func (service *ChatService) AttachBytes(ctx context.Context, name, mediaType string, data []byte, accepted []string) (AttachResult, error) {
	if service.attachments == nil {
		return AttachResult{}, fail(errors.New("chat: no attachment registrar"))
	}
	if name == "" {
		base, _, _ := mime.ParseMediaType(mediaType)
		name = pastedName + pastedExtensions[base]
	}
	name = filepath.Base(name)
	result := AttachResult{Name: name}
	limits := attachment.EffectiveLimits(service.limits())
	err := checkWith(limits, service.attachments.Held(accepted), name, int64(len(data)))
	var parts []ports.AttachmentPart
	if err == nil {
		parts, err = service.attachments.Register(ctx, attachment.File{Name: name, Data: data})
	}
	if err != nil {
		result.Error = payload(fmt.Errorf("chat: %w", err))
		return result, nil
	}
	info := service.registeredInfo(ctx, parts[0], data)
	result.Attachment, result.Name = &info, parts[0].Name
	return result, nil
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
func (service *ChatService) AttachmentLimits() AttachmentLimitsView {
	limits := attachment.EffectiveLimits(service.limits())
	return AttachmentLimitsView{
		PasteTextChars: limits.PasteTextChars, MaxFileBytes: limits.MaxFileBytes, MaxMessageBytes: limits.MaxMessageBytes,
		MaxAudioSeconds: int64(limits.MaxAudioDuration / time.Second),
	}
}
