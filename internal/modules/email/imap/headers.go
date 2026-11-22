package imap

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"regexp"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/textproto"

	"github.com/easycraft/kleia/internal/modules/email"
)

// idFields is the header section fetched for the threading of a reply.
var idFields = &imap.FetchItemBodySection{
	Specifier:    imap.PartSpecifierHeader,
	HeaderFields: []string{"Message-Id", "In-Reply-To", "References"},
	Peek:         true,
}

// Headers implements email.Mailbox: what a reply needs of one message (ADR
// 0019). The mailbox is opened with EXAMINE; the envelope and the id
// headers are fetched with BODY.PEEK, the body never: nothing is marked
// read.
func (m *Mailbox) Headers(ctx context.Context, id email.MessageID) (email.Headers, error) {
	ref, err := parseID(id)
	if err != nil {
		return email.Headers{}, err
	}
	var h email.Headers
	err = m.session(ctx, func(c *imapclient.Client) error {
		h, err = headers(ctx, c, ref)
		return err
	})
	if err != nil {
		return email.Headers{}, err
	}
	return h, nil
}

func headers(ctx context.Context, c *imapclient.Client, ref messageRef) (email.Headers, error) {
	sel, err := examine(ctx, c, ref.mailbox, email.ErrMessageNotFound)
	if err != nil {
		return email.Headers{}, err
	}
	if sel.UIDValidity != ref.uidValidity {
		return email.Headers{}, fmt.Errorf("%w: stale mailbox", email.ErrMessageNotFound)
	}
	bufs, err := c.Fetch(imap.UIDSetNum(ref.uid), &imap.FetchOptions{
		UID: true, Envelope: true, InternalDate: true, BodySection: []*imap.FetchItemBodySection{idFields},
	}).Collect()
	if err != nil {
		return email.Headers{}, failure(ctx, email.ErrUnreachable, err)
	}
	if len(bufs) == 0 || bufs[0].UID != ref.uid {
		return email.Headers{}, email.ErrMessageNotFound
	}
	b := bufs[0]
	h := email.Headers{From: firstAddress(b.Envelope), Subject: subject(b.Envelope), Date: messageDate(b)}
	// A header the parser cannot read gives no ids: the caller refuses to
	// reply, never sends the reply out of its thread.
	if fields, err := textproto.ReadHeader(bufio.NewReader(bytes.NewReader(b.FindBodySection(idFields)))); err == nil {
		if ids := msgIDs(fields.Get("Message-Id")); len(ids) > 0 {
			h.MessageID = ids[0]
		}
		h.InReplyTo = msgIDs(fields.Get("In-Reply-To"))
		h.References = msgIDs(fields.Get("References"))
	}
	return h, nil
}

// msgIDRe is one "<...>" token of an id header.
var msgIDRe = regexp.MustCompile(`<[^<>]*>`)

// msgIDs are the "<...>" tokens of an id header, brackets included, as the
// server gave them: package email validates them.
func msgIDs(value string) []string {
	return msgIDRe.FindAllString(value, -1)
}
