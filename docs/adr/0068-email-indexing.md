# 0068 – Email indexing

- Status: accepted
- Date: 2026-11-26
- Amends: [0064](0064-search-scopes.md) in part (the `email` row of the
  kind table, § Metadata for the email kind, `folder` single-valued);
  [0066](0066-local-sources-in-the-index.md) in part (§ A provider per
  kind: providers become KnowledgeFeeds)

## Context

[ADR 0064](0064-search-scopes.md) makes a scope a set of typed sources and
lists `email` among the kinds, keyed by account, with rules on folder, date
and sender. Until now only `file` sources are indexed. Epic E24 brings the
user's mail into the semantic search.

Mail is not a folder of files. Kleia keeps no copy of it: the email tools
read every message live from its provider (ADR 0019, ADR 0029). A mailbox
holds thousands of messages, they move between folders, Gmail puts one
message under several labels, IMAP renumbers a folder when its
UIDVALIDITY changes, and a message deleted in the mailbox must not stay
searchable. Mail content is untrusted (ADR 0022). Embedding is the costly
step, and sending a mail to a remote embedder or store sends it off the
machine.

## Decision

### What is indexed

**The index only: chunk text, vectors and a reference to the message.**
No local copy of the messages, no offline reading. Opening a result reads
the mail live from the provider, as the email tools already do.

**A mail is indexed when at least one `email` source of any scope keeps
it under all its rules**, as ADR 0064 already does for files. The listing
of a pass is narrowed by folder and `since`; sender rules are checked on
the listing, before the mail is read: an excluded sender never reaches the
embedder, nor a remote store. The same rules filter again at search time.

