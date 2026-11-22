package email

import (
	"context"
	"errors"
)

// SentFolder saves the sender's own copy of a sent email in an account's
// Sent folder. It is the only port that writes to a mailbox (ADR 0017):
// Mailbox only looks.
type SentFolder interface {
	// Save appends msg, marked as read, to the Sent folder: the mailbox the
	// server marks \Sent, else the account's fallback name, matched exactly.
	// A missing folder is never created (ErrSentFolderNotFound). Failures to
	// log in, to secure or to reach the server wrap ErrAuthFailed, ErrTLS,
	// ErrUnreachable.
	Save(ctx context.Context, msg []byte) error
}

// Errors of the SentFolder port. Implementations wrap them with %w.
var (
	// ErrSentFolderNotFound: the server marks no mailbox \Sent and has none
	// of the fallback name.
	ErrSentFolderNotFound = errors.New("email: Sent folder not found")
	// ErrSentCopyRefused: the server refused to store the copy (NO on
	// APPEND); its text is dropped.
	ErrSentCopyRefused = errors.New("email: the server refused to store the copy")
)

// DefaultSentMailbox is the fallback name of the Sent folder when the
// account sets none (imap.sentMailbox).
const DefaultSentMailbox = "Sent"
