package ports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// LLM is the port of a model provider. Complete returns a stream
// of events, closed by the adapter after a Done or a Failure.
type LLM interface {
	Complete(ctx context.Context, req Request) (<-chan Event, error)
	Capabilities() Capabilities
}

// Request is a neutral request, independent of the provider.
type Request struct {
	Model       string
	System      string
	Messages    []Message
	Tools       []ToolSpec
	MaxTokens   int
	Temperature *float64
}

// Role is the author of a message.
type Role string

// Possible roles of a message.
const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Origin is the provenance of a message's content. External content is
// wrapped by the adapter and makes the conversation contaminated.
type Origin string

// Possible provenances of a message.
const (
	OriginUser     Origin = "user"
	OriginModel    Origin = "model"
	OriginTool     Origin = "tool"
	OriginExternal Origin = "external"
)

// Message is a message of the history, split into parts.
type Message struct {
	Role   Role
	Parts  []Part
	Origin Origin
	// At is when the message was added to the conversation (zero: unknown).
	// It is never sent to the model.
	At time.Time
	// Usage is the consumption of the model call that produced an assistant
	// message (nil: unknown, e.g. recorded before E7-14). Its cost is the
	// one computed at the time of the exchange.
	Usage *MessageUsage
}

// MessageUsage is the token usage and cost of one model call.
type MessageUsage struct {
	Provider     string
	Model        string
	InputTokens  int
	OutputTokens int
	// CacheReadTokens and CacheWriteTokens are the parts of InputTokens read
	// from and written to the provider's prompt cache.
	CacheReadTokens  int
	CacheWriteTokens int
	Cost             float64
	// Reported: Cost is the amount the provider charged, as it reported it
	// (OpenRouter), in US dollars, rather than computed from a price grid.
	Reported bool
	// Priced: the cost is known: reported by the provider, or the model was
	// in a price grid (a remote model missing from it has an unknown cost).
	Priced bool
	// Local: the model runs locally (cost zero).
	Local bool
	// SkillTokens estimates the tokens of skills in the call's request: the
	// index and the skills loaded so far (E18-9); included in InputTokens.
	SkillTokens int
}

// Part is a part of a message. The interface is closed: only the
// variants of this package implement it.
type Part interface{ isPart() }

// TextPart is a text part.
type TextPart struct {
	Text string
}

// ToolCallPart is a tool call request issued by the model.
type ToolCallPart struct {
	ID   string
	Name string
	Args json.RawMessage
}

// ToolResultPart is the result of a tool call, returned to the model.
// Untrusted is set by the Command, never by the tool handler.
type ToolResultPart struct {
	CallID    string
	Content   string
	IsError   bool
	Untrusted bool
	// Data is the structured data for the result view (ADR 0011); never
	// sent to the model.
	Data json.RawMessage
	// Usage are the model calls the tool made, priced at the time of the
	// exchange (ADR 0060; a sub-agent's are written back on its delegate
	// call through ports.LateResult, ADR 0061); never sent to the model.
	Usage []MessageUsage
}

// ImagePart is an image attached to a message.
type ImagePart struct {
	MediaType string
	Data      []byte
}

// DocumentPart is a PDF document a model reads natively (E17-10): the
// agent resolves a PDF attachment into one, in the request only; it is
// never stored.
type DocumentPart struct {
	Name      string
	MediaType string
	Data      []byte
}

// AttachmentPart is a file the user attached to a message. It carries the
// metadata only: the bytes are in the AttachmentStore, under ID (the SHA-256
// of the content). An attachment has the user's provenance (ADR 0030): it
// never taints the conversation. The agent turns it into what the model
// can read before a request; a provider adapter never receives one.
type AttachmentPart struct {
	ID        string
	Name      string // the original file name, for display only
	MediaType string // detected from the content, never from the name
	Size      int64  // in bytes
	Kind      AttachmentKind
	// Pages is the page count of a document; zero: unknown.
	Pages int
	// Duration is the length of an audio or video file; zero: unknown.
	Duration time.Duration
	// Lines is the line count of a text file, once decoded; zero: unknown.
	Lines int
	// Width and Height are the pixel size of an image, as displayed (its
	// EXIF orientation applied); zero: unknown. They estimate its tokens
	// (E17-15).
	Width, Height int
	// TextBytes is the length of the text a model reads of a document read
	// as text, decoded or extracted (page markers included), before any
	// budget; zero: unknown. It estimates its tokens (E17-15).
	TextBytes int64
	// Derived is what the model reads in place of a text over the text
	// budget, as the user chose it (E17-9); nil: the content itself.
	Derived *AttachmentDerived
	// Sheets are the sheets of a spreadsheet cut to the row limit when the
	// model read it (E17-11); nil: none was cut.
	Sheets []SheetCut
	// Transcript is the transcript of an audio or video file, stored as a
	// blob of its own (E17-13, ADR 0038): the model reads it in place of
	// the sound; nil: not transcribed.
	Transcript *AttachmentTranscript
}

