# 0011 – go-imap v2 for the IMAP adapter

- Status: accepted
- Date: 2026-11-21

## Context

The email module (E10) reads mail over IMAP behind its own port
(`email.Mailbox`). The test strategy requires a local fake IMAP server,
never the network.

Candidates: **emersion/go-imap v1** (stable, unmaintained, memory backend
separate) and **emersion/go-imap v2** (maintained, still tagged beta, ships
`imapserver` and `imapmemserver`).

## Decision

**emersion/go-imap/v2** for the client, its `imapmemserver` as the fake
server in tests, and **emersion/go-message** for MIME parsing and charset
decoding.

- Both are imported only by `internal/modules/email/imap` and its tests (and
  the acceptance steps that drive it); the port and its types never expose
  them. A unit test of `internal/modules/email` fails if the port depends on
  either, even transitively.
- The versions are pinned in `go.mod`: `github.com/emersion/go-imap/v2
  v2.0.0-beta.9` and `github.com/emersion/go-message v0.18.2`.

Message IDs are opaque strings `v1.<uidvalidity>.<uid>.<base64url(mailbox)>`,
produced and parsed only by the adapter. A UIDVALIDITY mismatch or missing
UID is `ErrMessageNotFound`; later formats must keep reading `v1`.

## Consequences

- Adapter tests and `features/email/` scenarios run against an in-memory
  IMAP server over TLS on loopback: no network, no account.
- v2 is a beta: an API break costs a change confined to one package.
- Replacing the library, or adding Gmail/Outlook, is a new adapter of the
  same port.
