// Package email is the email module: its three ports (Mailbox, which only
// reads, Sender, which sends, and SentFolder, which saves the copy of a sent
// email in the Sent folder: the only write to a mailbox, ADR 0024), the
// protocol-independent types they speak
// (Account, Summary, Message, Draft...), the use case that reads every
// configured account (Inbox, ADR 0019), the read tools email.list,
// email.search and email.read built on it, and email.send, which sends
// behind the user's approval, once only, then saves its copy (Receipt.Copy,
// the message plus its Bcc header) unless the account's server keeps one; a
// failed copy never makes the email unsent and is journaled as the warning
// email.sent_copy_failed (ADR 0025). A reply (inReplyTo, a message
// reference) is threaded before the approval: Prepare reads the original's
// headers once, read only, within ReplyLookupTimeout (Mailbox.Headers),
// and writes In-Reply-To and References, computed and validated here, into
// the fixed argument thread; Run sends them as approved and reads nothing
// (ADR 0026). Inbox also serves the Emails panel
// (wails.EmailService), which reads outside the security core; ErrorCode
// gives the errors of the use cases the codes that cross to the interface.
// AccountTester is the connection test of the settings: it checks an
// account as typed, on its reading and its sending side, through the checks
// the composition root injects (Deps.Check), and is not a tool.
// AccountConnector is the connect step of the settings (ADR 0028): it signs
// an OAuth account (gmail, outlook) in through the sign-in the composition
// root injects (Deps.Connect) and returns the identities the provider
// reports; it stores nothing.
//
// A message reference is "<account>.<stamp>:<id>" for an account added from
// the settings, which carries a stamp, "<account>:<id>" for one written by
// hand; a reference whose stamp is not the account's is an unknown account
// (ADR 0019).
//
// Adapters live in sub-packages: email/imap reads a mailbox and saves to its
// Sent folder over IMAP (ADR 0018, ADR 0024), email/smtp sends over SMTP
// (ADR 0020), email/gmail reads and sends through the Gmail API and
// email/outlook through Microsoft Graph, both signed in by internal/oauth
// (ADR 0027, ADR 0080), whose errors FromOAuth maps to the email ones, email/mailapp through a mail app installed on the machine, Apple
// Mail on macOS or classic Outlook on Windows, with its automation
// interface (ADR 0029); email/compose renders every outgoing message,
// attachments included (ADR 0085), read by email.send through the files
// tools' guard (Deps.Guard) once the user approved them. A kind that needs an app says, through
// Deps.Available, whether it can be used on this computer. A Mailbox whose
// search scans only a window of its most recent matches says when that
// window was full (LimitedSearch), and email.search tells the model in its
// "limits".
// This package imports none of them, nor any mail protocol library: one
// Mailbox or Sender instance is one account, whatever the provider behind
// it.
package email
