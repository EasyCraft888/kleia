package outlook

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"

	"github.com/easycraft/kleia/internal/modules/email"
)

// The attachments of a message, for the index (ADR 0068 § Attachments):
// its file attachments (fileAttachment) that are not inline, described
// from their metadata, read one at a time with their contentBytes. An
// attached message or a link to a cloud file has no bytes to read.

var _ email.AttachmentReader = (*Mailbox)(nil)

// fileAttachment is the type of an attachment that holds a file.
const fileAttachment = "#microsoft.graph.fileAttachment"

// graphAttachment is an attachment as Graph describes it.
type graphAttachment struct {
	Type        string `json:"@odata.type"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
	IsInline    bool   `json:"isInline"`
}

// Attachments describes the attachments of a message.
func (m *Mailbox) Attachments(ctx context.Context, id email.MessageID) ([]email.AttachmentPart, error) {
	files, _, err := m.files(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]email.AttachmentPart, 0, len(files))
	for i, a := range files {
		out = append(out, email.AttachmentPart{Index: i + 1, Attachment: email.Attachment{
			Name: a.Name, ContentType: a.ContentType, Size: a.Size,
		}})
	}
	return out, nil
}

// ReadAttachment reads the bytes of an attachment of a message.
func (m *Mailbox) ReadAttachment(ctx context.Context, id email.MessageID, index int) ([]byte, error) {
	files, path, err := m.files(ctx, id)
	if err != nil {
		return nil, err
	}
	if index < 1 || index > len(files) {
		return nil, fmt.Errorf("%w: no attachment %d", email.ErrMessageNotFound, index)
	}
	var file struct {
		ContentBytes string `json:"contentBytes"`
	}
	r := request{method: http.MethodGet, path: path + "/attachments/" + url.PathEscape(files[index-1].ID)}
	if err := m.c.do(ctx, r, &file, nil); err != nil {
		return nil, readError(err, email.ErrMessageNotFound)
	}
	data, err := base64.StdEncoding.DecodeString(file.ContentBytes)
	if err != nil {
		return nil, fmt.Errorf("%w: damaged attachment", email.ErrMessageNotFound)
	}
	return data, nil
}

// files are the file attachments of a message that are not inline, in the
// order Graph gives them, and the path of the message.
func (m *Mailbox) files(ctx context.Context, id email.MessageID) ([]graphAttachment, string, error) {
	path, err := messagePath(id)
	if err != nil {
		return nil, "", err
	}
	// Every page, on Graph's own host only.
	var out []graphAttachment
	q := url.Values{"$select": {"id,name,contentType,size,isInline"}}
	err = pages(ctx, m.c, request{method: http.MethodGet, path: path + "/attachments", query: q}, email.ErrMessageNotFound, func(a graphAttachment) {
		if a.Type == fileAttachment && !a.IsInline {
			out = append(out, a)
		}
	})
	if err != nil {
		return nil, "", err
	}
	return out, path, nil
}
