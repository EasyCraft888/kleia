package sqlite

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// storedPart is the stored form of a message part: a union
// tagged by Type.
type storedPart struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Args      json.RawMessage `json:"args,omitempty"`
	CallID    string          `json:"callId,omitempty"`
	Content   string          `json:"content,omitempty"`
	IsError   bool            `json:"isError,omitempty"`
	Untrusted bool            `json:"untrusted,omitempty"`
	MediaType string          `json:"mediaType,omitempty"`
	Data      []byte          `json:"data,omitempty"`
	Provider  string          `json:"provider,omitempty"`
	Raw       json.RawMessage `json:"raw,omitempty"`
	// Usage are the model calls of a tool result (ADR 0060); none in the
	// rows saved before.
	Usage []storedUsage `json:"usage,omitempty"`
	Size  int64         `json:"size,omitempty"`
	Kind  string        `json:"kind,omitempty"`
	Pages int           `json:"pages,omitempty"`
	// DurationMs is the length of an audio or video attachment.
	DurationMs int64 `json:"durationMs,omitempty"`
	// Lines is the line count of a text attachment.
	Lines int `json:"lines,omitempty"`
	// Width and Height are the size of an image, TextBytes the length of
	// the text of a document: they estimate their tokens (E17-15).
	Width     int   `json:"width,omitempty"`
	Height    int   `json:"height,omitempty"`
	TextBytes int64 `json:"textBytes,omitempty"`
	// Derived is what the model reads of a text attachment over the text
	// budget; its id is a blob of the attachment store too.
	Derived *storedDerived `json:"derived,omitempty"`
	// Sheets are the sheets of a spreadsheet the model read the first rows
	// of (E17-11).
	Sheets []storedSheetCut `json:"sheets,omitempty"`
	// Transcript is the transcript of an audio or video attachment (E17-13);
	// its id is a blob of the attachment store too.
	Transcript *storedTranscript `json:"transcript,omitempty"`
	// Code and Params are the error of a failure marker (ADR 0089).
	Code   string            `json:"code,omitempty"`
	Params map[string]string `json:"params,omitempty"`
}

// storedTranscript is a ports.AttachmentTranscript.
type storedTranscript struct {
	ID      string `json:"id"`
	Decoder string `json:"decoder,omitempty"`
}

func storedTranscriptOf(transcript *ports.AttachmentTranscript) *storedTranscript {
	if transcript == nil {
		return nil
	}
	return &storedTranscript{ID: transcript.ID, Decoder: transcript.Decoder}
}

func (transcript *storedTranscript) transcript() *ports.AttachmentTranscript {
	if transcript == nil || transcript.ID == "" {
		return nil
	}
	return &ports.AttachmentTranscript{ID: transcript.ID, Decoder: transcript.Decoder}
}

// storedSheetCut is a ports.SheetCut.
type storedSheetCut struct {
	Sheet string `json:"sheet"`
	Shown int    `json:"shown"`
	Total int    `json:"total"`
}

// storedDerived is a ports.AttachmentDerived.
type storedDerived struct {
	Mode   string `json:"mode"`
	ID     string `json:"id,omitempty"`
	Chunks int    `json:"chunks,omitempty"`
	Lines  int    `json:"lines,omitempty"`
	Bytes  int64  `json:"bytes,omitempty"`
}

const (
	partText       = "text"
	partToolCall   = "tool_call"
	partToolResult = "tool_result"
	partImage      = "image"
	partProvider   = "provider"
	// partAttachment is metadata only: the bytes are in the attachment store
	// under "id" (ADR 0030).
	partAttachment = "attachment"
	// partFailure marks a turn that failed: an error code and its params
	// (ADR 0089).
	partFailure = "failure"
)

func encodeParts(parts []ports.Part) ([]byte, error) {
	out := make([]storedPart, 0, len(parts))
	for _, part := range parts {
		switch typed := part.(type) {
		case ports.TextPart:
			out = append(out, storedPart{Type: partText, Text: typed.Text})
		case ports.ToolCallPart:
			out = append(out, storedPart{Type: partToolCall, ID: typed.ID, Name: typed.Name, Args: typed.Args})
		case ports.ToolResultPart:
			// The view data goes in "raw": "data" is the bytes of an image (ADR 0011).
			out = append(out, storedPart{
				Type: partToolResult, CallID: typed.CallID, Content: typed.Content, IsError: typed.IsError, Untrusted: typed.Untrusted,
				Raw: typed.Data, Usage: storedUsages(typed.Usage),
			})
		case ports.ImagePart:
			out = append(out, storedPart{Type: partImage, MediaType: typed.MediaType, Data: typed.Data})
		case ports.ProviderPart:
			out = append(out, storedPart{Type: partProvider, Provider: typed.Provider, Raw: typed.Data})
		case ports.AttachmentPart:
			out = append(out, storedAttachment(typed))
		case ports.TurnFailurePart:
			out = append(out, storedPart{Type: partFailure, Code: typed.Code, Params: typed.Params})
		default:
			return nil, fmt.Errorf("unknown message part: %T", typed)
		}
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("parts: %w", err)
	}
	return encoded, nil
}

