// Package attachment holds the rules of the files the user attaches to a
// message (ADR 0030): the media type is detected from the bytes, the limits
// of the settings are checked, the bytes go to the AttachmentStore and the
// message keeps an AttachmentPart, metadata only. The Keeper holds the
// attachments registered for a message until it is saved, and deletes the
// blobs no message references (a deleted conversation, an attachment never
// sent, the startup sweep).
package attachment

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"

	"github.com/easycraft/kleia/internal/domain/attachment/imageprep"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// The default limits, used when the settings leave one out.
const (
	DefaultMaxFileBytes    int64 = 32 << 20 // 32 MB per file
	DefaultMaxCount              = 10       // files per message
	DefaultMaxMessageBytes int64 = 64 << 20 // 64 MB per message
	DefaultPasteTextChars        = 5000     // characters of a pasted text typed in
)

// DefaultLimits returns the limits of a first installation.
func DefaultLimits() ports.AttachmentLimits {
	return ports.AttachmentLimits{
		MaxFileBytes: DefaultMaxFileBytes, MaxCount: DefaultMaxCount, MaxMessageBytes: DefaultMaxMessageBytes,
		MaxTextBytes: DefaultMaxTextBytes, PasteTextChars: DefaultPasteTextChars, MaxPDFPages: DefaultMaxPDFPages,
		MaxSheetRows: DefaultMaxSheetRows, MaxAudioDuration: DefaultMaxAudioDuration,
	}
}

// EffectiveLimits returns the limits with their zero fields set to the
// defaults: the limits that apply.
func EffectiveLimits(l ports.AttachmentLimits) ports.AttachmentLimits { return withDefaults(l) }

// withDefaults fills the zero fields of l with the defaults.
func withDefaults(l ports.AttachmentLimits) ports.AttachmentLimits {
	d := DefaultLimits()
	if l.MaxFileBytes <= 0 {
		l.MaxFileBytes = d.MaxFileBytes
	}
	if l.MaxCount <= 0 {
		l.MaxCount = d.MaxCount
	}
	if l.MaxMessageBytes <= 0 {
		l.MaxMessageBytes = d.MaxMessageBytes
	}
	if l.MaxTextBytes <= 0 {
		l.MaxTextBytes = d.MaxTextBytes
	}
	if l.PasteTextChars <= 0 {
		l.PasteTextChars = d.PasteTextChars
	}
	if l.MaxPDFPages <= 0 {
		l.MaxPDFPages = d.MaxPDFPages
	}
	if l.MaxSheetRows <= 0 {
		l.MaxSheetRows = d.MaxSheetRows
	}
	if l.MaxAudioDuration <= 0 {
		l.MaxAudioDuration = d.MaxAudioDuration
	}
	return l
}

// validID is the only form of an attachment id: the hex SHA-256 of its
// bytes (ADR 0030). An id is never trusted as a path.
var validID = regexp.MustCompile(`^[0-9a-f]{64}$`)

// IsID tells whether id has the form of an attachment id.
func IsID(id string) bool { return validID.MatchString(id) }

// File is a file the user attaches: its original name and its bytes.
type File struct {
	Name string
	Data []byte
}

