// Package email is the email module: its two ports (Mailbox, which only
// reads, and Sender, which sends), the protocol-independent types they speak
// (Account, Summary, Message, Draft...), the use case that reads every
// configured account (Inbox, ADR 0012), the read tools email.list,
// email.search and email.read built on it, and email.send, which sends
// behind the user's approval, once only.
//
// Adapters live in sub-packages: email/imap reads a mailbox over IMAP
// (ADR 0011), email/smtp sends over SMTP (ADR 0013). This package imports
// none of them, nor any mail protocol library: one Mailbox or Sender
// instance is one account, whatever the provider behind it.
package email
