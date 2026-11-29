# 0084 – Toolkit gateway over gRPC

- Status: accepted
- Date: 2026-11-28
- Amended: 2026-11-29 (E45-4: the transcription model is the gateway's
  alone; the desktop names none)
- Supersedes: [0065](0065-self-hosted-toolkit.md) in part (§ One base URL,
  three standard APIs, the toolkit as a provider,
  `ToolkitSettings.Provider()`, included; "a Kleia protocol in front of
  the services" and "an API key for the self-hosted toolkit" among the
  alternatives rejected; § No credential), [0067](0067-epub-through-the-toolkit.md) in part (the
  proxy's `/v1/convert/epub` route)
- Cites: [0004](0004-mcp-rather-than-grpc.md)

## Context

[ADR 0065](0065-self-hosted-toolkit.md) made the Kleia toolkit a Docker
Compose stack behind a Caddy reverse proxy: one base URL routing four HTTP
APIs (OpenAI transcription and embeddings, docling-serve, pandoc-server) and
a `GET /health`, with no credential and no protocol of Kleia's own. It
rejected "a Kleia protocol in front of the services" (a fourth client to
write) and "an API key" (the user's network protects a toolkit off
loopback).

The toolkit now has to run on a server of its own: a Dokploy VPS behind a
public domain (Traefik, TLS), shared by the user's computers. That needs
what 0065 rejected:

- a credential, since a public address is not the user's network;
- calls that stay well under a proxy's read timeout (Traefik: 60 s), while
  a document conversion or a one-hour transcription takes minutes;
- one entry point for the semantic index too (Qdrant, ADR 0083), so that a
  computer's index lives with the toolkit, not beside it;
- a contract Kleia controls, versioned, so that a desktop and a gateway of
  different versions tell each other so.

[ADR 0004](0004-mcp-rather-than-grpc.md) chose MCP over gRPC for plugins:
plugins expose tools to a model, an ecosystem gRPC does not have. The
toolkit is the opposite case: a fixed set of typed services between two
programs Kleia ships both ends of, with large binary payloads, streams and
deadlines. gRPC fits it; 0004 stands for plugins.

Nothing runs in production: no coexistence with Caddy, no configuration
migration.

## Decision

### A standalone gateway, gRPC end to end

A new Go binary, **`cmd/toolkit-gateway`** (grpc-go), replaces Caddy and is
the only way into the toolkit: embeddings, document conversion,
transcription and the Qdrant index. **Choosing `kleia_toolkit` always means
gRPC**, loopback included: the desktop has no HTTP path to the toolkit any
more. `cmd/toolkit-gateway` is a second composition root beside
`cmd/assistant`.

The gateway reaches its upstreams with Kleia's existing adapters
(the embedder of E38-10 on llama-server, docling, pandoc, the remote
transcriber on speaches, the Qdrant adapter of ADR 0083 over Qdrant's gRPC
API). It reads every upstream address and secret from its environment,
never from a request:

- `KLEIA_TOOLKIT_LISTEN` (default `:8765`);
- `KLEIA_TOOLKIT_API_KEY`;
- `KLEIA_TOOLKIT_<UPSTREAM>_URL`, plus `_API_KEY` or `_COLLECTION` where an
  upstream needs one (`KLEIA_TOOLKIT_EMBEDDINGS_URL`,
  `KLEIA_TOOLKIT_DOCLING_URL`, `KLEIA_TOOLKIT_PANDOC_URL`,
  `KLEIA_TOOLKIT_SPEACHES_URL`, `KLEIA_TOOLKIT_QDRANT_URL`,
  `KLEIA_TOOLKIT_REDIS_URL`), and `KLEIA_TOOLKIT_EMBEDDING_MODEL`.

An upstream with no URL is a capability the gateway does not serve
(`settings.provider_unsupported` {id: `kleia_toolkit`, capability}).
The direct connections that are not the toolkit (the docling module with
its own URL, the `qdrant` store kind, OpenAI-compatible providers) keep
their own adapters.

### A hexagonal core

`internal/gateway` is the gateway's core, added to depguard's core list:
it imports only the standard library, `internal/ports` and
`internal/errcode`, never an adapter, gRPC, Redis or the generated wire
types. The desktop's core and `internal/gateway` never import each other;
both depend on `internal/ports`. Its own ports are added as tickets need
them (`Identities` first; jobs, uploads and the index later). Its
upstreams are typed with `internal/ports` interfaces in
`gateway.Upstreams`, nil when not configured.

The inbound adapter `internal/adapters/toolkitgrpc/server` only translates
proto to the core; `internal/adapters/toolkitgrpc/wire` holds the proto ↔
ports conversions and the error mapping both sides share;
`internal/adapters/toolkitgrpc` is the desktop's client.

### Contract and versioning

The contract is the protobuf package **`kleia.toolkit.v1`** under
`proto/kleia/toolkit/v1/`, **one file per service** (`toolkit.proto`,
`embeddings.proto`, `index.proto`, then `uploads`, `jobs`, `documents`,
`transcription`), generated into `pkg/toolkitpb` (committed). Codegen uses `buf`
with `protoc-gen-go` and `protoc-gen-go-grpc`, pinned as `go tool`
directives in `go.mod`; `task proto` regenerates.

- `task lint` runs `buf lint`, fails when `task proto` would change the
  generated code, and runs `buf breaking` against `origin/main`:
  `kleia.toolkit.v1` only grows; a break is a `v2`.
- `Toolkit.Info` (no key) returns the gateway's version, its
  **API revision** and the capabilities its environment configures. The
  revision is 1 until a release and grows with each released addition; a
  client requires a minimum, and an older gateway is
  `settings.toolkit_outdated` (E45-6).
- **Versioning (E45-6).** The gateway serves `gateway.APIRevision`; the
  desktop client needs its own constant, `toolkitgrpc.RequiredAPIRevision`
  (1), never read from the gateway's (a unit test only asserts
  `RequiredAPIRevision <= gateway.APIRevision`). A gateway is outdated when
  `found < required`; a higher revision is accepted. Bump order: the
  gateway's revision first, with the addition; the client's after a
  release that ships it. Bumping the client's after a release is a one-way
  door for the users of older gateways.
