// Package email is the email module: its two ports (Mailbox, which only
// reads, and Sender, which sends), the protocol-independent types they speak
// (Account, Summary, Message, Draft...), the use case that reads every
// configured account (Inbox, ADR 0012), the read tools email.list,
// email.search and email.read built on it, and email.send, which sends
// behind the user's approval, once only. Inbox also serves the Emails panel
// (wails.EmailService), which reads outside the security core; ErrorCode
// gives the errors of the use cases the codes that cross to the interface.
// AccountTester is the connection test of the settings: it checks an
// account as typed, on its reading and its sending side, through the checks
// the composition root injects (Deps.Check), and is not a tool.
//
// A message reference is "<account>.<stamp>:<id>" for an account added from
// the settings, which carries a stamp, "<account>:<id>" for one written by
// hand; a reference whose stamp is not the account's is an unknown account
// (ADR 0012).
//
// Adapters live in sub-packages: email/imap reads a mailbox over IMAP
// (ADR 0011), email/smtp sends over SMTP (ADR 0013). This package imports
// none of them, nor any mail protocol library: one Mailbox or Sender
// instance is one account, whatever the provider behind it.
package email
