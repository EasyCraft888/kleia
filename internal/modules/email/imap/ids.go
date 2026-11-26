package imap

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/easycraft/kleia/internal/modules/email"
)

var _ email.IDLister = (*Mailbox)(nil)

// ListIDs lists, in one session, the messages of each folder sent since
// the day before q.Since (a UID SEARCH SENTSINCE, so that no time zone
// loses a message of the boundary day), each folder opened with EXAMINE.
// With no folder named, every selectable folder of the account is listed.
// A folder the account does not have (absent from its LIST, or refused as
// [NONEXISTENT]) holds nothing to index; any other refusal fails the
// listing, so that nothing is forgotten on a transient one.
func (m *Mailbox) ListIDs(ctx context.Context, q email.IDQuery) ([]email.Entry, error) {
	var out []email.Entry
	err := m.session(ctx, func(c *imapclient.Client) error {
		all, err := folders(ctx, c)
		if err != nil {
			return err
		}
		names := all
		if len(q.Mailboxes) > 0 {
			names = nil
			for _, n := range q.Mailboxes {
				if slices.ContainsFunc(all, func(a string) bool { return a == n || isInbox(a) && isInbox(n) }) {
					names = append(names, n)
				}
			}
		}
		sc := &imap.SearchCriteria{}
		if !q.Since.IsZero() {
			sc.SentSince = q.Since.AddDate(0, 0, -1)
		}
		for _, name := range names {
			entries, err := entries(ctx, c, name, sc)
			if err != nil {
				return err
			}
			out = append(out, entries...)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func isInbox(name string) bool { return strings.EqualFold(name, inbox) }

// folders are the selectable folders of the account.
func folders(ctx context.Context, c *imapclient.Client) ([]string, error) {
	list, err := c.List("", "*", nil).Collect()
	if err != nil {
		return nil, failure(ctx, email.ErrUnreachable, err)
	}
	var out []string
	for _, l := range list {
		if !slices.Contains(l.Attrs, imap.MailboxAttrNoSelect) && !slices.Contains(l.Attrs, imap.MailboxAttrNonExistent) {
			out = append(out, l.Mailbox)
		}
	}
	return out, nil
}

// entries lists the messages of one folder that match sc.
func entries(ctx context.Context, c *imapclient.Client, name string, sc *imap.SearchCriteria) ([]email.Entry, error) {
	sel, err := c.Select(name, &imap.SelectOptions{ReadOnly: true}).Wait()
	if imapErr := (*imap.Error)(nil); errors.As(err, &imapErr) {
		if imapErr.Code == imap.ResponseCodeNonExistent {
			return nil, nil // deleted since the LIST
		}
		// The server's text is dropped: it may echo what was sent.
		return nil, fmt.Errorf("%w: examine %q refused (%s, code %q)", email.ErrUnreachable, name, imapErr.Type, imapErr.Code)
	}
	if err != nil {
		return nil, failure(ctx, email.ErrUnreachable, err)
	}
	data, err := c.UIDSearch(sc, nil).Wait()
	if err != nil {
		return nil, failure(ctx, email.ErrUnreachable, err)
	}
	uids := data.AllUIDs()
	if len(uids) == 0 {
		return nil, nil
	}
	bufs, err := c.Fetch(imap.UIDSetNum(uids...), &imap.FetchOptions{UID: true, Envelope: true, InternalDate: true}).Collect()
	if err != nil {
		return nil, failure(ctx, email.ErrUnreachable, err)
	}
	out := make([]email.Entry, 0, len(bufs))
	for _, b := range bufs {
		ref := messageRef{mailbox: name, uidValidity: sel.UIDValidity, uid: b.UID}
		out = append(out, email.Entry{ID: ref.id(), Folders: []string{name}, From: firstAddress(b.Envelope), Date: messageDate(b)})
	}
	return out, nil
}

var _ email.FolderLister = (*Mailbox)(nil)

// Folders are the selectable folders of the account, as LIST gives them:
// a folder marked \Noselect (a level of the hierarchy) is left out.
func (m *Mailbox) Folders(ctx context.Context) ([]string, error) {
	var out []string
	err := m.session(ctx, func(c *imapclient.Client) error {
		var err error
		out, err = folders(ctx, c)
		return err
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []string{}
	}
	return out, nil
}