This amends ADR 0064 § Metadata for the email kind ("changing a rule never
re-embeds anything"): for emails, widening a rule embeds the newly kept
mail at the next pass, and narrowing it forgets what no source keeps any
more.

### Rules of the email kind

| Kind | Reference | Include on | Exclude on |
| --- | --- | --- | --- |
| `email` | the account id | `folder`, `since`, `sender` | `folder`, `sender` |

- a `sender` value is an address (`ana@example.com`) or a domain
  (`@example.com`), matched lowercase against the mail's `From` address; a
  domain matches a new `sender_domain` chunk metadata;
- `since` stays an absolute `YYYY-MM-DD` (start of day, UTC). "The last N
  months" is only an interface preset that writes a date: there is no
  rolling window;
- a `folder` value is the folder or label name as the provider shows it
  (`INBOX`, `Archive`, a Gmail label).

**Validation.** Syntax (a malformed address or domain, an empty value, a
bad date) is checked by `scope.Validate`, pure, with the existing
`knowledge.invalid_rule_value`. An unknown account is checked only when the
settings are saved (`scope.ValidateAccounts`, `knowledge.unknown_account
{account}`), never when `config.yaml` is loaded: deleting an account never
makes the configuration unreadable. A source whose account is gone is
skipped and its mail forgotten.

### Sync: list and diff, no cursor

**No sync cursor is stored.** Each pass lists the message ids in each
source's window (folders × `since`), with their folders, sender and date,
and diffs them against the indexed email sources:

- an id listed and not indexed is read and embedded;
- an indexed id no source lists any more is forgotten, chunks and vectors;
- an id whose metadata changed (folders, sender) is upserted again.

A provider's change cursor (IMAP MODSEQ, Gmail history id, Graph delta)
may later be an optional adapter optimisation; it is not part of the
design.

### Deletions, moves and invalidation

- a mail deleted, or moved out of every kept folder, is no longer listed:
  the next pass forgets it;
- a mail whose id changes on a move (IMAP: a new UID in the new folder) is
  a new id: the old reference is forgotten, the new one embedded;
- **a UIDVALIDITY change** of an IMAP folder renews every id of that
  folder: they all show up as new ids and the old ones as missing — a
  full re-scan of that folder, with no stale reference left;
- an account removed from the settings: its sources are skipped and all
  its mail forgotten.

### The index unit

- **one indexed source per message**; its reference is the email tools'
  message reference `<account>[.<stamp>]:<id>` (ADR 0019), the one
  `email.read` takes;
- `account` metadata is the account id without its stamp;
- **`folder` becomes multi-valued** (all the labels of a Gmail message):
  an include matches when any of the mail's folders is included, an
  exclude when none of them is excluded. SQLite and Qdrant migrate once,
  keeping existing chunks;
- the fingerprint is the sha256 of the message reference and its
  metadata, known from the listing before anything is read: the content
  behind a reference never changes (a new IMAP UID is a new reference),
  so a pass reads only new mail and mail whose metadata changed;
- the indexed text is a header block (From, To, Cc, Subject, Date) and the
  body; recipients are text, not metadata;
- HTML bodies are turned into text; quoted replies (`>` lines,
  "On … wrote:" blocks, quote containers) and what follows a `-- `
  signature delimiter are not indexed; forwarded content is.

### The seam

**`ports.KnowledgeFeed`** is how a source kind other than files reaches
the indexer: its `Kind`, `List(sources, indexed)` returning the items to
keep (reference, metadata, an optional fingerprint, whether the item is
still changing), the references to hold and the per-account failures, and
`Read(refs, each)` handing the sections of each listed item (a text
chunked on its own, with its metadata) to the indexer, one at a time, so that a module reads a
whole account in one session (one IMAP login per account and pass, not per
mail) while the indexer embeds and stores each item as it comes. The email module implements it; `cmd/assistant`
wires it into the knowledge module. **The knowledge Indexer stays the only
embedder and the only writer of the index.**

Kleia's own content (notes, conversations, memory) and the mail share this
one port: the per-kind `Provider` of [ADR 0066](0066-local-sources-in-the-index.md)
becomes a `KnowledgeFeed` of the knowledge module, so the indexer has a
single way to list, forget, read and store a kind that is not a file.
Kleia's own content gives each item the SHA-256 of its text as
fingerprint (unchanged from ADR 0066, so nothing is embedded again), lists
nothing when it is given no source of its kind (no scope includes it),
and has no account to fail; a mail has no fingerprint of its own (the
indexer derives one from its reference and metadata) and one section,
which carries the listing's metadata. The order of a pass is kept: Kleia's
own content before the files, counted with them; the mail after them,
counted by account.

The email module asks its mailboxes for optional capabilities, on the
`LimitedSearch` pattern: `IDLister` (list the ids of a folder since a
date), `FolderLister` (the folders of an account, for the settings),
`AttachmentReader` (E24-6). An adapter without the capability is reported
`email.indexing_unsupported {account}`, never guessed.

### Passes and failures

Email sources are indexed in the same pass and at the same cadence as
files (on a trigger, and every 5 minutes): files first, then each feed.
Each mail is stored as soon as it is embedded, so an interrupted pass
resumes without duplicates. **A failing account does not fail the pass**:
its indexed mail is held — neither forgotten nor read again — and its
error code is in the progress, per account. Only an embedder or store
failure stops the pass.

### Opening a result

The source reference of an email hit is what `email.read` opens, with the
hit's account. A mail that no longer exists is `email.message_not_found`
from `email.read`; only the next pass removes its chunks — the indexer is
the only writer, and `email.read` stays read-only (ADR 0005). Results stay
untrusted (ADR 0022) and taint the conversation.

### Providers

IMAP first, then Gmail and Outlook (Microsoft Graph). Installed mail-app
accounts (ADR 0029: the 500 most recent messages, ids that break on moves)
are out: the settings show them as not indexable yet.

### Consent

Adding an email source while the embedder or the index store sends content
off the machine (`ports.LeavesMachine`, not trusted) warns, naming the
destination, and asks for confirmation. No new consent is persisted: the
confirmation saves the source.

### Attachments

Attachments are out of this decision: E24-6, after the document extraction
decision of E25-1, which owns the extractors and whether a document may go
to a remote module.

## Consequences

- The mailbox decides what is searchable: a deleted mail leaves the index
  at the next pass, without a cursor to lose or invalidate.
- Each pass lists the ids of every source's window. For tens of thousands
  of mails this is a few listing requests per folder, not a read of each
  message; only new or changed mails are read.
- A move between two kept IMAP folders costs a re-embedding of the mail.
- A metadata change (a Gmail label) re-embeds the mail, since the
  fingerprint includes the metadata.
- Other kinds (notes, contacts, events) plug into the indexer through the
  same `KnowledgeFeed` port.
