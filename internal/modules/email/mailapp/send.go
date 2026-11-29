package mailapp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/modules/email"
)

// Send implements email.Sender: the app makes the message and sends it,
// once; a reply goes through the app's own reply to the original, found by
// its Message-ID (d.InReplyTo) among the SearchWindow most recent messages
// of the inbox, without opening a window. An original no longer there
// sends nothing (ErrSendRefused). The attachments are given as the paths
// of copies staged for this send (staging.go), never the user's files. The
// app files the message in its Sent mailbox and does not tell its
// Message-ID: the receipt has none, and no copy. A failure once the app
// was asked to send leaves the outcome unknown, and so does any failure
// the script did not name with one of its codes: it is never retried.
func (s *Sender) Send(ctx context.Context, d email.Draft) (email.Receipt, error) {
	if err := s.checkDraft(d); err != nil {
		return email.Receipt{}, err
	}
	st, err := s.stage(d.Attachments)
	if err != nil {
		return email.Receipt{}, err
	}
	in := struct {
		Account     string   `json:"account"`
		From        string   `json:"from"`
		To          []string `json:"to"`
		Cc          []string `json:"cc"`
		Bcc         []string `json:"bcc"`
		Subject     string   `json:"subject"`
		Text        string   `json:"text"`
		ReplyTo     string   `json:"replyTo"`
		Window      int      `json:"window"`
		Attachments []string `json:"attachments,omitempty"`
	}{
		Account: s.account, From: s.address, To: emails(d.To), Cc: emails(d.Cc), Bcc: emails(d.Bcc),
		Subject: d.Subject, Text: d.Text, ReplyTo: d.InReplyTo, Window: SearchWindow, Attachments: st.paths,
	}
	err = sendError(s.run(ctx, s.s.send, in, nil))
	st.done(s.s.copies, err)
	if err != nil {
		return email.Receipt{}, err
	}
	return email.Receipt{}, nil
}

// sendError classifies the failure of the send script.
func sendError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrPayloadTooLarge):
		return fmt.Errorf("%w: the email is too large for the mail app (%d KiB at most)", email.ErrInvalidDraft, MaxPayload>>10)
	case errors.Is(err, ErrNotFound):
		return fmt.Errorf("%w: the original is no longer among the %d most recent messages of the app", email.ErrSendRefused, SearchWindow)
	case errors.Is(err, ErrInvalidArgument):
		return fmt.Errorf("%w: %w", email.ErrSendRefused, err)
	case errors.Is(err, ErrNoAnswer):
		return fmt.Errorf("%w: %w", email.ErrOutcomeUnknown, err)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded), coded(err):
		return err
	}
	// The interpreter was killed or crashed, or printed nothing readable:
	// it may have done so after the app was asked to send.
	return fmt.Errorf("%w: %w", email.ErrOutcomeUnknown, err)
}

func emails(list []email.Address) []string {
	out := make([]string, 0, len(list))
	for _, a := range list {
		out = append(out, a.Email)
	}
	return out
}

// checkDraft validates the draft: the sender is the account's address, no
// line break in the subject, the original of a valid form, at least one
// recipient, each a bare address.
func (s *Sender) checkDraft(d email.Draft) error {
	if !strings.EqualFold(d.From.Email, s.address) {
		return errors.New("mailapp: the sender is not the account's address")
	}
	if strings.ContainsAny(d.Subject, "\r\n") {
		return fmt.Errorf("%w: line break in the subject", email.ErrInvalidDraft)
	}
	if d.InReplyTo != "" && !email.ValidMessageID(d.InReplyTo) {
		return fmt.Errorf("%w: invalid message id of the original", email.ErrInvalidDraft)
	}
	if len(d.Recipients()) == 0 {
		return fmt.Errorf("%w: no recipient", email.ErrInvalidDraft)
	}
	if slices.ContainsFunc(slices.Concat(d.To, d.Cc, d.Bcc), func(a email.Address) bool { return !plainAddress(a.Email) }) {
		return fmt.Errorf("%w: invalid recipient address", email.ErrInvalidDraft)
	}
	return nil
}