- `grpc.health.v1` is the standard health service, `SERVING` once the
  server is up.
- **The client's check (E45-6).** Before its first capability call on a
  connection, the desktop asks `Toolkit.Info`, with no metadata. The check
  is two interceptors (unary and stream) installed on every connection the
  client dials, so every RPC but `kleia.toolkit.v1.Toolkit/*` and
  `grpc.health.v1` goes through it, whatever service adds it. A revision
  below the client's, or an `Info` the gateway does not know
  (`Unimplemented`, found 0), is `settings.toolkit_outdated`, and the call
  is not sent. Only a pass is kept, on the connection: an outdated gateway
  upgraded at the same address passes at the next call, without a restart.
  Any other failure of `Info` is neither kept nor blocking: the call
  itself tells. A capability call answered `Unimplemented` without an
  `ErrorInfo` (a service the gateway does not know) drops the pass, so the
  next call asks `Info` again; a pass asked before such a reset is not
  kept (one atomic word holds the pass and a reset generation).
- `Toolkit.CheckKey` (keyed, empty request and answer) answers once the
  interceptor accepted the caller's key: it reaches no upstream and never
  echoes the identity (E45-2).

### Identity and keys

Single user, with a multi-user-ready contract: the auth interceptor resolves
a stable **identity**, `default`, for the environment's key and for no key.
An identity is **never derived from the key's value**, so a later key store
names identities without changing the contract.

- One key, `KLEIA_TOOLKIT_API_KEY`, presented in the gRPC metadata
  `authorization: Bearer <key>` and compared in constant time. Without it, every caller is
  `default`.
- The gateway **refuses to start with a key shorter than 32 characters**.
- `grpc.health.v1`, `Toolkit.Info` and server reflection (which describes
  the public contract, for `grpcurl`) need no key; every other call does.
- On the desktop the key is bound to the toolkit's address and **never
  sent over `http://` except to loopback** (`settings.insecure_transport`).

On the desktop (E45-2):

- **Saved with the address.** The "Kleia toolkit" section saves the key
  with the address, in one configuration write, keychain first: the key
  goes to the system keychain under the reference of the address's host,
  and the configuration keeps `toolkit.api_key` (the reference) and
  `toolkit.api_key_for` (the `BaseURL()` it was typed for, loopback
  included). A keychain that fails to write is
  `settings.keychain_unavailable` with nothing saved. The section shows
  whether a key fits the address (`HasKey`, computed on read) and can clear
  it.
