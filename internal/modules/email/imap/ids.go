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
// With no folder named, every selectable folder of the account is listed
// but the trash and the spam: the folders the server marks \Trash or \Junk
// (RFC 6154), and those under them, so that a mail deleted in a client is
// forgotten. A server that marks none has none left out: no folder is
// guessed by its name. A folder named is listed, whatever its use.
// A folder the account does not have (absent from its LIST, or refused as
// [NONEXISTENT]) holds nothing to index; any other refusal fails the
// listing, so that nothing is forgotten on a transient one.
func (m *Mailbox) ListIDs(ctx context.Context, q email.IDQuery) ([]email.Entry, error) {
	var out []email.Entry
	err := m.session(ctx, func(c *imapclient.Client) error {
		boxes, err := mailboxes(ctx, c)
		if err != nil {
			return err
		}
		names := kept(boxes)
		if len(q.Mailboxes) > 0 {
			names = nil
			for _, n := range q.Mailboxes {
				if slices.ContainsFunc(boxes, func(b mailbox) bool { return b.name == n || isInbox(b.name) && isInbox(n) }) {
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

// mailbox is a selectable folder of the account, and whether it is the
// trash or the spam, or under one of them.
type mailbox struct {
	name    string
	leftOut bool
}

// leftOutUses are the special uses a listing of every folder leaves out.
var leftOutUses = []imap.MailboxAttr{imap.MailboxAttrTrash, imap.MailboxAttrJunk}

// mailboxes are the selectable folders of the account, from one LIST that
// asks for the special uses when the server advertises them.
func mailboxes(ctx context.Context, c *imapclient.Client) ([]mailbox, error) {
	var opts *imap.ListOptions
	if c.Caps().Has(imap.CapSpecialUse) {
		opts = &imap.ListOptions{ReturnSpecialUse: true}
	}
	list, err := c.List("", "*", opts).Collect()
	if err != nil {
		return nil, failure(ctx, email.ErrUnreachable, err)
	}
	var trash []imap.ListData // the trash and the spam
	for _, l := range list {
		if slices.ContainsFunc(leftOutUses, func(a imap.MailboxAttr) bool { return slices.Contains(l.Attrs, a) }) {
			trash = append(trash, *l)
		}
	}
	var out []mailbox
	for _, l := range list {
		if slices.Contains(l.Attrs, imap.MailboxAttrNoSelect) || slices.Contains(l.Attrs, imap.MailboxAttrNonExistent) {
			continue
		}
		left := slices.ContainsFunc(trash, func(t imap.ListData) bool {
			return l.Mailbox == t.Mailbox || t.Delim != 0 && strings.HasPrefix(l.Mailbox, t.Mailbox+string(t.Delim))
		})
		out = append(out, mailbox{name: l.Mailbox, leftOut: left})
	}
	return out, nil
}

// kept are the names of the folders a listing of every folder lists.
func kept(boxes []mailbox) []string {
	var out []string
	for _, b := range boxes {
		if !b.leftOut {
			out = append(out, b.name)
		}
	}
	return out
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
	out := []string{}
	err := m.session(ctx, func(c *imapclient.Client) error {
		boxes, err := mailboxes(ctx, c)
		for _, b := range boxes {
			out = append(out, b.name)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
