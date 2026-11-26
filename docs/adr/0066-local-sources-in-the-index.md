# 0066 – Local sources in the knowledge index

- Status: accepted
- Date: 2026-11-26
- Amends: [0058](0058-qdrant-knowledge-index.md) and
  [0064](0064-search-scopes.md) in part (a chunk's `page`)
- Supersedes in part: [0036](0036-incognito-mode.md) (§ Memory)

## Context

[ADR 0014](0014-local-semantic-search.md) indexes the text files of the
user's folders; [ADR 0064](0064-search-scopes.md) gives the index typed
sources and named scopes. Epic E25 makes the rest of what Kleia already
holds locally searchable: PDF and Office documents in the indexed folders,
Kleia's notes, past conversations and the assistant's memory.

Kleia ships no document reader since E38-18: a document's text comes out of
the `document_analysis` routing table ([ADR 0057](0057-provider-choice-per-capability.md)),
by default the self-hosted Kleia toolkit
([ADR 0065](0065-self-hosted-toolkit.md)). Attachments already use it
([ADR 0030](0030-attachments.md)). This record does not choose a reader: it
settles what is specific to the index — which limits, which consent, what
is re-read, what a failure does — and how Kleia's own content (notes,
conversations, memory) reaches the indexer.

## Decision

### Documents in indexed folders

**Read through the router, never by a reader of the index.** The indexer
reads a `.pdf`, `.docx`, `.xlsx` or `.pptx` through `fsguard`, then hands
its bytes to the `document_analysis` router built from the settings
(`docrouter.FromSettings`). Legacy Office formats stay out, as they do for
attachments (ADR 0030).

**Limits of their own.** Indexed documents have their own settings keys,
with no interface: `knowledge.max_document_mib` (32) bounds the file,
checked by `stat` before any read or upload, and
`knowledge.max_extracted_text_mib` (4) bounds the text that comes back,
which bounds the embedding cost. There is no page limit: the page count is
only known after the upload. A document over a limit is skipped whole and
reported, never indexed in part. The 2 MiB limit of text files
(`DefaultMaxFileSize`) stays for text files only.

**The attachment consent is reused.** A remote module of the routing table
reads an indexed document only when the user consented to it, under
`documents.consented` by module id, the consent asked for attachments
(ADR 0057). There is no separate indexing consent. A remote module without
consent is not configured for the router, and the route goes on to its next
module: the order is the user's, not a fallback. A document that no module
reads is skipped and reported `document_analysis.not_configured` (`{type}`).
The consent wording of the Documents settings says that documents in
indexed folders are sent too.

**The fingerprint is the file's bytes.** Every file, text or document, is
fingerprinted by the SHA-256 of its bytes before any extraction. An
unchanged file is never extracted again, a changed one is re-extracted and
re-embedded, a deleted one forgotten.

**Failures are reported per file.** A file that cannot be extracted —
unreadable, encrypted, too large, no text found (a scanned PDF), no module
for its type — does not stop the pass. The indexer keeps the failures in
memory and publishes them in its progress: a bounded list (100) of the
file's reference, a code and its parameters, plus a count. A failed file is
not retried while its bytes, the routing table and the consents are
unchanged; a restart retries it once. A failure of the module itself
(unreachable, a refused key) stops the pass with its code, as an
embedder's failure does.

**A chunk knows its page.** `ports.KnowledgeMeta.Page` is the 1-based page
of a chunk, 0 for none. The SQLite index stores it in an additive column,
Qdrant in a payload field (amending ADR 0058 and the payload of ADR 0064);
it is not a filter dimension. A chunk never spans two pages. A
`knowledge.search` result shows the page.

### Kleia's own sources

**A provider per kind.** Notes, conversations and memory are not files:
each kind is a `Provider` of the knowledge module — its kind, `List` (the
references of its items with their fingerprints) and `Read` (an item's
sections with their metadata) — over its store's port, registered by
`cmd/assistant` when a scope includes the kind. A pass runs the providers
the way it walks the files: it embeds what is new or changed and forgets
what is no longer listed. A provider's fingerprint is the SHA-256 of the
text it indexes.

**Writes nudge, deletions forget.** A store decorator in the composition
root tells the indexer: a write calls `Indexer.Nudge()`, which queues a
pass and, unlike `Trigger`, never cancels the running one; a deletion
forgets the item's chunks at once (`Index.Forget`). The periodic pass
catches the rest, such as a note edited by hand on disk.

**The unit of each kind.**

- A note is one source: its title and body, dated by its last update.
- A conversation is one source (ref: its id), with a section per exchange:
  the user's text and the assistant's text only — no tool results,
  attachments or summary — dated by the user's message. A conversation is
  indexed by the periodic pass once it has been quiet for one rescan
  interval, so a live conversation is not re-embedded at each turn.
- A memory is one source (ref: its id), dated by its creation.

**An incognito conversation is never indexed**, and **no memory is saved
during an incognito conversation**: the memory write answers a code and
stores nothing. This supersedes the § Memory of
[ADR 0036](0036-incognito-mode.md), where memory writes went on as usual.

**A search never returns the current conversation.** `KnowledgeClause`
gains `ExceptRefs`, references a clause excludes; the core fills it with
the current conversation's id. Both stores apply it before fusion, as every
filter of ADR 0064: never a post-filter.

**Kleia's content leaving the machine is confirmed.** Adding a Notes,
Conversations or Memory source to a scope asks for confirmation when the
embedder or the store is remote (`ports.LeavesMachine`): the user's notes,
exchanges or memories would be sent there.

Results of every kind stay untrusted output and taint the conversation
(ADR 0064).

## Consequences

- E25-2 adds the document extraction, the limits, the page and the
  per-file failures; E25-3 lays the provider model with notes; E25-4 and
  E25-5 add conversations and memory as providers, E24-6 reuses the
  extraction for email attachments.
- OpenDocument and EPUB files only need the router to read them; their
  limits, fingerprint, consent and report are the ones above.
- Changing the embedding model re-extracts every document: no extracted
  text is cached.
- A conversation that changes after going quiet is embedded again whole,
  which is rare.
- A file that keeps failing is retried at every restart.
