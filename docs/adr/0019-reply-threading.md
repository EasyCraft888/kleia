# 0019 – Replies: one bounded read before approval

- Status: accepted
- Date: 2026-11-22
- Amends: [ADR 0014](0014-tool-preparation.md) (the contract of `Prepare`),
  [ADR 0016](0016-edited-arguments-reported-to-the-model.md) (the edited-arguments note)

## Context

The assistant replies to an email it has read: `email.send` takes, in
`inReplyTo`, the id `email.list`, `email.search` or `email.read` gave for the
original (E10-10). For the reply to land in the recipient's thread, its
`In-Reply-To` and `References` headers must name the original's
`Message-ID` and its thread (RFC 5322 §3.6.4); the user approving it must
see which message it answers.

Neither can wait for `Run`: it only starts after the approval, and the user
must approve what will really be sent, threading included. Nor can the
model be trusted to write the threading: a forged `References` would graft
the reply onto another thread. But the original's headers are on the mail
server, and [ADR 0014](0014-tool-preparation.md) restricts `Prepare` to the
settings and the secrets, with no network.

## Decision

**`Prepare` may make one bounded, read-only lookup through a module's read
port, before the approval.**

- **One lookup**: for a reply, `email.send`'s `Prepare` reads the original's
  headers once, through the `Mailbox` read port (`Mailbox.Headers`, through
  `Inbox.Headers`, which checks the reference's stamp as `email.read` does).
  It is bounded by `email.ReplyLookupTimeout` (15 s), even if the adapter
  ignores its context. Nothing else in `Prepare` reaches the network, and
  no `Prepare` writes anything. The IMAP adapter opens the mailbox with
  `EXAMINE`, checks its UIDVALIDITY, and fetches the envelope and the id
  headers with `BODY.PEEK`, never the body.
- **The threading is Kleia's**: `Prepare` writes it into the fixed argument
  `thread` (`inReplyTo`, `references`); `Spec.Fixed` is `account`,
  `inReplyTo` and `thread`, so the user cannot change them in the window
  ([ADR 0016](0016-edited-arguments-reported-to-the-model.md)). A `thread`
  in the model's arguments is refused (`invalid_args`), its schema
  description saying "never set it". The reply leaves from the original's
  account; another account named is refused. The subject gets `Re: `
  unless it already starts with `Re:`, in any case.
- **Run reads nothing**: it sends the approved threading as it is, after
  checking it again (thread and `inReplyTo` together, every id of a valid
  form); the SMTP adapter refuses an invalid id once more.
- **Ids are validated in package `email`**: a message id is
  `^<[^<>\s@]+@[^<>\s]+>$`, in printable ASCII, at most 250 octets
  (`MaxMessageIDLength`), so it never holds a line break and a folded header
  keeps its lines under 998 octets. Invalid `References` are dropped; an
  original without a valid `Message-ID` is refused (`ErrCannotReply`)
  rather than replied to out of its thread. `References` is the original's
  `References`, else its single `In-Reply-To`, then its `Message-ID`, each
  id once, 20 at most (`MaxReferences`: the first and the 19 most recent).
- **Errors**: an original not found (deleted, stale mailbox), an unknown
  account or a reference whose stamp is not the account's, an original that
  cannot be replied to: `invalid_args`, before any approval, the model told
  the sentinel only (`email: message not found`). A server unreachable, an
  authentication or TLS failure, the deadline: `failed`.
- **Details**: `replyFrom` (the sender's display name, else its address),
  `replySubject` and `replyDate` (RFC 3339, UTC) are plain text, cleaned of
  C0 and C1 controls, of the line and paragraph separators (U+2028, U+2029)
  and of the bidi marks, overrides and isolates (U+200E, U+200F, U+061C,
  U+202A–U+202E, U+2066–U+2069), 200 runes at most. Like every detail, they
  are shown and never journaled; the tool's result never echoes the
  original's headers. So the edited-arguments note of ADR 0016 leaves out
  the fixed arguments the model's call did not hold (a reply's `account`
  and `thread`, filled in by `Prepare`): the user could not change them.

## Consequences

- A reply lands in the recipient's thread, and so does its copy in the Sent
  folder ([ADR 0017](0017-sent-copy.md)); the window shows, read-only,
  "In reply to *sender* — *subject* — *date*".
- The approval window waits for one IMAP round trip, 15 s at most, before it
  opens for a reply.
- What the user approves is sent: an original deleted after the approval
  does not stop the reply, sent with the approved threading.
- `Prepare` stays a point of review: a lookup beyond this one, or one that
  is not read-only, needs a new ADR.
- The OAuth providers (Gmail, Microsoft Graph, E10-7/8/9) implement
  `Mailbox.Headers` with their own APIs.