// AttachmentTranscript is the transcript of an audio or video attachment:
// the blob that holds it, derived from the bytes of the file, and what
// decoded the file ("ffmpeg-system", "" when sent as it is).
type AttachmentTranscript struct {
	ID      string
	Decoder string
}

// SheetCut is a sheet of a spreadsheet the model reads the first rows of:
// Shown of its Total rows, its header row aside.
type SheetCut struct {
	Sheet string
	Shown int
	Total int
}

// AttachmentDerived is how a text attachment over the text budget reaches
// the model: its head, or a summary stored as a blob of its own.
type AttachmentDerived struct {
	Mode DerivedMode
	// ID is the blob of the derived text (a summary); empty for a head,
	// which is cut from the original again on each request.
	ID string
	// Chunks is the number of parts a summary was made from.
	Chunks int
	// Lines is the number of lines of the head the model reads.
	Lines int
	// Bytes is the length of a summary; zero: unknown (E17-15).
	Bytes int64
}

// DerivedMode is the form a text over the text budget takes.
type DerivedMode string

// The forms of a text over the budget.
const (
	DerivedTruncated DerivedMode = "truncated"
	DerivedSummary   DerivedMode = "summary"
)

// AttachmentKind is the family of an attachment, derived from its media type.
type AttachmentKind string

// The kinds of attachments.
const (
	AttachmentImage  AttachmentKind = "image"
	AttachmentText   AttachmentKind = "text"
	AttachmentPDF    AttachmentKind = "pdf"
	AttachmentOffice AttachmentKind = "office"
	AttachmentAudio  AttachmentKind = "audio"
	AttachmentVideo  AttachmentKind = "video"
)

// ProviderPart carries provider-specific data (signed reasoning
// blocks...), replayed as is by the adapter that produced
// them and ignored by the others.
type ProviderPart struct {
	Provider string
	Data     json.RawMessage
}

// TurnFailurePart marks a turn that ended in an error (ADR 0089): the
// error's code and params, never human text. It is alone in its message,
// at the end of the history, and never sent to the model.
type TurnFailurePart struct {
	Code   string
	Params map[string]string
}

func (TextPart) isPart()        {}
func (ProviderPart) isPart()    {}
func (ToolCallPart) isPart()    {}
func (ToolResultPart) isPart()  {}
func (ImagePart) isPart()       {}
func (AttachmentPart) isPart()  {}
func (DocumentPart) isPart()    {}
func (TurnFailurePart) isPart() {}

// ToolSpec describes a tool as it is presented to the model.
type ToolSpec struct {
	Name        string
	Description string
	InputSchema json.RawMessage
}

// Event is an event of the stream returned by Complete. The interface is closed.
type Event interface{ isEvent() }

// TextDelta is a piece of text, displayed as it streams in.
type TextDelta struct {
	Text string
}

// ToolCall is a complete tool call request.
type ToolCall struct {
	ID   string
	Name string
	Args json.RawMessage
}

// Done ends the stream normally.
type Done struct {
	Reason StopReason
	Usage  Usage
}

// Failure ends the stream on an error. Retryable tells that a new
// attempt has a chance to succeed (network, rate limit).
type Failure struct {
	Err       error
	Retryable bool
}

// Failures of a model provider. Adapters wrap them in a ModelError; callers
// test them with errors.Is, never an adapter's own error.
var (
	// ErrModelUnauthorized: the provider refused the key, or none is saved.
	ErrModelUnauthorized = errors.New("model: unauthorized")
	// ErrModelUnreachable: no HTTP answer (connection refused, DNS, TLS,
	// connection lost).
	ErrModelUnreachable = errors.New("model: unreachable")
	// ErrModelTimeout: the provider sent nothing in time, nothing within the
	// model client's connection timeout, or no data for its inactivity
	// timeout (F1-3). It is an ErrModelUnreachable, never retried on its own.
	ErrModelTimeout = fmt.Errorf("%w: no answer in time", ErrModelUnreachable)
	// ErrModelRateLimited: the provider limits requests (429, an exhausted
	// quota excepted).
	ErrModelRateLimited = errors.New("model: rate limited")
	// ErrModelContextTooLong: the request exceeds the model's context.
	ErrModelContextTooLong = errors.New("model: context too long")
	// ErrModelNotFound: the model is unknown, or the address has no such path.
	ErrModelNotFound = errors.New("model: model not found")
)

