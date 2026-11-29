# Kleia toolkit gateway over gRPC

Backlog: epics [E44 – Qdrant over gRPC](https://github.com/EasyCraft888/kleia/issues/540)
and [E45 – Toolkit gateway over gRPC](https://github.com/EasyCraft888/kleia/issues/542).
Each ticket carries its frozen framing in its thread; this page is the
summary. Where they differ, the ticket's framing wins.

## Context

The toolkit becomes a server in its own right: run on a Dokploy VPS behind a
public domain (Hostinger DNS → VPS IP, Traefik, no Cloudflare), protected by
an API key, and the only way in for every toolkit capability, the semantic
index included. Today the toolkit is a Caddy reverse proxy
(`toolkit/Caddyfile`) that routes four HTTP APIs and checks no credential
(ADR 0065). Qdrant isn't behind it.

Nothing is in production yet: no coexistence with the HTTP toolkit and no
config migration.

This contradicts accepted decisions: ADR 0065 rejected "a Kleia protocol in
front of the services" and "an API key", and CLAUDE.md says "`cmd/assistant`
is the only composition root". ADR 0083 "Toolkit gateway over gRPC"
supersedes those parts (and the relevant parts of 0067), citing 0004.
CLAUDE.md is updated.

## Decisions

- **A standalone gateway**, `cmd/toolkit-gateway`, built with grpc-go. It
  replaces Caddy from the first ticket. Choosing `kleia_toolkit` always means
  gRPC, loopback included.
- **gRPC end to end, Qdrant included.** The gateway reaches Qdrant over its
  native gRPC API (6334). It reads every upstream address and secret from the
  environment (`KLEIA_TOOLKIT_<UPSTREAM>_URL`, `_API_KEY`, `_COLLECTION`).
- **One Qdrant adapter, over gRPC.** `internal/adapters/qdrant` moves to the
  official Go gRPC client and is shared by the gateway and the desktop's
  direct `qdrant` store kind. The REST adapter is removed. No new
  `KnowledgeStore` field: the URL's port is the gRPC port, 6334 when absent.
- **Other direct connections stay as they are**: docling-serve (docling
  module) and OpenAI-compatible providers for transcription and embeddings
  keep their HTTP adapters.
- **Qdrant through Kleia's own index API** (`ports.KnowledgeIndex`), not
  Qdrant's API passed through.
- **Single user, multi-user-ready contract.** The auth interceptor resolves a
  stable identity, never derived from the key's value: `default` for the
  environment key and for no key.
- **One index per computer.** Each Kleia installation keeps a random UUIDv4
  in `<data>/installation-id` and sends it on Index calls. The gateway
  derives the collection: `<base>-<installation>` for `default`,
  `<base>-<identity>-<installation>` otherwise. No message lets the client
  name a collection.
- **Jobs for transcription and documents**, persisted in **Redis**
  (mandatory), behind ports. Embeddings and the index stay synchronous.
- **Chunked, resumable uploads**: every call stays well under Traefik v3's
  60 s `readTimeout`, so Traefik's config is never touched.
- **Audio as FLAC where the desktop decodes it** (lossless, ~55 MB/h instead
  of ~115 MB/h of 16 kHz WAV). A file speaches takes and that carries no
  picture still goes as it is. OpenAI-compatible providers keep WAV.
- **Hexagonal gateway core**, `internal/gateway`, added to depguard (a
  tightening). The desktop core and `internal/gateway` never import each
  other; both may import `internal/ports`.
- **Versioning**: `buf breaking` against `main` in `task lint`;
  `kleia.toolkit.v1` only grows; a break means `v2`. `Toolkit.Info` reports
  the API revision; an outdated gateway is `settings.toolkit_outdated`.
- **Data minimisation** on the VPS: uploads deleted once read, results
  deleted on ack (15 min at most), logs without content. No encryption at
  rest in v1.
- **Transport safety**: the key is never sent over `http://` except to
  loopback; the gateway refuses a key shorter than 32 characters.

## Design

### Architecture

- `internal/gateway` (core): uploads, job submission and watching,
  per-upstream queues, identity and installation, collection naming. It
  imports only the standard library, `internal/ports` and `internal/errcode`.
  Its own ports: `Identities`, `JobStore`, `JobEvents`, `Uploads`,
  `UploadFiles`, `Index` (`ports.KnowledgeIndex` plus `Check`).
- Upstreams, typed with ports interfaces in `gateway.Upstreams`:
  - `Embedder` (`ports.Embedder`, llama-server);
  - `Documents` and `Books` (`ports.TextExtractor`, docling-serve and
    pandoc-server). The core routes `ports.EPUBMediaType` to Books and
    everything else to Documents;
  - `Transcriber` (`ports.Transcriber`, the remotetranscriber on speaches,
    with no ffmpeg);
  - `Index func(collection string) (Index, error)` (the E44 Qdrant adapter).

  A nil upstream is `ErrNotConfigured`, which becomes `Unimplemented`.
- Adapters:
  - `internal/adapters/toolkitgrpc/server`: the inbound adapter, which only
    translates proto ↔ `internal/gateway`. It holds the auth interceptor
    (unary and stream, constant-time compare; health and `Info` exempt).
  - `internal/adapters/toolkitgrpc/wire`: proto ↔ ports conversions and the
    errcode ↔ status mapping, shared by both sides.
  - `internal/adapters/toolkitgrpc`: the desktop client.
  - `internal/adapters/redis`: `JobStore`, `JobEvents` (Streams), `Uploads`.
  - `internal/adapters/uploaddir`: `UploadFiles` on
    `KLEIA_TOOLKIT_UPLOAD_DIR`.

### Contract

`proto/kleia/toolkit/v1/`, one file per service, generated into
`pkg/toolkitpb` (committed). Codegen uses `buf` with `protoc-gen-go` and
`protoc-gen-go-grpc`, pinned as `go tool` directives. `task proto`
regenerates; `task lint` fails on drift and on `buf breaking`.

- `toolkit.proto`:
  - `Toolkit.Info` (no key) returns `{server_version, api_revision,
    capabilities[]}`, where capabilities lists the configured upstreams only;
  - `Toolkit.CheckKey` (keyed, empty, reaches no upstream).
- `grpc.health.v1` (no key).
- `embeddings.proto`: `Embed{model, purpose, texts[]}` and `Model` →
  `{id, dimensions}`. A model other than the served one is
  `provider_unsupported`.
- `uploads.proto`:
  - `Begin{size, sha256, purpose DOCUMENT|AUDIO}` returns `upload_id`;
  - `Append{upload_id, offset, chunk}` takes chunks of at most 8 MiB and is
    idempotent by offset;
  - `Status` returns the confirmed offset;
  - the sha256 is checked on the Append that completes the size.
- `documents.proto`: `Submit{job_id, upload_id, media_type}` and
  `ExtractedText`.
- `transcription.proto`: `Submit{job_id, upload_id, language, model,
  max_duration}` and `Transcript`.
- `jobs.proto`:
  - `Watch{job_id, after}` returns a stream of
    `WatchResponse{cursor; oneof {Progress, ExtractedText, Transcript,
    google.rpc.Status}}`. The cursor is opaque. The current state comes
    first, then a `Progress` keepalive about every 30 s;
  - `Cancel`, `Ack`.
- `index.proto`:
  - `SetModel`, `Model`, `Search`, `Forget`, `Sources` and `Check`;
  - `Upsert`, a client stream: the source first, then chunk batches of at
    most 4 MiB, written once at end of stream;
  - messages are named `Index<Rpc>Request/Response` and mirror
    `ports.KnowledgeIndex`. A filter's presence is kept: absent searches
    everything, empty matches nothing.

### Jobs and uploads

- The client generates `job_id`, a UUID. `Submit` with a known id returns the
  job, or requeues it if it is `lost`; a different upload is
  `AlreadyExists`.
- Uploads and jobs belong to the identity. Another identity gets `NotFound`.
- Limits:
  - documents: at most 100 MiB;
  - audio: `KLEIA_TOOLKIT_AUDIO_MAX_BYTES`, 256 MiB by default;
  - disk: `KLEIA_TOOLKIT_UPLOAD_BUDGET_BYTES`, the sum of the files' sizes,
    computed and never stored.
- Queues: one bounded in-process FIFO per upstream, set by
  `KLEIA_TOOLKIT_<UPSTREAM>_WORKERS`, `_QUEUE` and `_TIMEOUT`. A full queue or
  a spent budget gives `settings.provider_busy`.
- State machine:
  - queued → running → succeeded, failed or canceled;
  - queued → canceled;
  - queued or running → lost, at boot;
  - lost → queued, through Submit.
- The upload is deleted as soon as the upstream call returns, and a sweeper
  removes orphans. A result is deleted on `Ack`, with a 15 min TTL as a
  fallback.
- The job record keeps the wire sentinel name next to the error code, so
  bare sentinels survive.
- Desktop client:
  - it uploads in 4 MiB chunks and resumes from the confirmed offset;
  - it reconnects `Watch` with the last cursor;
  - 90 s with no message means the toolkit is unreachable;
  - at most 2 automatic resubmissions;
  - `Cancel` when its context is cancelled;
  - overall cap: 30 min per document, and 2 × `max_audio_minutes` per
    recording. Reaching it gives `settings.provider_timeout`.

### Redis

- Mandatory: the gateway refuses to start without `KLEIA_TOOLKIT_REDIS_URL`.
- AOF on a volume (`appendfsync everysec`) with automatic rewrite.
- `maxmemory` with policy `volatile-lru`; every job key has a TTL.
- `requirepass` (`KLEIA_TOOLKIT_REDIS_PASSWORD`, never defaulted), reachable
  only on the compose network.

### Errors

- **How errors cross the wire.** The gateway turns a coded error into a gRPC
  status plus an `ErrorInfo` (`Reason` = the errcode, `Metadata` = its params
  and the sentinel's registry name). The client rebuilds the same coded error
  and port sentinel, so `errors.Is` callers and the UI mappings stay
  unchanged.
- **The gateway key:** refused → `settings.provider_unauthorized {id:
  kleia_toolkit}`. An upstream refusing the gateway's own credential is
  `PermissionDenied` and keeps its sentinel.
- **New codes:**
  - `settings.insecure_transport {id}`
  - `settings.provider_busy {id}`
  - `settings.provider_timeout {id}`
  - `settings.toolkit_outdated {id, required, found}`
  - `knowledge.store_not_hosted {id}`
  - `knowledge.store_consent_required {id}`

### Transport

- The gateway serves plaintext h2c on `:8765`; TLS ends at Traefik (label
  `traefik.http.services.<name>.loadbalancer.server.scheme=h2c`).
- Message sizes: up to 9 MiB received and 64 MiB sent. A result above 64 MiB
  is refused as too large.
- The desktop dials with TLS for `https://` (system roots), without it for
  `http://`. The default stays `http://127.0.0.1:8765`.
- **Key rules:**
  - The key is sent over `http://` only to `127.0.0.1`, `::1` or
    `localhost`. Otherwise both the save and the call are refused with
    `settings.insecure_transport`; `Trusted` grants no exception.
  - Without a key, `http://` is allowed anywhere.
  - The gateway refuses to start when `KLEIA_TOOLKIT_API_KEY` is set and
    shorter than 32 characters.

### Desktop client

`internal/adapters/toolkitgrpc` keeps one `*grpc.ClientConn` per (URL,
SHA-256 of the key). It reads the key at each keyed call, through one
resolver that checks the binding and the transport. Before its first
capability call on a connection, it checks `Toolkit.Info`: only a passing
revision is cached, and an outdated gateway is reported without being
called. It provides:

- `Embedder(t, model, dims)` and `ProbeEmbeddings`;
- `DocumentModule(t)`, a `docrouter.Module` with ID `kleia_toolkit` (PDF,
  image, Office, EPUB) and `Remote = LeavesMachine()`;
- `TranscriptionSender(t, model)`, a `remotetranscriber.Sender`;
- the index client (`ports.KnowledgeIndex`) and `CheckIndex`;
- `Health`, `Info` and `CheckKey`.

`pandoc.Protected` (DRM) runs on the desktop before an EPUB is uploaded, and
again on the gateway.

### Transcription

`remotetranscriber` keeps the preparation: sniffing, the ffmpeg measure and
decode, the as-is choice, chunks, and the max-duration check. It hands
`[]Piece` to an injected `Sender`:

- the built-in HTTP sender, for OpenAI-compatible providers;
- the gRPC sender from `toolkitgrpc` for `kleia_toolkit`, which sends one
  whole piece.

On the gateway, the file goes whole to speaches, and `max_duration` is
enforced on its answer.

### Settings

- `ports.ToolkitSettings` gains `APIKey SecretRef` (`provider/kleia_toolkit`)
  and `APIKeyFor`.
  - The key is bound to the `BaseURL()` it was typed for, loopback included.
  - `ports.SameHost` is shared with `KnowledgeStore.KeyFits`.
  - The key is saved together with the address. Saving a new address deletes
    it, unless a new key is typed in the same save.
- **The toolkit section:** a key field (saved / clear) and one health state:
  unreachable, unauthorized, outdated or ready.
- **`KnowledgeStore` kind `kleia_toolkit`:**
  - no URL, collection or key of its own;
  - it uses the toolkit's address, trust and key;
  - it uses the toolkit's shared consent, recorded per capability;
  - `ports.ToolkitUsers` gains `CapabilityVectorStore`, so a new toolkit
    address withdraws that consent too.
- **Leaving the `/v1` addressing:** `ToolkitSettings.Provider()` and its
  `/v1` base URL are removed. The toolkit's transcription consent is held for
  `BaseURL()`, so it is asked once more.

### Logging

Logs carry ids, sizes, durations, error codes and identity, never a file
name, text, search query, payload, installation id or collection name. A unit
test with a capturing logger checks it.

## Deployment

- **The stack file.** `compose.yaml` is the only file that defines services
  and pins.
  - The gateway is built from `build/docker/Dockerfile.toolkit-gateway`
    (`pull_policy: build`) and published on `127.0.0.1:8765`.
  - Redis and the uploads volume are always there.
  - Qdrant stays an optional profile with no published port.
  - Secrets are never defaulted.
- **On a server.** `compose.dokploy.yaml` is an override:
  - only the gateway joins `dokploy-network`, with hand-written Traefik
    labels (Host rule, TLS, `scheme=h2c`);
  - `KLEIA_TOOLKIT_API_KEY` is required;
  - Qdrant is always on.
  - The domain is not added in Dokploy's Domains UI.
- **`task toolkit:up`:**
  - it writes a random `KLEIA_TOOLKIT_REDIS_PASSWORD` into `.env` once;
  - it sets `KLEIA_TOOLKIT_QDRANT_URL` when `PROFILES` contains `qdrant`;
  - there is no API key on loopback.

## Tests (ADR 0007)

- **Acceptance doubles**, all in-process:
  - the real gateway server over `bufconn`;
  - Redis as `miniredis`;
  - uploads in `t.TempDir()`;
  - upstreams on the existing fakes (`doclingFake`, `fakeBookToolkit`,
    `providerServer`, the transcription `answerQueue`) and E44's Qdrant gRPC
    fake;
  - an old gateway simulated by a fake `Toolkit` server.
- **Scenarios per ticket**, tagged `@E44-1` and `@E45-1`…`@E45-7`, are listed
  in each framing.
- `features/toolkit/stack.feature` (`@network`) goes through the desktop
  client against the real stack, on loopback (`PROFILES=qdrant`) or on the
  VPS (`KLEIA_TOOLKIT_URL`, `KLEIA_TOOLKIT_API_KEY`). It does not run in CI.
- **Unit tests:**
  - the interceptor;
  - the key length;
  - the status ↔ errcode round trip;
  - the proto ↔ ports conversions (filters especially);
  - the upload offsets;
  - the collection naming;
  - logs without content.

  A shared conformance table for the Redis ports runs on `miniredis`.
- **Coverage:** `internal/gateway` and the server count toward the 85% gate;
  `cmd/` and `*.pb.go` don't.

## Docs

- **`docs/user/toolkit.md` and its `fr/` translation, one page:**
  - "On this computer";
  - "On a server (Dokploy)", in numbered steps;
  - "Update the toolkit";
  - a shared Privacy section with both cases: retention, data in clear on the
    server, one index per computer, and consent unless the toolkit is
    trusted.
- **`docs/user/configuration.md` and its `fr/` translation:**
  - the toolkit key and states;
  - the `kleia_toolkit` store kind;
  - the Qdrant gRPC port, with the HTTP/1.1-proxy caveat.
- **`docs/guide/architecture.md`:** the gateway core, jobs, uploads, the
  installation id, the topology.
- **ADR 0083**, with its README row and sidebar entry.

## Backlog

**[E44](https://github.com/EasyCraft888/kleia/issues/540) – Qdrant over gRPC** (one PR, first)

1. [#541](https://github.com/EasyCraft888/kleia/issues/541) E44-1 Qdrant
   adapter over gRPC.

**[E45](https://github.com/EasyCraft888/kleia/issues/542) – Toolkit gateway over gRPC**
(one branch, one PR, one commit per ticket)

1. [#543](https://github.com/EasyCraft888/kleia/issues/543) E45-1 Embeddings
   through the gateway (walking skeleton): ADR, minimal proto, buf,
   `cmd/toolkit-gateway`, `internal/gateway`, client, compose without Caddy.
2. [#544](https://github.com/EasyCraft888/kleia/issues/544) E45-2 Toolkit API
   key end to end.
3. [#545](https://github.com/EasyCraft888/kleia/issues/545) E45-3 Documents
   through uploads and jobs (Redis, uploads, jobs).
4. [#546](https://github.com/EasyCraft888/kleia/issues/546) E45-4
   Transcription through jobs.
5. [#547](https://github.com/EasyCraft888/kleia/issues/547) E45-5 Index
   through the gateway (one index per computer). Depends on E44-1.
6. [#548](https://github.com/EasyCraft888/kleia/issues/548) E45-6 Outdated
   gateway detection. Depends on E45-2.
7. [#549](https://github.com/EasyCraft888/kleia/issues/549) E45-7 Compose,
   Dokploy and user docs, plus the removal of `Provider()`.

I'll ask whether to work on `main` or on a branch before the first commit.

## Verification

- `task check` is green: lint (drift and `buf breaking` included), Go tests
  with `-race`, frontend tests, build, coverage at 85% and 70%.
- `go test ./internal/acceptance/ -godog.tags=@<ticket>` for each ticket.
- Real stack: `PROFILES=qdrant task toolkit:up`, with
  `KLEIA_TOOLKIT_API_KEY=$(openssl rand -hex 32)` exported, then:
  - `grpcurl -plaintext 127.0.0.1:8765 grpc.health.v1.Health/Check` answers
    SERVING without a key, and `Toolkit/Info` answers without a key;
  - `Embeddings/Embed` without a key returns Unauthenticated; with
    `-H 'authorization: Bearer <key>'` it returns a 768-dimension vector;
  - `go test ./internal/acceptance/ -godog.tags=@E45-7` passes.
- On the Dokploy VPS, over `https://`:
  - a one-hour recording transcribes;
  - a PDF and an EPUB convert;
  - indexing and search work with the "Kleia toolkit" store;
  - a gateway restart during a job ends in a result.

  The durations are measured to set the queue defaults. The raw table goes
  in the epic's PR, and a sizing line goes in the docs.
- With the key unset on the server and empty in Kleia, loopback works.
- Direct connections still work: the docling module with its own URL, the
  `qdrant` kind over gRPC, an OpenAI-compatible transcription provider.

## Assumptions to check

- speaches accepts a whole FLAC file.
- Dokploy's Traefik forwards gRPC with the `scheme=h2c` label, has the
  `websecure` entrypoint and the `letsencrypt` resolver, and runs a compose
  with an override.
- The official Qdrant Go client covers what the current adapter needs
  (prefetch, RRF fusion, sparse vectors with `idf`, payload indexes) and
  exports its server interfaces for the test fake.
- The VPS has no GPU: real durations are unknown until measured.

## Risks

- Slow CPU inference saturates the queues even with jobs (measured in
  E45-7).
- Epic E45 is a large PR (7 tickets).
- A `lost` job whose upload was already consumed needs a full re-upload.
- Several gateway instances are not covered (in-process queues and budget
  lock).
- The installation id separates computers, not users: it is not a
  credential.
- Orphaned collections (reinstalled computer) stay on the server until the
  operator deletes them.

## Out of scope

- Real multi-user (key store, revocation, per-identity quotas).
- Encryption at rest.
- Percent progress, a queued/converting display, live transcription
  segments.
- Resuming jobs after a desktop restart.
- A published gateway image (GHCR, release pipeline, signing).
- Search in a single RPC (embedding computed in the gateway).
- Cloudflare.
- Detecting the old Caddy stack, any config migration.
