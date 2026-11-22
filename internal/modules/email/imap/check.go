package imap

import (
	"context"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/easycraft/kleia/internal/modules/email"
)

// Check tests the account as the connection test of the settings does: it
// connects, secures the connection, logs in, opens the inbox with EXAMINE
// and logs out. Nothing is read nor changed.
func (m *Mailbox) Check(ctx context.Context) error {
	return m.session(ctx, func(c *imapclient.Client) error {
		if _, err := c.Select("INBOX", &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
			return failure(ctx, email.ErrUnreachable, err)
		}
		return nil
	})
}