// ModelError is a failure of a model provider. Provider is the id of the
// provider in the settings (empty: not named); Err wraps one of the
// ErrModel* sentinels with the original cause, or the cause alone for an
// unclassified failure.
type ModelError struct {
	Provider string
	Err      error
}

func (modelError *ModelError) Error() string {
	if modelError.Provider == "" {
		return "model provider: " + modelError.Err.Error()
	}
	return "model provider " + modelError.Provider + ": " + modelError.Err.Error()
}

// Unwrap returns the sentinel and the cause.
func (modelError *ModelError) Unwrap() error { return modelError.Err }

// RetryHint is implemented by a model failure that carries the delay the
// provider asked for (Retry-After).
type RetryHint interface {
	RetryAfter() (time.Duration, bool)
}

// ProviderData passes provider-specific data at the end of a response,
// to keep in the message as a ProviderPart.
type ProviderData struct {
	Provider string
	Data     json.RawMessage
}

func (TextDelta) isEvent()    {}
func (ProviderData) isEvent() {}
func (ToolCall) isEvent()     {}
func (Done) isEvent()         {}
func (Failure) isEvent()      {}

// StopReason is the reason generation stopped.
type StopReason string

// Possible stop reasons.
const (
	StopEndTurn   StopReason = "end_turn"
	StopToolUse   StopReason = "tool_use"
	StopMaxTokens StopReason = "max_tokens"
	StopCancelled StopReason = "cancelled"
	StopRefusal   StopReason = "refusal"
)

// Usage is the token consumption of a request.
type Usage struct {
	// InputTokens are all the input tokens, cached ones included.
	InputTokens  int
	OutputTokens int
	// CacheReadTokens are the part of InputTokens read from the prompt
	// cache, CacheWriteTokens the part written to it: both are billed at
	// their own rate.
	CacheReadTokens  int
	CacheWriteTokens int
	// Cost is the amount the provider reports it charged, in US dollars,
	// when Reported (OpenRouter); otherwise it is computed from a price grid.
	Cost     float64
	Reported bool
}

// Capabilities describes what a model can do.
type Capabilities struct {
	Tools bool
	// Images: the model reads images natively (ImagePart, AttachmentPart of
	// kind image).
	Images bool
	// PDF: the model reads PDF documents natively, pages included.
	PDF bool
	// MaxImageBytes is the size limit of one image, in bytes; zero: unknown.
	MaxImageBytes int64
	// MaxImages is the number of images one request may hold; zero: unknown.
	MaxImages int
	// MaxImageSide is the long side, in pixels, an image is downscaled to
	// before it is sent; zero: unknown (the agent's default applies).
	MaxImageSide int
	// MaxRequestImageBytes is the size all the images of one request may
	// add up to, counted base64-encoded; zero: no budget.
	MaxRequestImageBytes int64
	// MaxPDFPages and MaxPDFBytes are what the PDFs of one request may add
	// up to, read natively: their pages, and their size before encoding;
	// zero: no limit. The PDFs over them are read as extracted text.
	MaxPDFPages int
	MaxPDFBytes int64
	// ImageTokens is how the provider counts the input tokens of an image;
	// empty: unknown, counted as ImageTokensArea (E17-15).
	ImageTokens ImageTokenRule
	// MaxImagePixels is the pixel count the provider downscales a larger
	// image to before counting it; zero: none. It only estimates tokens:
	// Kleia does not downscale to it (E17-15).
	MaxImagePixels int
	ContextWindow  int
}

// ImageTokenRule is the rule by which a provider counts the input tokens of
// an image, from its size once prepared (attachment.ImageTokens).
type ImageTokenRule string

// The image token rules.
const (
	// ImageTokensArea: width × height / 750 (Anthropic).
	ImageTokensArea ImageTokenRule = "area"
	// ImageTokensTiles: 85 + 170 per tile of 512×512, once fitted in
	// 2048×2048 and its short side brought down to 768 (OpenAI, high
	// detail).
	ImageTokensTiles ImageTokenRule = "tiles"
)

// Reads tells whether the model reads an attachment kind natively. Only
// images and PDF documents can be read natively today; every other kind is
// turned into text before it reaches the model.
func (c Capabilities) Reads(kind AttachmentKind) bool {
	switch kind {
	case AttachmentImage:
		return c.Images
	case AttachmentPDF:
		return c.PDF
	default:
		return false
	}
}

// NativeKinds lists the attachment kinds the model reads natively.
func (c Capabilities) NativeKinds() []AttachmentKind {
	var out []AttachmentKind
	for _, k := range []AttachmentKind{AttachmentImage, AttachmentPDF} {
		if c.Reads(k) {
			out = append(out, k)
		}
	}
	return out
}
