# 0083 – Qdrant over gRPC

- Status: accepted; superseded in part by [0086](0086-refocus.md)
  (the desktop setting for the user's own Qdrant server)
- Date: 2026-11-28
- Supersedes: [0058](0058-qdrant-knowledge-index.md) in part (§ Own HTTP
  client, no SDK; the version read with `GET /`)

## Context

[ADR 0058](0058-qdrant-knowledge-index.md) gave `ports.KnowledgeIndex` a
second adapter, `internal/adapters/qdrant`, which speaks Qdrant's REST API
(port 6333) with our own `net/http` client and JSON types. Those types
mirror a large and moving API by hand: every request and answer of the
Query API, the filters, the sparse vectors and the collection shapes is
code we write and keep in step with Qdrant.

Qdrant also serves a native gRPC API (port 6334), described by protobuf
files it publishes, with an official Go client (`github.com/qdrant/go-client`)
generated from them. The gRPC API carries the same operations (prefetch,
RRF fusion, sparse vectors with the `idf` modifier, payload indexes,
filters) with typed messages and less encoding work on both sides. The
self-hosted Kleia gateway (E45-5) will reach Qdrant with the same adapter,
so the adapter's constructor has to suit it too.

Nothing runs in production yet: no user configuration has to be carried
over.

## Decision

**§ Own HTTP client, no SDK, superseded: the official Go client, over
gRPC.** The adapter uses `github.com/qdrant/go-client/qdrant` and nothing
else to talk to Qdrant. The REST code path (`net/http`, the JSON types, the
redirect guard) is removed; there is no REST fallback.

**The address is the gRPC address.** `KnowledgeStore` gains no field: the
port of its URL is Qdrant's gRPC port, 6334 when the URL gives none,
whatever the scheme. `http` connects in plain text, `https` over TLS with
the system's roots. So `KnowledgeStore.KeyFits` (the key bound to the
URL's host and port), the consent kept "while the same kind, address and
collection stay chosen" and `LeavesMachine` keep their rules unchanged:
they compare the address traffic actually goes to.

**The key.** It is still read from `ports.Secrets` (`provider/qdrant`) at
each call, and sent only as the `api-key` gRPC metadata, go-client's own
mechanism; never in an address or a message. A gRPC connection goes to the
one address it was dialled for: there is no redirect to guard against.

**Limits.** Each call carries a 30 s deadline (replacing the HTTP client's
timeout); an answer is at most 32 MiB (`MaxCallRecvMsgSize`, the REST
adapter's `maxResponse`).

**§ Qdrant 1.10 or later, the version read through `HealthCheck`.** The
server's version comes from the `version` of `Qdrant.HealthCheck`, read
once per index, instead of `GET /`; the minimum (1.10) and the refusal
(`knowledge.store_rejected`) are unchanged.

**Errors map from gRPC status codes, to the same codes as before.**
`Unauthenticated` and `PermissionDenied` are
`knowledge.store_unauthorized`; `NotFound` on the collection reads as an
empty index; `InvalidArgument` and `FailedPrecondition` are
`knowledge.store_rejected` (and drop the cached model, as a 400 did);
`Unavailable`, `DeadlineExceeded` and any other code are
`knowledge.store_unreachable`. A cancelled context returns the context's
error, with no log.

**Everything else in 0058 holds**: one collection with the model inside
it, the same points and point ids, the same client-side BM25 sparse
vector, the same RRF query with the filter on each prefetch, the same
writes, the same codes and no local fallback.

**Lifecycle.** The adapter's index holds a gRPC connection, so it has a
`Close() error` (`io.Closer`); `ports.KnowledgeIndex` does not, and the
SQLite index is untouched. The knowledge engine closes the index it
replaces and the one a connection test opened.

**`DialOptions` in `Options`.** `Options` loses its `HTTP` client and gains
`DialOptions []grpc.DialOption`, passed to the connection. The gateway
(E45-5) reuses the same constructor, and the tests inject an in-memory
dialer. `New` still sends nothing.

**The fake Qdrant is a gRPC server.** The acceptance fake implements
go-client's generated `Qdrant`, `Collections` and `Points` servers on an
in-process gRPC server over `bufconn`, keeping its in-memory model, its
scoring (cosine, IDF, RRF), its filters, its key checks and its request
log. The `@network` contract still runs the shared scenarios against a
real server (`KLEIA_QDRANT_URL`, now its gRPC address) to keep it honest.

## Consequences

- Qdrant's API is typed for us: less hand-written encoding, and a Qdrant
  upgrade is a dependency bump rather than a review of our JSON types.
- The dependency tree grows by go-client, `google.golang.org/grpc` and
  protobuf.
- A Qdrant reachable only through its REST port no longer works: a server
  behind a proxy or load balancer that forwards HTTP/1.1 only cannot carry
  gRPC (HTTP/2). The user guide says so.
- Qdrant Cloud is reached on its gRPC port, 6334, with the cluster's
  address.
- The `qdrant` profile of `compose.yaml` publishes 6334 only; the user
  guide, the toolkit page and the settings hint give `http://127.0.0.1:6334`.
- No configuration migration: a store saved with a REST address (port
  6333) has to be changed by hand, which nobody needs since nothing is in
  production.
- The fake Qdrant changes transport, not semantics; its fidelity still
  rests on the `@network` run.
