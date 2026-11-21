# 0013 – go-smtp for the SMTP adapter

- Status: accepted
- Date: 2026-11-22

## Context

The email module (E10) sends mail from the user's `imap_smtp` accounts
behind its own port (`email.Sender`), separate from the read-only
`email.Mailbox`. The adapter must connect over implicit TLS or STARTTLS,
never in plaintext, authenticate, compose a plain-text UTF-8 message, and
send it once. The test strategy requires a local fake SMTP server, never the
network.

Candidates: the standard library's **net/smtp** (frozen, no context, no
server for tests) and **emersion/go-smtp** (maintained, client and server in
one package, same author as go-imap and go-message already in use,
[ADR 0011](0011-imap-library.md)).

## Decision

**emersion/go-smtp** for the client, its server as the fake server in tests,
**emersion/go-message/mail** to compose the message, and
**emersion/go-sasl** for AUTH PLAIN.

- They are imported only by `internal/modules/email/smtp` and its tests (and
  the acceptance steps that drive it); the port and its types never expose
  them. The unit test of `internal/modules/email` that keeps the port
  protocol-neutral covers them.
- The versions are pinned in `go.mod`: `github.com/emersion/go-smtp v0.26.0`
  and `github.com/emersion/go-sasl v0.0.0-20241020182733-b788ff22d5a6`;
  go-message stays at the version of ADR 0011.
- Same TLS rules as the IMAP adapter: standard certificate verification
  against the system roots plus the roots given by `WithRootCAs`; a server
  that does not offer STARTTLS is never authenticated to (`ErrTLS`).
- The message: `From` is the account's address, never the model's choice;
  `To`, `Cc`, `Subject` (RFC 2047), `Date` (injected clock),
  `Message-ID` (`<random hex@domain of From>`, never the machine's host
  name), `MIME-Version`, one `text/plain; charset=utf-8` part in
  quoted-printable. `Bcc` only exists in the envelope (RCPT), deduplicated
  with `To` and `Cc`.
- All or nothing: a refused recipient stops the email before DATA
  (`ErrSendRefused`). The adapter never retries: SMTP is not idempotent, a
  failure once the message is handed over leaves the outcome unknown
  (`ErrOutcomeUnknown`). `email.send` gives the send a deadline shorter
  than the tool's (by `sendMargin`), so that this answer, not the core's
  generic timeout, reaches the model when the server stalls.

## Consequences

- Adapter tests and `features/email/smtp-send.feature` run against an
  in-memory SMTP server over TLS on loopback: no network, no account.
- HTML, attachments, threading headers and the copy to the Sent folder are
  later changes of the same adapter (E10-10, E10-11).
- Replacing the library, or adding Gmail/Outlook sending, is a new adapter
  of the same port.