func decodeParts(data []byte) ([]ports.Part, error) {
	var stored []storedPart
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("parts: %w", err)
	}
	parts := make([]ports.Part, 0, len(stored))
	for _, part := range stored {
		switch part.Type {
		case partText:
			parts = append(parts, ports.TextPart{Text: part.Text})
		case partToolCall:
			parts = append(parts, ports.ToolCallPart{ID: part.ID, Name: part.Name, Args: part.Args})
		case partToolResult:
			parts = append(parts, ports.ToolResultPart{
				CallID: part.CallID, Content: part.Content, IsError: part.IsError, Untrusted: part.Untrusted,
				Data: part.Raw, Usage: part.usages(),
			})
		case partImage:
			parts = append(parts, ports.ImagePart{MediaType: part.MediaType, Data: part.Data})
		case partProvider:
			parts = append(parts, ports.ProviderPart{Provider: part.Provider, Data: part.Raw})
		case partAttachment:
			parts = append(parts, part.attachment())
		case partFailure:
			parts = append(parts, ports.TurnFailurePart{Code: part.Code, Params: part.Params})
		default:
			return nil, fmt.Errorf("unknown message part: %q", part.Type)
		}
	}
	return parts, nil
}

func storedUsages(usages []ports.MessageUsage) []storedUsage {
	if len(usages) == 0 {
		return nil
	}
	out := make([]storedUsage, len(usages))
	for i, usage := range usages {
		out[i] = storedUsage(usage)
	}
	return out
}

func (part storedPart) usages() []ports.MessageUsage {
	if len(part.Usage) == 0 {
		return nil
	}
	out := make([]ports.MessageUsage, len(part.Usage))
	for i, usage := range part.Usage {
		out[i] = ports.MessageUsage(usage)
	}
	return out
}

// searchableText returns the text of a message indexed for search: the
// texts and the tool results.
func searchableText(message ports.Message) string {
	var builder strings.Builder
	for _, part := range message.Parts {
		var text string
		switch typed := part.(type) {
		case ports.TextPart:
			text = typed.Text
		case ports.ToolResultPart:
			text = typed.Content
		default:
			continue
		}
		if builder.Len() > 0 {
			builder.WriteByte('\n')
		}
		builder.WriteString(text)
	}
	return builder.String()
}

func storedAttachment(part ports.AttachmentPart) storedPart {
	return storedPart{
		Type: partAttachment, ID: part.ID, Name: part.Name, MediaType: part.MediaType, Size: part.Size, Kind: string(part.Kind),
		Pages: part.Pages, DurationMs: part.Duration.Milliseconds(), Lines: part.Lines, Derived: storedDerivedOf(part.Derived),
		Sheets: storedSheets(part.Sheets), Transcript: storedTranscriptOf(part.Transcript),
		Width: part.Width, Height: part.Height, TextBytes: part.TextBytes,
	}
}

func storedSheets(cuts []ports.SheetCut) []storedSheetCut {
	if len(cuts) == 0 {
		return nil
	}
	out := make([]storedSheetCut, len(cuts))
	for i, cut := range cuts {
		out[i] = storedSheetCut(cut)
	}
	return out
}

func sheetCuts(stored []storedSheetCut) []ports.SheetCut {
	if len(stored) == 0 {
		return nil
	}
	out := make([]ports.SheetCut, len(stored))
	for i, cut := range stored {
		out[i] = ports.SheetCut(cut)
	}
	return out
}

func storedDerivedOf(derived *ports.AttachmentDerived) *storedDerived {
	if derived == nil {
		return nil
	}
	return &storedDerived{Mode: string(derived.Mode), ID: derived.ID, Chunks: derived.Chunks, Lines: derived.Lines, Bytes: derived.Bytes}
}

func (derived *storedDerived) derived() *ports.AttachmentDerived {
	if derived == nil {
		return nil
	}
	return &ports.AttachmentDerived{Mode: ports.DerivedMode(derived.Mode), ID: derived.ID, Chunks: derived.Chunks, Lines: derived.Lines, Bytes: derived.Bytes}
}

func (part storedPart) attachment() ports.AttachmentPart {
	return ports.AttachmentPart{
		ID: part.ID, Name: part.Name, MediaType: part.MediaType, Size: part.Size, Kind: ports.AttachmentKind(part.Kind),
		Pages: part.Pages, Duration: time.Duration(part.DurationMs) * time.Millisecond, Lines: part.Lines, Derived: part.Derived.derived(),
		Sheets: sheetCuts(part.Sheets), Transcript: part.Transcript.transcript(),
		Width: part.Width, Height: part.Height, TextBytes: part.TextBytes,
	}
}
