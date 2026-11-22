package ports

import (
	"context"
	"encoding/json"
	"time"
)

// LLM est le port d'un fournisseur de modèle. Complete renvoie un flux
// d'événements, fermé par l'adaptateur après un Done ou un Failure.
type LLM interface {
	Complete(ctx context.Context, req Request) (<-chan Event, error)
	Capabilities() Capabilities
}

// Request est une requête neutre, indépendante du fournisseur.
type Request struct {
	Model       string
	System      string
	Messages    []Message
	Tools       []ToolSpec
	MaxTokens   int
	Temperature *float64
}

// Role indique l'auteur d'un message.
type Role string

// Rôles possibles d'un message.
const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Origin indique la provenance du contenu d'un message. Un contenu externe est
// encapsulé par l'adaptateur et rend la conversation contaminée.
type Origin string

// Provenances possibles d'un message.
const (
	OriginUser     Origin = "user"
	OriginModel    Origin = "model"
	OriginTool     Origin = "tool"
	OriginExternal Origin = "external"
)

// Message est un message de l'historique, découpé en parties.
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
	Cost         float64
	// Priced: the model was in the price grid (a remote model missing from it
	// has an unknown cost).
	Priced bool
	// Local: the model runs locally (cost zero).
	Local bool
	// SkillTokens estimates the tokens of skills in the call's request: the
	// index and the skills loaded so far (E18-9); included in InputTokens.
	SkillTokens int
}

// Part est une partie de message. L'interface est fermée : seules les
// variantes de ce package l'implémentent.
type Part interface{ isPart() }

// TextPart est une partie texte.
type TextPart struct {
	Text string
}

// ToolCallPart est une demande d'appel d'outil émise par le modèle.
type ToolCallPart struct {
	ID   string
	Name string
	Args json.RawMessage
}

// ToolResultPart est le résultat d'un appel d'outil, renvoyé au modèle.
// Untrusted est fixé par la Command, jamais par le handler de l'outil.
type ToolResultPart struct {
	CallID    string
	Content   string
	IsError   bool
	Untrusted bool
	// Data is the structured data for the result view (ADR 0011); never
	// sent to the model.
	Data json.RawMessage
}

// ImagePart est une image jointe à un message.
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
// decoded the file ("ffmpeg-downloaded").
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

// ProviderPart transporte des données propres à un fournisseur (blocs de
// raisonnement signés…), rejouées telles quelles par l'adaptateur qui les a
// produites et ignorées par les autres.
type ProviderPart struct {
	Provider string
	Data     json.RawMessage
}

func (TextPart) isPart()       {}
func (ProviderPart) isPart()   {}
func (ToolCallPart) isPart()   {}
func (ToolResultPart) isPart() {}
func (ImagePart) isPart()      {}
func (AttachmentPart) isPart() {}
func (DocumentPart) isPart()   {}

// ToolSpec décrit un outil tel qu'il est présenté au modèle.
type ToolSpec struct {
	Name        string
	Description string
	InputSchema json.RawMessage
}

// Event est un événement du flux renvoyé par Complete. L'interface est fermée.
type Event interface{ isEvent() }

// TextDelta est un morceau de texte, affiché au fil de l'eau.
type TextDelta struct {
	Text string
}

// ToolCall est une demande d'appel d'outil complète.
type ToolCall struct {
	ID   string
	Name string
	Args json.RawMessage
}

// Done termine le flux normalement.
type Done struct {
	Reason StopReason
	Usage  Usage
}

// Failure termine le flux sur une erreur. Retryable indique qu'une nouvelle
// tentative a des chances d'aboutir (réseau, limite de débit).
type Failure struct {
	Err       error
	Retryable bool
}

// ProviderData transmet en fin de réponse des données propres au fournisseur,
// à conserver dans le message sous forme de ProviderPart.
type ProviderData struct {
	Provider string
	Data     json.RawMessage
}

func (TextDelta) isEvent()    {}
func (ProviderData) isEvent() {}
func (ToolCall) isEvent()     {}
func (Done) isEvent()         {}
func (Failure) isEvent()      {}

// StopReason est la raison de l'arrêt de la génération.
type StopReason string

// Raisons d'arrêt possibles.
const (
	StopEndTurn   StopReason = "end_turn"
	StopToolUse   StopReason = "tool_use"
	StopMaxTokens StopReason = "max_tokens"
	StopCancelled StopReason = "cancelled"
	StopRefusal   StopReason = "refusal"
)

// Usage est la consommation de tokens d'une requête.
type Usage struct {
	InputTokens  int
	OutputTokens int
}

// Capabilities décrit ce que sait faire un modèle.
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
