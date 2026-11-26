package gmail

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/easycraft/kleia/internal/modules/email"
)

// The attachments of a message, for the index (ADR 0068 § Attachments):
// described from the parts of its full format, read with
// messages.attachments.get, or from the part itself when Gmail inlines a
// small one.

var _ email.AttachmentReader = (*Mailbox)(nil)

// Attachments describes the attachments of a message.
func (m *Mailbox) Attachments(ctx context.Context, id email.MessageID) ([]email.AttachmentPart, error) {
	parts, err := m.attachmentParts(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]email.AttachmentPart, 0, len(parts))
	for i, p := range parts {
		out = append(out, email.AttachmentPart{Index: i + 1, Attachment: email.Attachment{
			Name: p.Filename, ContentType: p.MimeType, Size: p.Body.Size,
		}})
	}
	return out, nil
}

// ReadAttachment reads the bytes of an attachment of a message.
func (m *Mailbox) ReadAttachment(ctx context.Context, id email.MessageID, index int) ([]byte, error) {
	parts, err := m.attachmentParts(ctx, id)
	if err != nil {
		return nil, err
	}
	if index < 1 || index > len(parts) {
		return nil, fmt.Errorf("%w: no attachment %d", email.ErrMessageNotFound, index)
	}
	p := parts[index-1]
	data := p.Body.Data
	if p.Body.AttachmentID != "" {
		var body struct {
			Data string `json:"data"`
		}
		path := "messages/" + string(id) + "/attachments/" + url.PathEscape(p.Body.AttachmentID)
		if err := m.c.do(ctx, request{method: http.MethodGet, path: path}, &body, nil); err != nil {
			return nil, readError(err)
		}
		data = body.Data
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(data, "="))
	if err != nil {
		return nil, fmt.Errorf("%w: damaged attachment", email.ErrMessageNotFound)
	}
	return raw, nil
}

// attachmentParts are the attachments of a message, in the order of the
// message: its files but those shown inside its HTML body.
func (m *Mailbox) attachmentParts(ctx context.Context, id email.MessageID) ([]*part, error) {
	msg, err := m.message(ctx, id, "full", nil)
	if err != nil {
		return nil, err
	}
	var out []*part
	msg.Payload.walk(func(p *part) {
		if p.attachment() && !p.inline() {
			out = append(out, p)
		}
	})
	return out, nil
}

// inline tells a part shown inside the HTML body: declared inline, with
// the Content-ID the body refers to it by.
func (p *part) inline() bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(p.header("Content-Disposition"))), "inline") &&
		p.header("Content-ID") != ""
}
