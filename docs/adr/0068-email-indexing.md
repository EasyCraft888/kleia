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
- **a source that names no folder lists every folder but the trash and
  the spam**, and the folders under them, so that a mail deleted in a
  client — most clients move it to the trash — is forgotten too: on IMAP
  the folders the server marks `\Trash` or `\Junk` (RFC 6154 special use;
  a server that marks none has none left out, no folder is guessed by its
  name), on Outlook the well-known `deleteditems` and `junkemail` folders,
  on Gmail the `TRASH` and `SPAM` labels. A source that names one of them
  lists it;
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
- the fingerprint is the sha256 of the message reference, a fixed set of
  its metadata (account, sorted folders, sender, sender domain, date) and,
  when a message can change behind its id, the provider's version of it,
  all known from the listing before anything is read. The content behind
  an IMAP or Gmail reference never changes (an edited draft is saved as a
  new message, a new UID or id); an Outlook draft keeps its immutable id
  when edited, so its Graph `changeKey` is that version. A pass reads only
  new mail, mail whose metadata changed and mail of a new version. The
  metadata hashed is a frozen projection, not the whole chunk metadata: a
  field added to it later does not re-embed every mail;
- the indexed text is a header block (From, To, Cc, Subject, Date) and the
  body; recipients are text, not metadata;
- HTML bodies are turned into text; quoted replies (`>` lines,
  "On … wrote:" blocks, quote containers) and what follows a `-- `
  signature delimiter are not indexed; forwarded content is.

### The seam

**`ports.KnowledgeFeed`** is how a source kind other than files reaches
the indexer: its `Kind`, `List(sources, indexed)` returning the items to
keep (reference, metadata, an optional fingerprint, an optional version,
whether the item is still changing), the references to hold and the per-account failures, and
`Read(refs, each)` handing the sections of each listed item (a text
chunked on its own, with its metadata, or a document whose text the
indexer extracts, § Attachments) to the indexer, one at a time, so that a module reads a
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
indexer derives one from its reference, metadata and version, § The index
unit) and one section,
which carries the listing's metadata. The order of a pass is kept: Kleia's
own content before the files, counted with them; the mail after them,
counted by account.

The email module asks its mailboxes for optional capabilities, on the
`LimitedSearch` pattern: `IDLister` (list the ids of a folder since a
date), `FolderLister` (the folders of an account, for the settings),
`AttachmentReader` (§ Attachments). An adapter without `IDLister` is
reported `email.indexing_unsupported {account}`, never guessed; one
without `AttachmentReader` lists no attachment.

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
destination, and asks for confirmation. It also names the remote
`document_analysis` modules that already have their `documents.consented`
consent and are routed for a type an attachment is read as (PDF, Office,
e-book; § Attachments): they read the attachments of the indexed mail. The
settings compute them from the Documents section's view (routes, remote,
consented), with no new backend call. No new consent is persisted: the
confirmation saves the source.

### Attachments

**One indexed source per attachment.** Each attachment of a mail an email
source keeps is an item of the email feed of its own: its reference is the
mail's, then `#` and its 1-based rank among the mail's attachments
(`work:v1.1.2.SU5CT1g#1`), stable since a mail's reference names one
version of it; its kind is `email` and its metadata the mail's (account,
folders, sender, sender domain, date). The scope rules and the search
filter treat it as its mail, the search shows it under its mail's account,
and `email.read` opens its mail from its reference. It is listed only
while its mail is: forgotten with it by the same diff, never read when a
rule leaves its mail out. An inline part (`Content-Disposition: inline`
with the `Content-ID` the HTML body shows it by) is not an attachment.

**The mailbox describes, the indexer reads.** The optional
`email.AttachmentReader` capability describes the attachments of a message
(`Attachments(id)`: rank, name, media type, decoded size as the server
announces it) and reads the decoded bytes of one (`ReadAttachment(id,
index)`): IMAP from `BODYSTRUCTURE` then `BODY.PEEK[<part>]` — never the
whole message, never marking it read — over one session per listing or
read; Gmail from the parts of the full format then
`messages.attachments.get`; Outlook from `/messages/{id}/attachments`
(file attachments only) then the attachment's `contentBytes`. Only a mail
new to the index is asked for its attachments (one request per mail, at
the listing); the attachments of an indexed mail are listed from the index
and read again only when its metadata changed (their fingerprint is their
reference and metadata, as a mail's). A mailbox without the capability
lists no attachment; an error describing them that does not say the mail
is gone fails the account, its mail held.

**A mail's attachments are recorded before the mail.** The read hands each
attachment of a mail (indexed, or recorded as skipped) before the mail
itself, so a mail in the index has every attachment recorded: a pass
stopped in between (a restart, a failing account, the embedder) leaves the
mail new to the index, and the next pass describes its attachments again,
each listed once. A mail indexed before its attachments were (an index
built before this decision) gets them only when it is listed as new again;
E24 ships in one release, so no index has such mail.

`ports.KnowledgeFeed.Read` hands, for an attachment, a document instead of
text (`KnowledgeSection.Document`: name, media type, announced size, and a
function that downloads its bytes). The indexer runs it through the path of
a document of an indexed folder (ADR 0066: the `document_analysis` router
built from the settings, the limit of extracted text, the failures and
their retry, the page or chapter of each chunk), a plain-text attachment as
a text file, the chunks carrying the mail's metadata. Nothing about
extraction is duplicated, and the indexer stays the only extractor,
embedder and writer of the index.

**Limits.** Two settings keys, without an interface, as the document
limits of ADR 0066: `knowledge.email_attachments.max_mib` (10) and
`knowledge.email_attachments.types` (extensions without their dot; by
default every format the file index reads: the documents of ADR 0066 and
0067 and the plain-text formats). The type is the extension of the file
name, else the one of its media type. The size is checked on the decoded
size the server announces (three quarters of a base64 part) before any
download, then on the bytes. A size that is not a positive whole number is
`knowledge.invalid_attachment_size`, a type the index does not read
`knowledge.unknown_attachment_type {type}`.

**Skipped, never silently lost.** An attachment over the size, of a type
left out, that no module reads (`document_analysis.not_configured`) or
whose text cannot be extracted (encrypted, unreadable, no text) is skipped
and counted in its account's progress (`Progress.Accounts[].skipped`); the
last two are listed in `Progress.Failed` with the attachment's reference,
as a document of a folder. The index records a skipped attachment with no
chunk and a fingerprint marked skipped, so the next pass lists it again
from the index; while the indexer remembers why it was skipped it counts
it without reading it, and it reads it again after `Retry` (the routes, the
consents or these limits changed) or a restart.

**No new consent.** A remote module of the router reads an attachment only
under its `documents.consented` consent, as an indexed document; the
consent wording of the Documents settings says that the attachments of the
indexed emails are sent too.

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
- A new mail costs one more request, to describe its attachments, and each
  attachment within the limits a download and a read by a module of the
  document analysis. The progress of an account counts its mails only: an
  attachment is an item attached to its mail (`KnowledgeItem.Attached`),
  counted only when skipped.
