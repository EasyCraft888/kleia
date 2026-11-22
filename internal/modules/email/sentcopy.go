package email

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// SentCopyTimeout bounds the copy to the Sent folder, after the email is
// sent.
const SentCopyTimeout = 20 * time.Second

// sentCopyMargin is how long before the tool's deadline the copy gives up,
// so that Run answers before the core's own timeout. It is shorter than
// sendMargin: after a send that took its whole budget, the copy still has
// sendMargin − sentCopyMargin, and both end before the core's deadline.
const sentCopyMargin = 2 * time.Second

// sentCopyFailure prefixes the reason the model is told.
const sentCopyFailure = "the copy to the Sent folder failed: "

// saveSentCopy saves the copy of a sent email in the account's Sent folder.
// It returns why it failed, in English for the model, or "" when saved: a
// failure never makes the email unsent.
func (in *Inbox) saveSentCopy(ctx context.Context, a account, msg []byte) string {
	reason := in.trySentCopy(ctx, a, msg)
	if reason != "" {
		slog.Warn("email sent copy failed", "module", ID, "account", a.id, "code", WarningSentCopyFailed)
		return sentCopyFailure + reason
	}
	return ""
}

func (in *Inbox) trySentCopy(ctx context.Context, a account, msg []byte) string {
	budget := SentCopyTimeout
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(deadline)-sentCopyMargin)
	}
	if budget <= 0 {
		return "no time left to save the copy"
	}
	open := in.deps.OpenSentFolder[a.kind]
	if open == nil {
		return "the account cannot save a copy"
	}
	folder, err := open(a.acc, a.sent.mailbox)
	if err != nil {
		return copyReason(err, a.sent.mailbox)
	}
	copyCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	// The copy answers within its budget even if the folder ignores ctx.
	done := make(chan error, 1)
	go func() { done <- folder.Save(copyCtx, msg) }()
	select {
	case err = <-done:
	case <-copyCtx.Done():
		err = copyCtx.Err()
	}
	if err != nil {
		return copyReason(err, a.sent.mailbox)
	}
	return ""
}

// copyReason is the reason of a failed copy: its sentinel only, never what
// the server said.
func copyReason(err error, fallback string) string {
	switch {
	case errors.Is(err, ErrSentFolderNotFound):
		return fmt.Sprintf("folder %q not found", fallback)
	case errors.Is(err, ErrSentCopyRefused):
		return "the server refused to store it"
	case errors.Is(err, context.DeadlineExceeded):
		return "the Sent folder did not answer in time"
	}
	return strings.TrimPrefix(Reason(err), "email: ")
}
