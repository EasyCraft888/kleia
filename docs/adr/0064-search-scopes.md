# 0064 – Named search scopes

- Status: accepted; superseded in part by [0086](0086-refocus.md)
  (the scope of a project conversation)
- Date: 2026-11-26
- Amends: [0014](0014-local-semantic-search.md) in part (§ Security: one
  global list of sources), [0058](0058-qdrant-knowledge-index.md) in part
  (the payload of a chunk point)

## Context

[ADR 0014](0014-local-semantic-search.md) indexes one global list of files
and folders, and `knowledge.search` searches all of it. The epics that
follow add other kinds of sources: emails (E24), notes, documents, past
conversations and memory (E25), contacts (E28), events (E29), and projects
that bring their own sources (E30). Two needs come with them:

- searching **a part** of what is indexed: a project's folder and its
  emails, not every file and every message the user ever indexed;
- filtering by what a source holds rather than by its name: the emails of
  one account, from one folder, not from one sender, since a date.

A source can belong to several parts at once: a folder is in a project and
in the default part. Embedding is the costly step (minutes for a large
folder, a remote provider's bill), so a chunk must not be embedded twice
because two parts include it.

## Decision

**A scope is a name, typed sources and their rules.** The settings hold
named scopes and the id of the default one:

- a **scope**: an id (stable, written by Kleia), a name (the user's), and
  its sources;
- a **source**: a kind, a reference within the kind, and include / exclude
  rules;
- a **rule**: a dimension and a value. A chunk is in a source when it is of
  the source's kind and reference, meets at least one include rule of each
  dimension the source includes on (values of one dimension are
  alternatives, dimensions add up), and meets no exclude rule. A source
  with no include rule takes everything of its reference.

**The source kinds and the dimensions each one accepts.**

| Kind | Reference | Include on | Exclude on |
| --- | --- | --- | --- |
| `file` | an absolute path, file or folder | — | `path` (a file or folder inside the reference) |
| `note` | — (Kleia's notes) | `folder` | `folder` |
| `email` | the account id | `folder`, `since` | `folder`, `sender` |
| `contact` | the account id | — | — |
| `event` | the account id | `folder` (a calendar), `since` | `folder` |
| `conversation` | — (past conversations) | `since` | — |
| `memory` | — (the memory module) | — | — |

`since` is a date (`YYYY-MM-DD`, the start of that day in UTC); an
`exclude` on it has no meaning and is refused. A kind is valid in the
settings before its indexer exists: the scope keeps it, the interface does
not offer it, and nothing is indexed for it.

**A chunk is indexed once; a scope is a filter at search time.** The index
keeps one copy of each source, whatever the number of scopes that include
it. What is indexed is the union of the sources of every scope: the indexer
walks each `file` source minus its exclusions, and keeps a file that at
least one scope keeps. A source no scope uses any more is forgotten by the
next pass, chunks and vectors (ADR 0014, § Security). Every change of a
scope starts a pass, as a change of the sources does today; a scope that
only reorders or renames what is already indexed embeds nothing.

**Metadata is stored per chunk.** A chunk carries, when its source knows
them, an `account`, a `folder`, a `sender` and a `date`. Rules filter on
them at search time: changing a rule never re-embeds anything.

**The store filters by kind, reference and metadata; the core turns rules
into that filter.** `ports.KnowledgeQuery` takes a filter: a list of
clauses, a chunk matching one of them (a clause: a kind, a set of exact
references, metadata predicates — a field among a set of values, or
outside it), and an optional date range. The store applies it to **both**
the vector top-k and the BM25 top-k, before fusion: a filtered search never
returns a chunk outside the filter, whatever its score, and the
candidates of each list are all inside the filter. Rules on paths are
resolved by the core: a `file` source becomes the exact references of the
indexed files under it minus its exclusions. The stores keep no notion of
a path, a folder hierarchy or a scope.

- SQLite (ADR 0014): metadata are columns of `knowledge_chunks`, added by a
  versioned migration of `knowledge.db` that keeps the existing chunks. A
  filtered vector search is an exhaustive scan of the chunks that match,
  their int8 distance computed by sqlite-vec — exhaustive, as the `vec0`
  search already is.
- Qdrant (ADR 0058): metadata are payload fields of the chunk point, the
  date in Unix seconds; the filter is a Qdrant filter (`should` of the
  clauses, `match any`, `range`), set on each prefetch. Points written
  before have no metadata and match on kind and reference as before: no
  rebuild.

**The model never reads or changes a scope.** Only the user edits scopes,
in Settings › Semantic search. `knowledge.search` has no scope argument:
the core resolves the **active scope** — the default one until projects
(E30) and the per-conversation choice (E26-8) bring others — and passes it
as the filter. The tool's arguments may only **narrow** the search inside
the scope, by kind and by date range: a kind the scope does not hold finds
nothing, never something else. Scopes never appear in the model's context,
not even their names. Results stay untrusted output and taint the
conversation.

**The default scope.** The settings always have one; it cannot be deleted.
A configuration written before scopes, with a `knowledge.sources` list, is
read as one scope, "Default", holding those paths as `file` sources: the
same files are indexed, with the same fingerprints, so nothing is embedded
again. Deleting another scope removes from the index the sources no other
scope uses.

**Errors are codes.** An invalid scope, source or rule is a
`knowledge.*` code with its parameters; refusing to delete the default
scope is `knowledge.default_scope_locked`.

## Consequences

- E24, E25, E28 and E29 add an indexer for their kind and write the
  metadata of their chunks; the scope model, the filter and the settings
  do not change.
- E30 gives each project a scope, and E26-8 lets a conversation choose
  one: the active scope becomes a choice, the filter stays the same.
- A file kept by one scope and excluded by another is indexed once and
  found only in the first.
- Resolving `file` rules to exact references costs one listing of the
  indexed sources per search; a corpus of 10⁵ files sends that many
  references to the store. Should it grow past that, the store would keep
  the ancestors of each path and the clause would match on them.
- A filtered SQLite search scans the chunks of the scope instead of using
  the `vec0` k-nearest search; it stays linear, as ADR 0014 already
  accepts.
