package imap

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
)

// SentFolder saves the copy of a sent email in one IMAP account's Sent
// folder: the only write of the adapter (ADR 0017). It holds no connection
// between calls.
type SentFolder struct {
	mb       *Mailbox
	fallback string
}

var _ email.SentFolder = (*SentFolder)(nil)

// NewSentFolder checks the account and returns its Sent folder; fallback is
// the name used when the server marks no mailbox \Sent ("Sent" when empty).
// It does not connect.
func NewSentFolder(acc email.Account, secrets ports.Secrets, fallback string, opts ...Option) (*SentFolder, error) {
	mb, err := New(acc, secrets, opts...)
	if err != nil {
		return nil, err
	}
	if fallback == "" {
		fallback = email.DefaultSentMailbox
	}
	return &SentFolder{mb: mb, fallback: fallback}, nil
}

// Save implements email.SentFolder: LIST (with RETURN (SPECIAL-USE) when
// the server advertises it), then one APPEND, marked \Seen, with no
// internal date, to the first mailbox marked \Sent, else to the fallback
// name. A missing folder is never created. Once the server has accepted
// the APPEND the copy is in the folder: a failed LOGOUT after it is not a
// failed copy.
func (f *SentFolder) Save(ctx context.Context, msg []byte) error {
	appended := false
	err := f.mb.session(ctx, func(c *imapclient.Client) error {
		name, err := f.find(ctx, c)
		if err != nil {
			return err
		}
		cmd := c.Append(name, int64(len(msg)), &imap.AppendOptions{Flags: []imap.Flag{imap.FlagSeen}})
		if _, err := cmd.Write(msg); err != nil {
			_ = cmd.Close()
			return failure(ctx, email.ErrUnreachable, err)
		}
		if err := cmd.Close(); err != nil {
			return failure(ctx, email.ErrUnreachable, err)
		}
		if _, err := cmd.Wait(); err != nil {
			return appendFailure(ctx, err)
		}
		appended = true
		return nil
	})
	if appended {
		return nil
	}
	return err
}

// find is the Sent folder: the first mailbox marked \Sent, else the
// fallback, matched exactly.
func (f *SentFolder) find(ctx context.Context, c *imapclient.Client) (string, error) {
	var opts *imap.ListOptions
	if c.Caps().Has(imap.CapSpecialUse) {
		opts = &imap.ListOptions{ReturnSpecialUse: true}
	}
	boxes, err := c.List("", "*", opts).Collect()
	if err != nil {
		return "", failure(ctx, email.ErrUnreachable, err)
	}
	for _, b := range boxes {
		if slices.Contains(b.Attrs, imap.MailboxAttrSent) {
			return b.Mailbox, nil
		}
	}
	for _, b := range boxes {
		if b.Mailbox == f.fallback {
			return b.Mailbox, nil
		}
	}
	return "", fmt.Errorf("%w: %q", email.ErrSentFolderNotFound, f.fallback)
}

// appendFailure maps a failed APPEND: a NO is a refusal, its text dropped.
func appendFailure(ctx context.Context, err error) error {
	imapErr := (*imap.Error)(nil)
	if errors.As(err, &imapErr) && imapErr.Type == imap.StatusResponseTypeNo {
		return fmt.Errorf("%w (code %s)", email.ErrSentCopyRefused, responseCode(imapErr.Code))
	}
	return failure(ctx, email.ErrUnreachable, err)
}

func responseCode(code imap.ResponseCode) string {
	if code == "" {
		return "none"
	}
	return string(code)
}