- **One reference per host (deviation from the framing).** The framing
  named a single reference, `provider/kleia_toolkit`. With one slot, the
  key typed for a new address overwrote the keychain before the
  configuration moved: a call still holding the previous settings (an
  indexer pass, a search, `CheckKey`) passed `KeyFits` for the old host and
  read the new key, sending it there, and a failed configuration write left
  it so for good. The reference is therefore
  `provider/kleia_toolkit/<first 16 hex digits of the SHA-256 of the
  lowercased host:port>` (`ports.ToolkitKeyRef`). `Set` writes the new
  reference, saves the configuration naming it, then deletes the previous
  one (already gone is fine, another failure is logged, not fatal); a
  failed configuration write deletes the new reference when it differs
  from the previous one. A stale reader gets the old key or none, never the
  new one. `KeyFits` also requires the reference to be the one of the
  address's host, so a hand-edited configuration never reads another
  host's key. `Set` writes and deletes only references it derives, under
  `provider/kleia_toolkit/`, and `yamlconfig` refuses any other
  `toolkit.api_key` (`provider/openai` would otherwise be overwritten or
  deleted by the section).
- **Bound to its host.** `ToolkitSettings.KeyFits` sends the key only to
  the host (and port) it was saved for (`ports.SameHost`, shared with the
  `qdrant` store's key), under that host's reference; an empty binding
  matches nothing. Saving a new
  endpoint (`ports.SameEndpoint`: scheme, host and path, so `http` → `https`
  is new) deletes the key, unless a new one is typed in the same save, and
  withdraws the consents: the same predicate. A new key alone keeps them.
- **Transport.** `ToolkitSettings.KeyTransportAllowed`: https, or http to
  `localhost`, `127.0.0.0/8` or `::1`; `Trusted` grants no exception. A key
  that would remain under another http address is refused at save, and a
  configuration edited by hand is refused before any call, with nothing
  dialled. Without a key, http stays allowed anywhere.
- **Read at each call.** One resolver of the client (`keyed`) serves every
  keyed RPC: no key that fits → no metadata; transport refused →
  `settings.insecure_transport`; key missing from the keychain →
  `settings.provider_key_missing`; keychain failing →
  `settings.keychain_unavailable`; otherwise the metadata
  `authorization: Bearer <key>`, added per call (no `PerRPCCredentials`).
  `grpc.health.v1` and `Toolkit.Info` never read the keychain.
- **State.** The section's state is, in this order: `unreachable`
  (health not `SERVING`, or any failure of the key check other than the
  key), `outdated` (`Toolkit.Info` older than the client needs, E45-6: the
  view carries the gateway's version and the revision needed, for the
  detail line; any other failure of `Info` does not decide the state),
  `unauthorized` (`Toolkit.CheckKey` refused) or `ready`.

### Errors

A coded error (`internal/errcode`) leaves the gateway as a gRPC status
carrying an `ErrorInfo`: domain `kleia.toolkit`, reason the error code,
metadata its params plus, for a port sentinel, its name from a **fixed
registry** (`embedding.unauthorized`, `embedding.rate_limited`,
`embedding.unavailable`, `embedding.mismatch`, `knowledge.model_mismatch`,
`knowledge.unknown_kind`, `knowledge_store.unreachable`,
`knowledge_store.unauthorized`, `toolkit.outdated`…; a name is never
reused). The client
rebuilds the same coded error wrapping the same sentinel, so `errors.Is`
callers and the interface's codes are unchanged. The status message names
the code and the sentinel only, never an upstream's text.

Transcription's sentinels (E45-4), final names never renamed:

| Name | Sentinel | gRPC code |
| --- | --- | --- |
| `transcription.unavailable` | `ports.ErrTranscriberUnavailable` | `Unavailable` |
| `transcription.audio_unreadable` | `ports.ErrAudioUnreadable` | `InvalidArgument` |
| `transcription.language_unsupported` | `ports.ErrLanguageUnsupported` | `InvalidArgument` |
| `transcription.audio_too_long` | `ports.ErrAudioTooLong` | `InvalidArgument` |
| `toolkit.upload_purpose` | `gateway.ErrUploadPurpose` | `FailedPrecondition` |

A transport failure of a transcription call is
`ports.ErrTranscriberUnavailable` on the client.

| Error | gRPC code |
| --- | --- |
| the gateway's key refused (`gateway.ErrUnauthenticated`) | `Unauthenticated` |
| an upstream refused the gateway's own credential | `PermissionDenied` |
| rate limited | `ResourceExhausted` |
| upstream unavailable | `Unavailable` |
| an answer that does not fit (mismatch) | `Internal` |
| capability not configured (`gateway.ErrNotConfigured`) | `Unimplemented` + `settings.provider_unsupported` |
| the toolkit busy: a full queue, a spent upload budget | `ResourceExhausted` + `settings.provider_busy` |
| an upload or a job of nobody, or of another identity | `NotFound` |
| a job id taken by another upload | `AlreadyExists` |
| a job lost by a restart | `Aborted` |
| an Append past the confirmed offset, a Submit before the upload is complete | `FailedPrecondition` |
| a request the gateway refuses (a model it does not serve) | `InvalidArgument` |
| a gateway older than the client needs (`wire.ErrOutdated`, raised by the client's check) | `FailedPrecondition` + `settings.toolkit_outdated` |
| cancelled / past its deadline | `Canceled` / `DeadlineExceeded` |

On the client, a transport failure with no `ErrorInfo` is the capability's
unavailable sentinel, an unknown service (`Unimplemented` with no
`ErrorInfo`) is `settings.provider_unsupported`, and `Unauthenticated` is
`settings.provider_unauthorized` {id: `kleia_toolkit`} (E45-2). An
outdated gateway is `settings.toolkit_outdated` {id: `kleia_toolkit`,
required, found}, wrapping `wire.ErrOutdated` (E45-6), distinct from
`settings.provider_unsupported`, which stays for an upstream the gateway
does not configure; the knowledge store section names it too
(`knowledge.StoreCode`), and transcription passes it through as every
`settings.*` code.

### Embeddings

Synchronous. The gateway serves **one model**
(`KLEIA_TOOLKIT_EMBEDDING_MODEL`, default `ports.ToolkitEmbeddingModel`);
`Embed` carries the model the client expects and refuses another, so the
index label `kleia_toolkit/<model>` never lies about which model made the
vectors. `Embeddings.Model` reports the model and its dimensions, measured
once by the gateway on a fixed probe text, never user content: the
embedder's "Test" sends no text of the user's.

### Transport

The gateway serves plaintext h2c on `:8765`; TLS ends in front of it
(Traefik, `scheme=h2c`). It sends at most 64 MiB per message. The desktop
dials TLS with the system's roots for `https://`, none for `http://`; the
default stays `http://127.0.0.1:8765`. One connection per (address,
SHA-256 of the key): the client never keeps the key itself, a new
fingerprint retires the previous connection, which closes once no call
uses it (a call cut by a closing connection is never reported as the
caller's cancel), and the calls that carry no
key (health, `Info`) reuse the current connection to the address whatever
its key. The logs carry neither the key nor its fingerprint.

### Long operations: jobs and uploads

Document conversion and transcription are **jobs persisted in Redis**
(mandatory, behind the core's ports), fed by **chunked, resumable
uploads**: every call stays well under Traefik's 60 s read timeout, so its
configuration is never touched. Audio goes to the gateway as **FLAC** when
the desktop decodes it (E45-4).

**Documents.** `Upstreams` holds two `ports.TextExtractor`s: `Documents`
(docling-serve, `KLEIA_TOOLKIT_DOCLING_URL`) and `Books` (pandoc-server's
root, `KLEIA_TOOLKIT_PANDOC_URL`, posted to as it is). The core routes
`ports.EPUBMediaType` to `Books` and every other type to `Documents`; a
nil one is `ErrNotConfigured` for its route only. This replaces ADR 0067's
`/v1/convert/epub` route: the gateway reaches pandoc-server itself.
`pandoc.Protected` (DRM) runs on the desktop before anything is uploaded,
and again on the gateway.

**Transcription (E45-4).** `Upstreams.Transcriber` is a
`ports.Transcriber`: the remote transcriber (`remotetranscriber.New`) on
speaches (`KLEIA_TOOLKIT_SPEACHES_URL` + `/v1`, kind `openai`, local),
with no ffmpeg, no key and an HTTP client with no timeout (the job's
context sets the deadline). It serves **one model**
(`KLEIA_TOOLKIT_TRANSCRIPTION_MODEL`, default
`gateway.DefaultTranscriptionModel`, `deepdml/faster-whisper-large-v3-turbo-ct2`, the
one compose.yaml's `speaches-model` downloads), and only the server knows
it (amended 2026-11-29): the desktop sends an empty `model`, whatever its
settings saved, so changing the model is a server setting alone.
`Transcription.Submit{job_id, upload_id, language, model, max_duration}`
still refuses a non-empty model other than the served one with
`settings.provider_unsupported` {id, capability: transcription}, as
`Embed` does. The worker sends the recording **whole** and enforces
`max_duration` on speaches' answer: one longer is
`ports.ErrAudioTooLong`, its text dropped and never kept, so a recording
too long fails as it does on the desktop (`attachment.too_long`) even when
no ffmpeg measured it there. `Transcript{language, duration, segments,
decoder}` is the `WatchResponse`'s tag 5; its provider is not on the wire,
the desktop sets it.

On the desktop, `remotetranscriber` is split in two: the `Transcriber`
prepares (the format sniffed from the bytes, the system ffmpeg's measure
and decode, the choice to send a file as it is, the chunks, and the
duration check on the answer, shared by both senders), and a **`Sender`**
sends `[]Piece{Data, Format, Offset, Duration}`. The HTTP sender of the
OpenAI audio API is built in (the key read after the decode); the Kleia
toolkit's is `toolkitgrpc.Client.TranscriptionSender`, passed as
`Options.Toolkit` (toolkitgrpc imports remotetranscriber, never the
reverse). For the toolkit, ffmpeg decodes to **16 kHz mono FLAC**
(`-vn -map 0:a:0 -ac 1 -ar 16000 -c:a flac -f flac`, its length read from
STREAMINFO) instead of WAV chunks, in one piece; a file speaches takes and
that carries no picture still goes as it is; `Decoder` stays
`ffmpeg-system`. The gRPC sender refuses more than one piece, reports 0
then 100, and caps the whole job (upload, queue, transcription) at
**twice `MaxDuration`** (2 h without one): past it,
`settings.provider_timeout` {id, capability: transcription}, which the
interface words for a recording, and the job is cancelled. A gateway out
of reach is `settings.provider_unreachable` {id: `kleia_toolkit`}, as an
HTTP provider out of reach is. Since E45-7 the consent is held for the
toolkit's `BaseURL()` (see § Deployment). On the gateway, the speaches
upstream's upload limit is `KLEIA_TOOLKIT_AUDIO_MAX_BYTES`, the limit a
speaches 413 reports.

**Uploads** (`uploads.proto`). `Begin{size, sha256, purpose}` returns a
server UUID. The **purpose** (`DOCUMENT` or `AUDIO`; unspecified is
`InvalidArgument`) is kept with the session: it picks the limit, and a
`Submit` over an upload of the other purpose is `FailedPrecondition`
(`toolkit.upload_purpose`); a purpose whose capability the gateway does
not configure is refused at `Begin`. A document over 100 MiB is
`document_analysis.too_large`, a recording over
`KLEIA_TOOLKIT_AUDIO_MAX_BYTES` (256 MiB by default)
`transcription.file_too_large` {limit (MiB), source: provider}
(`InvalidArgument`), and an upload the disk budget cannot hold (`KLEIA_TOOLKIT_UPLOAD_BUDGET_BYTES`, the
sum of the files' sizes, computed and never stored) is
`settings.provider_busy`; the check and the file's preallocation hold one
lock. `Append{upload_id, offset, chunk}` takes at most 8 MiB (the server
receives up to 9 MiB): an offset below the confirmed one rewrites nothing
and returns it, one above is `FailedPrecondition`, and the Append that
completes the size checks the SHA-256 (a mismatch removes the upload).
`Status` returns the confirmed offset; `Abort` deletes an upload the
client gave up before its Submit (an upload a queued or running job reads
is kept). The session (Redis: owner, size,
SHA-256, offset, receiving or verified) lives 1 h, renewed by each Append;
the bytes are one file per upload id in `KLEIA_TOOLKIT_UPLOAD_DIR`, the
file named by the server's UUID only.

**Jobs** (`documents.proto`, `transcription.proto`, `jobs.proto`).
`Documents.Submit{job_id, upload_id, media_type}` and
`Transcription.Submit` take a job id the client chose (a canonical UUID)
over a verified upload. A known id over the same upload returns the job,
or queues it again when it is lost; over another upload it is
`AlreadyExists`. Each upstream has one bounded in-process FIFO:

| Variable | Docling | Pandoc | Speaches |
| --- | --- | --- | --- |
| `KLEIA_TOOLKIT_<UPSTREAM>_WORKERS` | 1 | 2 | 1 |
| `KLEIA_TOOLKIT_<UPSTREAM>_QUEUE` | 16 | 16 | 16 |
| `KLEIA_TOOLKIT_<UPSTREAM>_TIMEOUT` (per job) | 300 s | 300 s | 115 min |

Speaches' timeout stays below the desktop's cap for the default
`max_audio_minutes` (60, so 120 min): a user who raises it raises the
gateway's timeout too. A dictation submitted while a long recording runs
waits behind it in the queue: busy means a full queue, not a running job.
A full queue is `settings.provider_busy`, at once. A worker reads the
upload into memory (memory ≈ workers × 100 MiB for the documents, ≈
workers × 2 × the audio limit for speaches), calls the upstream under
the job's own context, deletes the upload as soon as the upstream
answered, whatever the answer, and records the outcome. The record
(`job:{identity}:{job_id}`) keeps the error code, its params and the
**name of the registry sentinel** it wraps, so a bare sentinel
(`ports.ErrDocumentEncrypted`…) survives between the worker and `Watch`. A
result the gateway cannot send in one 64 MiB message is
`document_analysis.too_large`, never cut.

| From | To | When |
| --- | --- | --- |
| queued | running | a worker takes it |
| running | succeeded, failed, canceled | the upstream answered, failed, or `Cancel` |
| queued | canceled | `Cancel`: it leaves the queue, its upload deleted |
| queued, running | lost | at boot only |
| lost | queued | `Submit`, while its upload is there |
| succeeded, failed, canceled | deleted | `Ack`, or the 15 min TTL |

Any other change is `ErrInvalidTransition`, logged. Every Redis key has a
TTL (`volatile-lru`); `queue_position` and `elapsed` are computed on read.
`Jobs.Watch{job_id, after}` streams `WatchResponse{cursor; oneof {Progress,
ExtractedText, google.rpc.Status, Transcript}}`: the current state first when `after`
is empty, otherwise the changes after the cursor (an opaque Redis stream
id), a `Progress` keepalive about every 30 s, then the outcome; a lost job
ends with `Aborted`. The transcript is tag 5 (E45-4).

**Restart.** `Run` moves every job a previous process left queued or
running to lost, and publishes it, before any worker starts. The sweeper
(at boot, then every 5 min) removes the files with neither a session nor
an unfinished job: a lost job keeps its upload until its session expires.
A single gateway process is assumed: the budget lock and the queues do not
span several instances.

**Client.** The desktop's job flow, shared by the long capabilities: the
file in 4 MiB chunks, resumed from the confirmed offset after a transport
failure (`Status`); `Submit` under a UUIDv7; `Watch` reconnected from the
last cursor with a backoff from 1 s to 30 s; at most 2 automatic
resubmissions on lost, `NotFound` or a checksum mismatch (a gone upload
means a new upload); `ResourceExhausted` fails at once with
`settings.provider_busy` (an indexing pass lists the document as not
indexed and tries it again at its next pass); 90 s with no message is
`settings.provider_unreachable`; the cap, 30 min per document and twice
the duration limit per recording, is `settings.provider_timeout` {id,
capability}; a cancelled caller sends `Cancel` on a fresh
5 s context; the result is acknowledged. Every call of the flow, the
`Watch` stream included, is keyed (E45-2's resolver).

### Index

The Qdrant index is reached through Kleia's own index API
(`ports.KnowledgeIndex`), never Qdrant's API passed through:
`index.proto`'s `Index` service (`SetModel`, `Model`, `Upsert`, `Search`,
`Forget`, `Sources`, `Check`), messages named `Index<Rpc>Request/Response`.
A filter's presence is kept (absent searches everything, a filter with no
clause matches nothing, ADR 0064); a zero time is an unset `Timestamp`,
times are UTC; a hit carries no vector. The gateway serves it on the
Qdrant adapter of [ADR 0083](0083-qdrant-over-grpc.md), which computes the
BM25 vectors; `KLEIA_TOOLKIT_QDRANT_URL` (empty: no index),
`KLEIA_TOOLKIT_QDRANT_API_KEY` and `KLEIA_TOOLKIT_QDRANT_COLLECTION` (the
base of the names, `kleia` by default, `[A-Za-z0-9_-]`, 64 characters at
most) configure it, and an invalid one stops the gateway.

- **One index per computer.** Each installation of Kleia keeps a random
  UUID in `<data>/installation-id` (never in the settings) and sends it in
  the metadata `kleia-installation` of every Index call. The gateway
  derives the collection: `<base>-<installation>` for `default`,
  `<base>-<identity>-<installation>` otherwise; no message lets a client
  name a collection, and one computer's content is not searchable from
  another. A call with no id, several, or one not a canonical lowercase
  UUID is `knowledge.store_rejected` and reaches nothing. The id separates
  computers, not users: it is not a credential (any key holder can name
  any installation); separating users stays the identity's job. The
  model is per collection, so per identity and computer.
- **Writes.** `Upsert` is a client stream: the source first and once (its
  chunk count and indexing time are the server's), then batches of chunks
  of at most 4 MiB in their order. The gateway gathers at most 64 MiB and
  writes once at the end of the stream: a broken or cancelled stream writes
  nothing, since unary batches would each replace the source. Anything else
  is `knowledge.store_rejected` (`InvalidArgument`).
- **Test.** `Check` is keyed and read-only: the adapter's `Check` on the
  caller's collection.
- **No index.** A gateway with no Qdrant upstream, or older than the index,
  answers `Unimplemented`; the desktop reads it as
  `knowledge.store_not_hosted` {id: `kleia_toolkit`}, on the test and as the
  reason a pass stopped, and never falls back to the local index. The
  gateway's key refused is `settings.provider_unauthorized`; Qdrant
  refusing the gateway's own key is `knowledge.store_unauthorized`
  (`PermissionDenied`). Every failure of an Index call is the store's
  (`ports.ErrKnowledgeStore*`), never the embedder's.
- **Consent.** The store kind `kleia_toolkit` keeps only its consent: it
  uses the toolkit's address, trust and key. When the toolkit leaves the
  machine, choosing it records the consent, and a new toolkit address
  withdraws it with the other capabilities' (`ports.ToolkitUsers` lists
  `vector_store`); without it, every call is
  `knowledge.store_consent_required` and nothing is sent. The settings
  reuse the store's own consent dialog for it: no consent component is
  shared across the toolkit's capabilities.
- **Orphans.** A collection whose computer is gone (data folder wiped,
  reinstalled) stays on the server until its operator deletes it.

### Data minimisation

An upload is deleted as soon as its upstream answered, whatever the answer;
one whose Submit is refused as busy is deleted then, one the client gives
up before its Submit is aborted (`Uploads.Abort`), one nobody completes
lives 1 h at most, and the sweeper removes any file left without a
session. A result stays in Redis until Kleia acknowledges it, 15 min at
most; Redis's append-only file may keep it on disk until its next rewrite
(compose: from 16 MB of growth). The logs carry the method, the code, the duration, the
ids, the sizes and the identity, never a text, a file name, a media type, a
key or a payload (a unit test reads them). Redis holds the extracted text
until it is collected: it is reachable on the compose network only, behind
a password. No encryption at rest in v1.

### Deployment

**One stack file, one Dokploy override** (E45-7). `compose.yaml` is the
only file that defines the services and pins their images. It builds the
gateway from `build/docker/Dockerfile.toolkit-gateway` (static, CGO-free,
distroless; image `kleia-toolkit-gateway:dev`, `pull_policy: build`) and
publishes it on `127.0.0.1:8765`; every other service (the upstreams,
Redis, Qdrant) is reached on the compose network only, with no port
published. On this computer the stack builds the gateway from Git.

**A published gateway image** (E45-8). The workflow
`.github/workflows/gateway-image.yml` runs after CI succeeded on a push to
`main` (its `ci-ok` job gates the run) and pushes the image of the commit
CI validated, for `linux/amd64` and `linux/arm64`, to the Docker Hub
repository named by the Actions variable `DOCKERHUB_REPOSITORY`, tagged
`sha-<12 characters>`, and `latest` when the commit is still the tip of
`main` (a re-run of an older CI run never moves `latest` back). The image
lands a few minutes after the merge: a server deploys once the workflow is
done, never on a push. The Dockerfile cross-compiles on the
build platform. A server never builds: `compose.dokploy.yaml` resets the
gateway's `build`, takes its image from `KLEIA_TOOLKIT_GATEWAY_IMAGE` (no
default) and pulls it on every deployment (`pull_policy: always`).

`compose.dokploy.yaml` holds only the server's delta and is deployed with
`-f compose.yaml -f compose.dokploy.yaml`:

- the gateway alone joins the external `dokploy-network`, with
  hand-written Traefik labels: the router `kleia-toolkit` on
  `Host(${KLEIA_TOOLKIT_DOMAIN})`, the `websecure` entry point, the
  `letsencrypt` resolver, and the service on port 8765 with
  `scheme=h2c`. No domain is added in Dokploy's Domains tab: its
  generated labels would forward HTTP/1.1. Redis, Qdrant and the
  upstreams never join that network;
- the key is required there (`${KLEIA_TOOLKIT_API_KEY:?}`).

**Secrets are never defaulted.** Every secret is `${VAR:?}`: a missing one
stops `docker compose` and names it. On loopback, `task toolkit:up`
generates `KLEIA_TOOLKIT_REDIS_PASSWORD` into `.env` once and the gateway
takes no key; on a server, the operator sets the domain, the key, the
Redis password and the gateway image in Dokploy's Environment tab.

**Qdrant is optional on loopback, always on a server.** The `qdrant`
profile stays on loopback, and `task toolkit:up` saves it into `.env`
(`COMPOSE_PROFILES=qdrant`, `KLEIA_TOOLKIT_QDRANT_URL=http://qdrant:6334`)
when it is named, so a later start, with or without Task, keeps it;
without it the gateway hosts no index (`knowledge.store_not_hosted`). The override
resets the profile (`profiles: !reset []`) and fixes the URL.

**The toolkit is no longer a provider** (supersedes ADR 0065's
`ToolkitSettings.Provider()`, which built `<url>/v1` with no key for the
OpenAI clients; 0065 itself is not edited). `Provider()` and the
`kleia_toolkit` branch of `ports.ResolveProvider` are removed: every call
site that meets the `kleia_toolkit` choice takes the toolkit's identity
(`BaseURL()`, `Trusted`, `APIKey`, `APIKeyFor`) and the gateway's client.
The transcription's consent is held for `Toolkit.BaseURL()`: a stored
`<url>/v1` no longer matches, and the consent is asked once again, failing
closed, with no migration.

## Consequences

- Caddy and `toolkit/Caddyfile` are gone; `GET /health` is
  `grpc.health.v1`. Since E45-4, the toolkit's transcription goes through
  the gateway's jobs too; between E45-1 and E45-4 it was unreachable
  from the desktop.
- The toolkit deploys on a Dokploy server from the same `compose.yaml`;
  an outdated gateway is redeployed from Dokploy.
- The gateway needs Redis and a volume for the uploads; it refuses to
  start without `KLEIA_TOOLKIT_REDIS_URL`.
- A second binary and a second composition root to build and ship.
- `buf`, `protoc-gen-go` and `protoc-gen-go-grpc` join `go.mod` as tools;
  the CI lint job fetches `main` for `buf breaking`.
- The toolkit becomes deployable off the user's computer with a key, and
  its contract is versioned.
- The fake toolkit of the scenarios is the real gateway on an in-memory
  gRPC listener over the existing fakes of its upstreams.

## Alternatives rejected

- **Keep Caddy and add a key in front of it**: no versioned contract, and
  long conversions still exceed a proxy's read timeout.
- **Connect / HTTP+JSON instead of gRPC**: the streams and binary payloads
  of jobs and uploads are what gRPC is made for, and Qdrant is already
  reached over gRPC (ADR 0083).
- **Pass Qdrant's API through the gateway**: a client could name any
  collection; Kleia's own index API keeps one index per computer.
- **Coexistence with the HTTP toolkit**: nothing is in production.
