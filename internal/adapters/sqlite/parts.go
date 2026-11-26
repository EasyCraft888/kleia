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
}

// storedTranscript is a ports.AttachmentTranscript.
type storedTranscript struct {
	ID      string `json:"id"`
	Decoder string `json:"decoder,omitempty"`
}

func storedTranscriptOf(t *ports.AttachmentTranscript) *storedTranscript {
	if t == nil {
		return nil
	}
	return &storedTranscript{ID: t.ID, Decoder: t.Decoder}
}

func (t *storedTranscript) transcript() *ports.AttachmentTranscript {
	if t == nil || t.ID == "" {
		return nil
	}
	return &ports.AttachmentTranscript{ID: t.ID, Decoder: t.Decoder}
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
)

func encodeParts(parts []ports.Part) ([]byte, error) {
	out := make([]storedPart, 0, len(parts))
	for _, p := range parts {
		switch p := p.(type) {
		case ports.TextPart:
			out = append(out, storedPart{Type: partText, Text: p.Text})
		case ports.ToolCallPart:
			out = append(out, storedPart{Type: partToolCall, ID: p.ID, Name: p.Name, Args: p.Args})
		case ports.ToolResultPart:
			// The view data goes in "raw": "data" is the bytes of an image (ADR 0011).
			out = append(out, storedPart{
				Type: partToolResult, CallID: p.CallID, Content: p.Content, IsError: p.IsError, Untrusted: p.Untrusted,
				Raw: p.Data, Usage: storedUsages(p.Usage),
			})
		case ports.ImagePart:
			out = append(out, storedPart{Type: partImage, MediaType: p.MediaType, Data: p.Data})
		case ports.ProviderPart:
			out = append(out, storedPart{Type: partProvider, Provider: p.Provider, Raw: p.Data})
		case ports.AttachmentPart:
			out = append(out, storedAttachment(p))
		default:
			return nil, fmt.Errorf("unknown message part: %T", p)
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("parts: %w", err)
	}
	return b, nil
}

func decodeParts(data []byte) ([]ports.Part, error) {
	var stored []storedPart
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("parts: %w", err)
	}
	parts := make([]ports.Part, 0, len(stored))
	for _, p := range stored {
		switch p.Type {
		case partText:
			parts = append(parts, ports.TextPart{Text: p.Text})
		case partToolCall:
			parts = append(parts, ports.ToolCallPart{ID: p.ID, Name: p.Name, Args: p.Args})
		case partToolResult:
			parts = append(parts, ports.ToolResultPart{
				CallID: p.CallID, Content: p.Content, IsError: p.IsError, Untrusted: p.Untrusted,
				Data: p.Raw, Usage: p.usages(),
			})
		case partImage:
			parts = append(parts, ports.ImagePart{MediaType: p.MediaType, Data: p.Data})
		case partProvider:
			parts = append(parts, ports.ProviderPart{Provider: p.Provider, Data: p.Raw})
		case partAttachment:
			parts = append(parts, p.attachment())
		default:
			return nil, fmt.Errorf("unknown message part: %q", p.Type)
		}
	}
	return parts, nil
}

func storedUsages(us []ports.MessageUsage) []storedUsage {
	if len(us) == 0 {
		return nil
	}
	out := make([]storedUsage, len(us))
	for i, u := range us {
		out[i] = storedUsage(u)
	}
	return out
}

func (p storedPart) usages() []ports.MessageUsage {
	if len(p.Usage) == 0 {
		return nil
	}
	out := make([]ports.MessageUsage, len(p.Usage))
	for i, u := range p.Usage {
		out[i] = ports.MessageUsage(u)
	}
	return out
}

// searchableText returns the text of a message indexed for search: the
// texts and the tool results.
func searchableText(m ports.Message) string {
	var b strings.Builder
	for _, p := range m.Parts {
		var s string
		switch p := p.(type) {
		case ports.TextPart:
			s = p.Text
		case ports.ToolResultPart:
			s = p.Content
		default:
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(s)
	}
	return b.String()
}

func storedAttachment(p ports.AttachmentPart) storedPart {
	return storedPart{
		Type: partAttachment, ID: p.ID, Name: p.Name, MediaType: p.MediaType, Size: p.Size, Kind: string(p.Kind),
		Pages: p.Pages, DurationMs: p.Duration.Milliseconds(), Lines: p.Lines, Derived: storedDerivedOf(p.Derived),
		Sheets: storedSheets(p.Sheets), Transcript: storedTranscriptOf(p.Transcript),
		Width: p.Width, Height: p.Height, TextBytes: p.TextBytes,
	}
}

func storedSheets(cuts []ports.SheetCut) []storedSheetCut {
	if len(cuts) == 0 {
		return nil
	}
	out := make([]storedSheetCut, len(cuts))
	for i, c := range cuts {
		out[i] = storedSheetCut(c)
	}
	return out
}

func sheetCuts(stored []storedSheetCut) []ports.SheetCut {
	if len(stored) == 0 {
		return nil
	}
	out := make([]ports.SheetCut, len(stored))
	for i, c := range stored {
		out[i] = ports.SheetCut(c)
	}
	return out
}

func storedDerivedOf(d *ports.AttachmentDerived) *storedDerived {
	if d == nil {
		return nil
	}
	return &storedDerived{Mode: string(d.Mode), ID: d.ID, Chunks: d.Chunks, Lines: d.Lines, Bytes: d.Bytes}
}

func (d *storedDerived) derived() *ports.AttachmentDerived {
	if d == nil {
		return nil
	}
	return &ports.AttachmentDerived{Mode: ports.DerivedMode(d.Mode), ID: d.ID, Chunks: d.Chunks, Lines: d.Lines, Bytes: d.Bytes}
}

func (p storedPart) attachment() ports.AttachmentPart {
	return ports.AttachmentPart{
		ID: p.ID, Name: p.Name, MediaType: p.MediaType, Size: p.Size, Kind: ports.AttachmentKind(p.Kind),
		Pages: p.Pages, Duration: time.Duration(p.DurationMs) * time.Millisecond, Lines: p.Lines, Derived: p.Derived.derived(),
		Sheets: sheetCuts(p.Sheets), Transcript: p.Transcript.transcript(),
		Width: p.Width, Height: p.Height, TextBytes: p.TextBytes,
	}
}