// Add checks the files the user attaches to a message, then stores their
// bytes and returns their parts. accepted are the attachments the message
// already holds: the count and the total size include them. Every check
// happens before anything is stored, so a refusal stores nothing:
//   - a file over the per-file limit is attachment.too_large;
//   - a content of none of the kinds Kleia takes is
//     attachment.unsupported_type, a binary one (no known format, and not
//     text once decoded) attachment.binary, a legacy Office document (.doc,
//     .xls, .ppt) attachment.legacy_office and an encrypted Word, Excel or
//     PowerPoint document attachment.encrypted;
//   - an image whose header Kleia cannot decode is
//     attachment.image_unreadable, one of more than imageprep.MaxPixels
//     pixels attachment.image_too_large (read from the header only);
//   - more files than the limit is attachment.too_many;
//   - a total over the per-message limit is attachment.message_too_large.
func Add(ctx context.Context, store ports.AttachmentStore, limits ports.AttachmentLimits, accepted []ports.AttachmentPart, files ...File) ([]ports.AttachmentPart, error) {
	limits = withDefaults(limits)
	parts := make([]ports.AttachmentPart, 0, len(files))
	for _, f := range files {
		size := int64(len(f.Data))
		if err := CheckSize(limits, f.Name, size); err != nil {
			return nil, err
		}
		mediaType, kind, ok := Detect(f.Data)
		if err := refuseOffice(f.Name, mediaType); err != nil {
			return nil, err
		}
		switch {
		case !ok && mediaType == mediaUnknown:
			return nil, refuse(errcode.AttachmentBinary, "name", f.Name)
		case !ok:
			return nil, refuse(errcode.AttachmentUnsupportedType, "name", f.Name, "mediaType", mediaType)
		}
		part := ports.AttachmentPart{Name: f.Name, MediaType: mediaType, Size: size, Kind: kind}
		switch kind {
		case ports.AttachmentImage:
			w, h, err := checkImage(f.Name, f.Data)
			if err != nil {
				return nil, err
			}
			part.Width, part.Height = w, h
		case ports.AttachmentText:
			text, ok := DecodeText(f.Data, mediaType)
			if !ok {
				// A UTF-16 byte order mark before binary content.
				return nil, refuse(errcode.AttachmentBinary, "name", f.Name)
			}
			part.Lines, part.TextBytes = CountLines(text), int64(len(text))
		default:
		}
		parts = append(parts, part)
	}
	if err := CheckMessage(limits, append(slices.Clone(accepted), parts...)); err != nil {
		return nil, err
	}
	for i, f := range files {
		id, err := store.Put(ctx, f.Data)
		if err != nil {
			// The blobs already put are unreferenced: the startup sweep
			// removes them.
			return nil, fmt.Errorf("attachment: %w", err)
		}
		parts[i].ID = id
	}
	return parts, nil
}

// checkFiles checks the sizes and the count of files before their bytes are
// looked at: the checks of Add that need no content.
func checkFiles(limits ports.AttachmentLimits, files []File) error {
	parts := make([]ports.AttachmentPart, len(files))
	for i, f := range files {
		parts[i] = ports.AttachmentPart{Name: f.Name, Size: int64(len(f.Data))}
	}
	return CheckMessage(limits, parts)
}

// CheckSize refuses a file over the per-file limit (attachment.too_large),
// before its bytes are read.
func CheckSize(limits ports.AttachmentLimits, name string, size int64) error {
	limits = withDefaults(limits)
	if size > limits.MaxFileBytes {
		return refuse(errcode.AttachmentTooLarge, "name", name, "size", itoa(size), "limit", itoa(limits.MaxFileBytes))
	}
	return nil
}

// CheckMessage checks the attachments of one message against the limits:
// their number (attachment.too_many) and their total size
// (attachment.message_too_large), then each one's size
// (attachment.too_large).
func CheckMessage(limits ports.AttachmentLimits, parts []ports.AttachmentPart) error {
	limits = withDefaults(limits)
	if len(parts) > limits.MaxCount {
		return refuse(errcode.AttachmentTooMany, "count", strconv.Itoa(len(parts)), "limit", strconv.Itoa(limits.MaxCount))
	}
	var total int64
	for _, p := range parts {
		if err := CheckSize(limits, p.Name, p.Size); err != nil {
			return err
		}
		total += p.Size
	}
	if total > limits.MaxMessageBytes {
		return refuse(errcode.AttachmentMessageTooLarge, "size", itoa(total), "limit", itoa(limits.MaxMessageBytes))
	}
	return nil
}

// checkImage reads the header of an image: a decompression bomb or a
// corrupt file is refused at once, not when the message is sent. It
// returns its size as displayed: a JPEG turned a quarter by its EXIF
// orientation swaps its sides.
func checkImage(name string, data []byte) (width, height int, err error) {
	width, height, err = imageprep.Check(data)
	var tooLarge *imageprep.TooLargeError
	switch {
	case errors.As(err, &tooLarge):
		return 0, 0, refuse(errcode.AttachmentImageTooLarge, "name", name,
			"width", strconv.Itoa(tooLarge.Width), "height", strconv.Itoa(tooLarge.Height))
	case err != nil:
		return 0, 0, refuse(errcode.AttachmentImageUnreadable, "name", name)
	}
	if imageprep.Orientation(data) >= quarterTurned {
		width, height = height, width
	}
	return width, height, nil
}

// quarterTurned is the first EXIF orientation that turns an image a
// quarter (5 to 8): its sides swap once oriented.
const quarterTurned = 5

// refuse is a refusal with its error code and parameters.
func refuse(code errcode.Code, params ...string) error {
	return fmt.Errorf("attachment: %w", errcode.New(code, params...))
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
