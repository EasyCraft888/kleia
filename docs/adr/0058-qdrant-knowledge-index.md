# 0058 – Qdrant as an optional remote knowledge index

- Status: accepted; superseded in part by [0083](0083-qdrant-over-grpc.md)
  (the REST client and its `GET /` version read: Qdrant over gRPC) and by
  [0086](0086-refocus.md) (the desktop setting for the user's own server)
- Date: 2026-11-26
- Amends: [0014](0014-local-semantic-search.md) in part (§ Store)

## Context

[ADR 0014](0014-local-semantic-search.md) keeps the knowledge index in
`knowledge.db`, a SQLite database next to the conversations, searched by
sqlite-vec and FTS5. Some users already run a vector database, or want one
index shared by several machines, or a corpus larger than an exhaustive
local search handles well. Qdrant is the open-source vector database most
of them host or rent; since 1.10 its Query API fuses several searches in
one request and its sparse vectors can be weighted by IDF on the server.

The index is derived data: whatever store holds it, it is rebuilt from the
user's sources at will. That property, and the contract of
`ports.KnowledgeIndex` (features/knowledge/index.feature), must not depend
on the store.

## Decision

**§ Store, amended: a remote store is optional, the local SQLite index stays
the default.** `ports.KnowledgeIndex` gains a second adapter,
`internal/adapters/qdrant`, used only when the user chooses it (settings
and wiring: E38-12). Everything else in 0014 holds.

**Own HTTP client, no SDK.** The adapter speaks Qdrant's REST API with
`net/http` and JSON. The server's key is read from `ports.Secrets` (the
reference `provider/qdrant`) at each request and sent only in the `api-key`
header, never in an address or a body. No redirect is ever followed, on
the default client or on a copy of an injected one, so the key never
reaches another address than the one the user gave.

**Qdrant 1.10 or later.** The Query API, its RRF fusion and the `idf`
modifier of sparse vectors come with 1.10: `SetModel` reads the server's
version (`GET /`) once per index and refuses an older server, or one that
tells no version, with `knowledge.store_rejected`.

**One collection, the model inside it.** One collection, `kleia` by default,
with a named dense vector `dense` (cosine, at the model's size) and a named
sparse vector `bm25` (modifier `idf`). It holds three kinds of points, told
apart by the payload's `type`:

- `meta`: the model and its dimensions, with no vector;
- `source`: kind, ref, fingerprint, indexed_at and chunk count, with no
  vector;
- `chunk`: kind, ref, position and text, with both vectors.

Point ids are UUIDs derived from (type, kind, ref, position), the position
in the last six bytes so that equal scores rank a source's chunks in order.
`SetModel` with another model deletes and recreates the collection at the
new size (and its keyword payload indexes on type, kind and ref), then
writes the meta point: vectors of two models are never compared. It never
deletes a collection Kleia does not own: with no meta point, the collection
is deleted only if it is absent, empty or of Kleia's exact shape (the dense
vector `dense` and the sparse vector `bm25`, nothing else); otherwise
`SetModel` fails with `knowledge.store_foreign_collection {collection}` and
the user chooses another name.

**The hybrid search mapped onto Qdrant.**

| SQLite index (0014) | Qdrant index |
| --- | --- |
| sqlite-vec `vec0` top-k, int8 | prefetch on `dense`, cosine, float32 |
| FTS5 BM25, `unicode61 remove_diacritics 2` | prefetch on `bm25`: sparse vector of the words (runs of letters and numbers), folded unicode61-like (lower-cased, every nonspacing mark stripped), the count of each word under its FNV-1a 32-bit hash; the server's `idf` modifier weighs each term: an IDF-weighted term frequency, no saturation or length normalisation |
| fused in Go by RRF, k = 60 | fused on the server, `query: {fusion: rrf}` (Qdrant's k) |
| limit 8 by default, 50 at most; candidates max(4 × limit, 20) | the same: prefetch limit = candidates, query limit = limit |

A search is **one** Query API request. With only a vector or only words it
is that one search alone; with neither, no request. The user's text only
ever becomes a sparse vector of numbers: never a filter, never a query
syntax. The BM25 is computed on the client so that it works on every
Qdrant ≥ 1.10, with no server-side inference model.

**Writes.** `Upsert` checks the vectors against the model, deletes the
source's points by a payload filter, writes the chunks, then the source
point, each request with `wait=true`. It is not transactional: a crash
leaves a source without its source point, which the indexer then sees as
new and indexes again.

**Failures are codes, with no fallback.** A transport failure, a 5xx, a
redirect, any other unexpected status or an unreadable answer is
`knowledge.store_unreachable` (`ports.ErrKnowledgeStoreUnreachable`); a 400
is a rejected request, not an unreachable server:
`knowledge.store_rejected` (an older Qdrant, or a collection of another
shape), as is a server older than 1.10; a 401 or 403 is
`knowledge.store_unauthorized` (`ports.ErrKnowledgeStoreUnauthorized`); a
collection that is not Kleia's is `knowledge.store_foreign_collection`; a
missing key is `settings.provider_key_missing {id: qdrant}`. A 404 on the
collection reads as an empty index. Nothing is written locally instead. Each failed request
logs one warning naming the endpoint and the code, never content or key.

**One contract for both stores.** The `@E16-2` scenarios run against the
SQLite index and, through `TestKnowledgeIndexContractOnQdrant`, against the
Qdrant index on a fake Qdrant server; the `@network` scenario runs them
against a real server (`KLEIA_QDRANT_URL`) to keep the fake honest.

## Consequences

- A user can keep the index on their own Qdrant, at their own scale; the
  default needs no server, as before.
- With a remote store, the indexed text leaves the machine: choosing it
  warns the user (E38-12), and content kept out of the journal (incognito,
  ADR 0036) must never be sent to it once such sources are indexed.
- Rankings are close but not identical between the stores (float32 cosine
  against int8, Qdrant's RRF constant, IDF-weighted term frequency rather
  than full BM25).
- The fake Qdrant server is test code we maintain; its fidelity rests on the
  `@network` run.
- A future store (a plugin, E31) passes the same contract.
- The index caches the model it read from the meta point. A request the
  server refuses (`knowledge.store_rejected`) during an upsert or a search
  drops that cache, so a collection recreated for another model by another
  machine is read again on the next call, without a restart (E38-12).
  A collection still serves one computer: each pass forgets the files
  that are not its own sources, so two computers sharing a collection undo
  each other's work (the user guide says so).
- Switching stores (E38-12) leaves the previous one untouched and fills the
  new one with a full pass; a remote store that fails is never replaced by
  the local index, `knowledge.search` fails with its code instead.
