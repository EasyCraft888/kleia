# 0024 – Copy of sent mail to the Sent folder

- Status: accepted
- Date: 2026-11-22
- Amends: [ADR 0020](0020-smtp-library.md) (what the SMTP adapter composes),
  [ADR 0018](0018-imap-library.md) (the IMAP adapter is no longer read-only)

## Context

`email.send` ([ADR 0020](0020-smtp-library.md)) hands a message to the
account's SMTP server, which delivers it and, for most servers, keeps
nothing: the user's own mail client would have saved a copy in the Sent
folder, and Kleia did not. An email sent by the assistant was invisible in
the user's Sent mail, and its Bcc recipients lost for good.

Saving the copy is a write to the mailbox, where the IMAP adapter has only
ever looked ([ADR 0018](0018-imap-library.md)). Some servers (Gmail) already
save what they send: a second copy would be a duplicate. The copy comes
after the email: whatever happens to it, the email is sent and must never
be reported otherwise, nor sent again.

Options weighed: the SMTP adapter appending through IMAP itself (ruled out:
it mixes two protocols in one adapter and breaks the protocol-neutral port
test), a write method on `email.Mailbox` (ruled out: the read port would no
longer be read-only, and its read-only test would mean nothing), a separate
port and adapter type (kept).

## Decision

**One compose, two renders.** The SMTP adapter composes one header and one
body; it returns the message sent, without `Bcc`, and the copy: the same
header plus `Bcc` when there is one, the same body, byte for byte — same
`Message-ID`, same `Date`. The copy travels in `email.Receipt.Copy`; it is
never sent.

**A port of its own.** `email.SentFolder{Save(ctx, msg)}` is the only port
that writes to a mailbox; `email.Mailbox` stays read-only. Its errors:
`ErrSentFolderNotFound`, `ErrSentCopyRefused` (a NO on APPEND, the server's
text dropped), and the existing `ErrAuthFailed`, `ErrTLS`,
`ErrUnreachable`. The composition root wires it through
`email.Deps.OpenSentFolder`, by account kind.

**The IMAP adapter's only write.** `imap.SentFolder` opens a session like
`imap.Mailbox`, lists the mailboxes (`LIST "" "*"`, with
`RETURN (SPECIAL-USE)` when the server advertises SPECIAL-USE), takes the
first one marked `\Sent`, else the account's fallback name matched exactly,
and sends one `APPEND` with `\Seen` and no internal date. A missing folder
is never created (no `CREATE`). A test reads the raw commands the server
receives: `Mailbox` sends no `SELECT`, `STORE`, `APPEND`, `COPY`, `MOVE`,
`EXPUNGE`, `CREATE`, `DELETE`, `RENAME` or `SUBSCRIBE`; `SentFolder` sends
exactly one `APPEND`.

**Two account settings.** `imap.sentMailbox` (default `Sent`) is the
fallback name; `smtp.savesSentCopy` (default `false`) says the SMTP server
keeps its own copy, and then none is saved. An account without them reads
as the defaults: no migration.

**Inside `Run`, bounded, never failing the email.** After a successful send,
`email.send` saves the copy within `min(SentCopyTimeout = 20 s, tool
deadline − 2 s)`; no time left means no attempt. The result tells the model
`sentCopy`: `saved`, `skipped` or `failed`, with `sentCopyError`, an English
reason naming the folder when it is missing (`the copy to the Sent folder
failed: folder "Sent" not found`). A failed copy keeps the call a success
and journals the warning `email.sent_copy_failed`
([ADR 0025](0025-tool-warnings-in-the-journal.md)). An email refused, or
whose outcome is unknown, is never copied.

## Consequences

- The user finds what the assistant sent in their Sent folder, Bcc included,
  marked read.
- The copy's budget sits inside the send's: the send gives up 5 s before the
  tool's deadline (`sendMargin`), the copy 2 s before it
  (`sentCopyMargin`), so both end before the core's own timeout and, for a
  tool deadline of at least 10 s, the copy keeps at least 3 s after a send
  that used its whole budget.
- An account whose server names its Sent folder otherwise, without
  SPECIAL-USE, needs `imap.sentMailbox`; one whose server saves sent mail,
  `smtp.savesSentCopy`. Both are in the settings form, Gmail named in the
  help.
- OAuth providers (E10-7/8/9) bring their own `SentFolder` or none.
