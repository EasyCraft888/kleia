package agent

import (
	"fmt"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// nativeOnly lists the attachment kinds a model can read only natively:
// nothing turns them into text, so a model without the capability cannot
// read them at all. The value names the kind in the placeholder the model
// reads instead. Every other kind is turned into text the model reads,
// whatever the model (E17-9 to E17-11); a PDF goes native only when E17-10
// decides so.
var nativeOnly = map[ports.AttachmentKind]string{
	ports.AttachmentImage: "images",
}

// native returns the kind and file name of a part that needs the model to
// read it natively ("" for an inline image, which has no name).
func native(p ports.Part) (ports.AttachmentKind, string, bool) {
	switch p := p.(type) {
	case ports.ImagePart:
		return ports.AttachmentImage, "", true
	case ports.AttachmentPart:
		if _, ok := nativeOnly[p.Kind]; ok {
			return p.Kind, p.Name, true
		}
	}
	return "", "", false
}

// checkParts refuses the parts of a new message the model cannot read: an
// attachment is never dropped silently.
func checkParts(parts []ports.Part, caps ports.Capabilities, model string) error {
	for _, p := range parts {
		if kind, _, ok := native(p); ok && !caps.Reads(kind) {
			return fmt.Errorf("agent : %w", errcode.New(errcode.AttachmentUnsupportedByModel, "kind", string(kind), "model", model))
		}
	}
	return nil
}

// Unreadable lists the attachments of the messages the model cannot read,
// by file name ("" for an inline image).
func Unreadable(msgs []ports.Message, caps ports.Capabilities) []string {
	var out []string
	for _, m := range msgs {
		for _, p := range m.Parts {
			if kind, name, ok := native(p); ok && !caps.Reads(kind) {
				out = append(out, name)
			}
		}
	}
	return out
}

// Placeholder is the text the model reads in place of an attachment it
// cannot read.
func Placeholder(kind ports.AttachmentKind, name string) string {
	noun := nativeOnly[kind]
	if noun == "" {
		noun = string(kind) + " files"
	}
	if name == "" {
		return fmt.Sprintf("[%s — not shown, the current model can't read %s]", kind, noun)
	}
	return fmt.Sprintf("[%s: %s — not shown, the current model can't read %s]", kind, name, noun)
}

// omitUnreadable replaces, in a copy of the messages, each attachment the
// model cannot read by its placeholder: the history of a conversation that
// switched to a model without image support. The messages are not touched.
func omitUnreadable(msgs []ports.Message, caps ports.Capabilities) []ports.Message {
	if len(Unreadable(msgs, caps)) == 0 {
		return msgs
	}
	out := make([]ports.Message, len(msgs))
	for i, m := range msgs {
		parts := make([]ports.Part, len(m.Parts))
		for j, p := range m.Parts {
			if kind, name, ok := native(p); ok && !caps.Reads(kind) {
				// On its own line: adapters join the text parts of a message.
				p = ports.TextPart{Text: "\n" + Placeholder(kind, name) + "\n"}
			}
			parts[j] = p
		}
		m.Parts = parts
		out[i] = m
	}
	return out
}
