package ports

import (
	"context"
	"errors"
	"time"
)

// AttachmentStore keeps the bytes of the attachments, content-addressed: the
// id of a blob is the hex SHA-256 of its bytes (ADR 0030). Storing the same
// bytes twice keeps one blob and returns the same id.
type AttachmentStore interface {
	// Put stores the bytes and returns their id.
	Put(ctx context.Context, data []byte) (string, error)
	// Get returns the bytes of a blob; ErrAttachmentNotFound if there is
	// none with that id.
	Get(ctx context.Context, id string) ([]byte, error)
	// Has tells whether a blob is stored, without reading it.
	Has(ctx context.Context, id string) (bool, error)
	// Delete removes a blob; deleting a missing blob is not an error.
	Delete(ctx context.Context, id string) error
	// List returns every stored blob, in no particular order (the sweep of
	// unreferenced blobs).
	List(ctx context.Context) ([]StoredBlob, error)
}

// StoredBlob is a blob of the AttachmentStore: its id and when its bytes
// were last stored (a Put of bytes already there counts).
type StoredBlob struct {
	ID       string
	StoredAt time.Time
}

// ErrAttachmentNotFound reports an unknown attachment id.
var ErrAttachmentNotFound = errors.New("attachment not found")

// AttachmentRef names one attachment of a message to send: the id of its
// bytes and the name of the file the user attached. The same bytes
// attached as two files are two refs with one id.
type AttachmentRef struct {
	ID   string
	Name string
	// Overflow is what the user chose for a text over the text budget;
	// empty: nothing chosen.
	Overflow OverflowChoice
	// External marks a file of external content, known when it was
	// attached (an artifact read back, ADR 0088): sending it marks the
	// conversation contaminated. Set by Kleia, never by the interface.
	External bool
}

// OverflowChoice is the user's choice for a text attachment over the text
// budget (ADR 0030): send its head, or its summary. Removing it is the
// third choice, which sends nothing.
type OverflowChoice string

// The choices for a text over the budget.
const (
	OverflowTruncate  OverflowChoice = "truncate"
	OverflowSummarize OverflowChoice = "summary"
)

// AttachmentLimits are the limits on attachments, in the settings. A zero
// field takes its default value.
type AttachmentLimits struct {
	MaxFileBytes    int64 // per file
	MaxCount        int   // per message
	MaxMessageBytes int64 // all the files of a message together
	// MaxTextBytes is the text budget of one attachment, decoded, in bytes:
	// above it the user chooses to send its head or a summary.
	MaxTextBytes int64
	// PasteTextChars is the length, in characters, above which a text
	// pasted into the composer is attached as a text file instead of
	// filling the field (E17-6).
	PasteTextChars int
	// MaxPDFPages is the page count a PDF may have: above it, it is refused
	// when attached (E17-10).
	MaxPDFPages int
	// MaxSheetRows is the number of rows of one sheet of a spreadsheet the
	// model reads: a longer sheet keeps its header row and its first rows,
	// then a marker says how many were left out (E17-11).
	MaxSheetRows int
	// MaxAudioDuration is the longest audio or video transcribed: a longer
	// one is refused (E17-13).
	MaxAudioDuration time.Duration
}

// ImageConverter turns a photo of a format Kleia does not decode (HEIC,
// HEIF) into a JPEG, where the platform has a converter (sips on macOS).
// ToJPEG fails with ErrConversionUnavailable on a platform without one.
type ImageConverter interface {
	ToJPEG(ctx context.Context, data []byte) ([]byte, error)
}

// ErrConversionUnavailable reports a platform with no image converter.
var ErrConversionUnavailable = errors.New("image conversion unavailable on this platform")

// TextExtractor extracts the text of a document, locally: the text of a PDF
// for a model that does not read PDFs natively (E17-10); Office documents
// (E17-11) and OCR (E13-5) reuse it. mediaType is the type detected from
// the bytes. A document that cannot be opened without a password is
// ErrDocumentEncrypted; one the extractor cannot read (damaged, of a format
// it does not take, over one of its resource limits) is
// ErrDocumentUnreadable.
type TextExtractor interface {
	Extract(ctx context.Context, data []byte, mediaType string) (ExtractedText, error)
}

// EPUBMediaType is the media type of an EPUB book.
const EPUBMediaType = "application/epub+zip"

// ExtractedText is the text of a document: the text of each page, in
// order, for a document made of pages (a page without a text layer, a
// scanned one, is empty); the text of each chapter, in order, for a book
// (ADR 0067); the whole text otherwise. Module is the id of the module of
// document analysis that produced it, when a router read it.
type ExtractedText struct {
	Pages    []string
	Chapters []ExtractedChapter
	Text     string
	Module   string
}

// ExtractedChapter is a chapter of a book: its title, empty for the text
// before the first titled chapter, and its text.
type ExtractedChapter struct {
	Title string
	Text  string
}

// The failures of a TextExtractor.
var (
	ErrDocumentEncrypted  = errors.New("document encrypted")
	ErrDocumentUnreadable = errors.New("document unreadable")
)
