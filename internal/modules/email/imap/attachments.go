package imap

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message"

	"github.com/easycraft/kleia/internal/modules/email"
)

// The attachments of a message, for the index (ADR 0068 § Attachments):
// described from its BODYSTRUCTURE, read part by part with BODY.PEEK[part],
// never the whole message, and never marked read.

var (
	_ email.AttachmentReader  = (*Mailbox)(nil)
	_ email.AttachmentSession = (*Mailbox)(nil)
)

// Attachments describes the attachments of a message.
func (m *Mailbox) Attachments(ctx context.Context, id email.MessageID) ([]email.AttachmentPart, error) {
	var out []email.AttachmentPart
	err := m.AttachmentSession(ctx, func(r email.AttachmentReader) error {
		var err error
		out, err = r.Attachments(ctx, id)
		return err //nolint:wrapcheck // this adapter's own errors
	})
	return out, err
}

// ReadAttachment reads the decoded bytes of an attachment of a message.
func (m *Mailbox) ReadAttachment(ctx context.Context, id email.MessageID, index int) ([]byte, error) {
	var out []byte
	err := m.AttachmentSession(ctx, func(r email.AttachmentReader) error {
		var err error
		out, err = r.ReadAttachment(ctx, id, index)
		return err //nolint:wrapcheck // this adapter's own errors
	})
	return out, err
}

// AttachmentSession reads attachments over one session.
func (m *Mailbox) AttachmentSession(ctx context.Context, read func(r email.AttachmentReader) error) error {
	return m.session(ctx, func(c *imapclient.Client) error { return read(sessionAttachments{c: c}) })
}

// sessionAttachments reads attachments over an open session.
type sessionAttachments struct{ c *imapclient.Client }

func (s sessionAttachments) Attachments(ctx context.Context, id email.MessageID) ([]email.AttachmentPart, error) {
	parts, err := s.parts(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]email.AttachmentPart, 0, len(parts))
	for i, p := range parts {
		out = append(out, email.AttachmentPart{Index: i + 1, Attachment: email.Attachment{
			Name: p.info.Filename(), ContentType: p.info.MediaType(), Size: decodedSize(p.info),
		}})
	}
	return out, nil
}

func (s sessionAttachments) ReadAttachment(ctx context.Context, id email.MessageID, index int) ([]byte, error) {
	parts, err := s.parts(ctx, id)
	if err != nil {
		return nil, err
	}
	if index < 1 || index > len(parts) {
		return nil, fmt.Errorf("%w: no attachment %d", email.ErrMessageNotFound, index)
	}
	p := parts[index-1]
	ref, _ := parseID(id) // parsed by parts
	section := &imap.FetchItemBodySection{Part: p.path, Peek: true}
	bufs, err := s.c.Fetch(imap.UIDSetNum(ref.uid), &imap.FetchOptions{UID: true, BodySection: []*imap.FetchItemBodySection{section}}).Collect()
	if err != nil {
		return nil, failure(ctx, email.ErrUnreachable, err)
	}
	if len(bufs) == 0 || bufs[0].UID != ref.uid {
		return nil, email.ErrMessageNotFound
	}
	var h message.Header
	h.Set("Content-Transfer-Encoding", p.info.Encoding)
	// An unknown encoding still yields the bytes as they are.
	entity, _ := message.New(h, bytes.NewReader(bufs[0].FindBodySection(section)))
	data, err := io.ReadAll(entity.Body)
	if err != nil {
		return nil, fmt.Errorf("%w: damaged attachment", email.ErrMessageNotFound)
	}
	return data, nil
}

// attachmentPart is an attachment as the body structure describes it.
type attachmentPart struct {
	path []int
	info *imap.BodyStructureSinglePart
}

// parts are the attachments of the message id, in the order of the
// message.
func (s sessionAttachments) parts(ctx context.Context, id email.MessageID) ([]attachmentPart, error) {
	ref, err := parseID(id)
	if err != nil {
		return nil, err
	}
	sel, err := examine(ctx, s.c, ref.mailbox, email.ErrMessageNotFound)
	if err != nil {
		return nil, err
	}
	if sel.UIDValidity != ref.uidValidity {
		return nil, fmt.Errorf("%w: stale mailbox", email.ErrMessageNotFound)
	}
	bufs, err := s.c.Fetch(imap.UIDSetNum(ref.uid), &imap.FetchOptions{
		UID: true, BodyStructure: &imap.FetchItemBodyStructure{Extended: true},
	}).Collect()
	if err != nil {
		return nil, failure(ctx, email.ErrUnreachable, err)
	}
	if len(bufs) == 0 || bufs[0].UID != ref.uid {
		return nil, email.ErrMessageNotFound
	}
	var out []attachmentPart
	if bs := bufs[0].BodyStructure; bs != nil {
		bs.Walk(func(path []int, part imap.BodyStructure) bool {
			if single, ok := part.(*imap.BodyStructureSinglePart); ok && isAttachment(single) {
				out = append(out, attachmentPart{path: path, info: single})
			}
			return true
		})
	}
	return out, nil
}

// decodedSize estimates the decoded size of a part from the size the
// server announces: three quarters of it for base64.
func decodedSize(p *imap.BodyStructureSinglePart) int64 {
	size := int64(p.Size)
	if strings.EqualFold(p.Encoding, "base64") {
		size = size * 3 / 4
	}
	return size
}
