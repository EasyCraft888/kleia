// Package email is the email module: its port (Mailbox) and the
// protocol-independent types it speaks (Account, Summary, Message...).
//
// Adapters live in sub-packages (email/imap reads a mailbox over IMAP). This
// package imports none of them, nor any mail protocol library: one Mailbox
// instance is one account, whatever the provider behind it.
package email
