package imap

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/easycraft/kleia/internal/modules/email"
)

// inbox is the mailbox listed when the query names none.
const inbox = "INBOX"

// List returns the newest messages of one mailbox, highest UID first.
func (m *Mailbox) List(ctx context.Context, q email.Query) ([]email.Summary, error) {
	limit, err := queryLimit(q.Limit)
	if err != nil {
		return nil, err
	}
	name := q.Mailbox
	if name == "" {
		name = inbox
	}
	var out []email.Summary
	err = m.session(ctx, func(c *imapclient.Client) error {
		out, err = list(ctx, c, name, limit)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// queryLimit refuses a limit out of bounds rather than clamping it.
func queryLimit(limit int) (uint32, error) {
	switch {
	case limit == 0:
		return email.DefaultLimit, nil
	case limit < 0 || limit > email.MaxLimit:
		return 0, fmt.Errorf("%w: limit %d not in 1..%d", email.ErrInvalidQuery, limit, email.MaxLimit)
	}
	return uint32(limit), nil //nolint:gosec // bounded above
}

func list(ctx context.Context, c *imapclient.Client, name string, limit uint32) ([]email.Summary, error) {
	sel, err := examine(ctx, c, name, email.ErrInvalidQuery)
	if err != nil {
		return nil, err
	}
	out := []email.Summary{}
	n := sel.NumMessages
	if n == 0 {
		return out, nil
	}
	// Sequence numbers follow UID order: the last ones are the newest.
	first := uint32(1)
	if n > limit {
		first = n - limit + 1
	}
	var set imap.SeqSet
	set.AddRange(first, n)
	return summaries(ctx, c, set, name, sel.UIDValidity)
}

// summaries fetches the summaries of a set of messages, highest UID first.
func summaries(ctx context.Context, c *imapclient.Client, set imap.NumSet, name string, uidValidity uint32) ([]email.Summary, error) {
	out := []email.Summary{}
	bufs, err := c.Fetch(set, &imap.FetchOptions{
		UID: true, Flags: true, Envelope: true, InternalDate: true,
		BodyStructure: &imap.FetchItemBodyStructure{Extended: true},
	}).Collect()
	if err != nil {
		return nil, failure(ctx, email.ErrUnreachable, err)
	}
	slices.SortFunc(bufs, func(a, b *imapclient.FetchMessageBuffer) int {
		return cmp.Compare(b.UID, a.UID)
	})
	for _, b := range bufs {
		ref := messageRef{mailbox: name, uidValidity: uidValidity, uid: b.UID}
		out = append(out, email.Summary{
			ID:             ref.id(),
			From:           firstAddress(b.Envelope),
			Subject:        subject(b.Envelope),
			Date:           messageDate(b),
			Seen:           slices.Contains(b.Flags, imap.FlagSeen),
			HasAttachments: len(attachments(b.BodyStructure)) > 0,
		})
	}
	return out, nil
}

// examine opens the mailbox read-only. A mailbox the server refuses is
// reported as missing, by the sentinel and the mailbox name only: the
// server's text never reaches the model.
func examine(ctx context.Context, c *imapclient.Client, name string, missing error) (*imap.SelectData, error) {
	sel, err := c.Select(name, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		if imapErr := (*imap.Error)(nil); errors.As(err, &imapErr) {
			return nil, fmt.Errorf("%w: mailbox %q", missing, name)
		}
		return nil, failure(ctx, email.ErrUnreachable, err)
	}
	return sel, nil
}

func subject(env *imap.Envelope) string {
	if env == nil {
		return ""
	}
	return env.Subject
}

func firstAddress(env *imap.Envelope) email.Address {
	if env == nil || len(env.From) == 0 {
		return email.Address{}
	}
	return address(env.From[0])
}

func address(a imap.Address) email.Address {
	return email.Address{Name: a.Name, Email: a.Addr()}
}

func addresses(as []imap.Address) []email.Address {
	var out []email.Address
	for _, a := range as {
		if a.IsGroupStart() || a.IsGroupEnd() {
			continue
		}
		out = append(out, address(a))
	}
	return out
}

// messageDate is the envelope's date, or the server's arrival date when the
// message has none.
func messageDate(b *imapclient.FetchMessageBuffer) time.Time {
	if b.Envelope != nil && !b.Envelope.Date.IsZero() {
		return b.Envelope.Date
	}
	return b.InternalDate
}

// attachments describes the attached files of a body structure, without
// their content.
func attachments(bs imap.BodyStructure) []email.Attachment {
	var out []email.Attachment
	if bs == nil {
		return out
	}
	bs.Walk(func(_ []int, part imap.BodyStructure) bool {
		single, ok := part.(*imap.BodyStructureSinglePart)
		if !ok || !isAttachment(single) {
			return true
		}
		out = append(out, email.Attachment{
			Name:        single.Filename(),
			ContentType: single.MediaType(),
			Size:        int64(single.Size),
		})
		return true
	})
	return out
}

// isAttachment: declared as such, or a named part that is not a text body.
func isAttachment(part *imap.BodyStructureSinglePart) bool {
	if d := part.Disposition(); d != nil {
		switch strings.ToLower(d.Value) {
		case "attachment":
			return true
		case "inline":
			return false
		}
	}
	return part.Filename() != "" && !isTextBody(part)
}

func isTextBody(part *imap.BodyStructureSinglePart) bool {
	t := part.MediaType()
	return t == "text/plain" || t == "text/html"
}
