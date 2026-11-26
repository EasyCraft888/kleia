package imap

import (
	"context"
	"fmt"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/easycraft/kleia/internal/modules/email"
)

// Get reads one message: headers, text and HTML, attachment descriptions.
// The message stays unread: its parts are fetched with BODY.PEEK.
func (m *Mailbox) Get(ctx context.Context, id email.MessageID) (email.Message, error) {
	ref, err := parseID(id)
	if err != nil {
		return email.Message{}, err
	}
	var msg email.Message
	err = m.session(ctx, func(c *imapclient.Client) error {
		msg, err = get(ctx, c, ref)
		return err
	})
	if err != nil {
		return email.Message{}, err
	}
	msg.ID = id
	return msg, nil
}

func get(ctx context.Context, c *imapclient.Client, ref messageRef) (email.Message, error) {
	sel, err := examine(ctx, c, ref.mailbox, email.ErrMessageNotFound)
	if err != nil {
		return email.Message{}, err
	}
	if sel.UIDValidity != ref.uidValidity {
		// The mailbox was rebuilt: its UIDs no longer name the same messages.
		return email.Message{}, fmt.Errorf("%w: stale mailbox", email.ErrMessageNotFound)
	}
	uids := imap.UIDSetNum(ref.uid)
	bufs, err := c.Fetch(uids, &imap.FetchOptions{
		UID: true, Envelope: true, InternalDate: true,
		BodyStructure: &imap.FetchItemBodyStructure{Extended: true},
	}).Collect()
	if err != nil {
		return email.Message{}, failure(ctx, email.ErrUnreachable, err)
	}
	if len(bufs) == 0 || bufs[0].UID != ref.uid {
		return email.Message{}, email.ErrMessageNotFound
	}
	head := bufs[0]
	msg := email.Message{
		From:        firstAddress(head.Envelope),
		Subject:     subject(head.Envelope),
		Date:        messageDate(head),
		Attachments: attachments(head.BodyStructure),
	}
	if head.Envelope != nil {
		msg.To = addresses(head.Envelope.To)
		msg.Cc = addresses(head.Envelope.Cc)
	}
	parts := bodyParts(head.BodyStructure)
	if len(parts) == 0 {
		return msg, nil
	}
	if err := fetchBodies(ctx, c, uids, parts, &msg); err != nil {
		return email.Message{}, err
	}
	return msg, nil
}

// fetchBodies peeks at the text and HTML parts, at most fetchLimit encoded
// bytes each, and decodes them.
func fetchBodies(ctx context.Context, c *imapclient.Client, uids imap.UIDSet, parts []bodyPart, msg *email.Message) error {
	opts := &imap.FetchOptions{UID: true}
	for _, p := range parts {
		opts.BodySection = append(opts.BodySection, p.section())
	}
	bufs, err := c.Fetch(uids, opts).Collect()
	if err != nil {
		return failure(ctx, email.ErrUnreachable, err)
	}
	if len(bufs) == 0 {
		return email.ErrMessageNotFound
	}
	for _, p := range parts {
		text, truncated := p.decode(bufs[0].FindBodySection(p.section()))
		msg.Truncated = msg.Truncated || truncated
		if p.html {
			msg.HTML = text
		} else {
			msg.Text = text
		}
	}
	return nil
}

var _ email.SessionReader = (*Mailbox)(nil)

// ReadSession reads messages, as Get does, over one session.
func (m *Mailbox) ReadSession(ctx context.Context, read func(get func(email.MessageID) (email.Message, error)) error) error {
	return m.session(ctx, func(c *imapclient.Client) error {
		return read(func(id email.MessageID) (email.Message, error) {
			ref, err := parseID(id)
			if err != nil {
				return email.Message{}, err
			}
			msg, err := get(ctx, c, ref)
			if err != nil {
				return email.Message{}, err
			}
			msg.ID = id
			return msg, nil
		})
	})
}
