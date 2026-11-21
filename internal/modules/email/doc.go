// Package email is the email module: its port (Mailbox), the
// protocol-independent types it speaks (Account, Summary, Message...), the
// use case that reads every configured account (Inbox, ADR 0012) and the
// read tools email.list, email.search and email.read built on it.
//
// Adapters live in sub-packages (email/imap reads a mailbox over IMAP). This
// package imports none of them, nor any mail protocol library: one Mailbox
// instance is one account, whatever the provider behind it.
package email
