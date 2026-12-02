# 0014 – Local semantic search: sqlite-vec, an Embedder port and an embedded llama-server

- Status: accepted; superseded in part by [0086](0086-refocus.md)
  (the embedded llama-server)
- Date: 2026-11-22

## Context

Epic E16 lets the assistant search the user's files by meaning, not only by
keyword. Two pieces are needed: a store for text chunks and their vectors,
and a model that computes the vectors (an embedder).

One rule frames the choice: **embedding must always be possible 100%
locally**, with no LLM provider and nothing the user installs or starts
themselves. A provider stays possible, as the user's choice, never as a
requirement. Kleia ships on six targets (darwin, linux and windows × amd64
and arm64).

What we already have:

- `modernc.org/sqlite` v1.62.0, pure Go, ships `modernc.org/sqlite/vec`:
  sqlite-vec v0.1.9 transpiled to Go, for all our targets. One blank import
  gives every connection the `vec0` virtual table and its distance
  functions.
- FTS5, already used for the conversation search
  (`internal/adapters/sqlite/search.go`).

A storage test on 100,000 random 768-dimension vectors (Apple M4 Pro):
exhaustive `vec0` search takes ~140 ms in float32 and ~107 ms in int8, with
a 0.98 recall@10 for int8 and a file four times smaller. sqlite-vec 0.1.x
has no approximate index; for one person's corpus (10⁴ to a few 10⁵
chunks) exhaustive search is fast enough for a tool call.

Engines considered for local embedding: `llama-server` (llama.cpp, MIT,
official CPU builds for our six targets, OpenAI-compatible
`/v1/embeddings`), llama.cpp in-process through purego (yzma: unstable C
API, two targets missing), ONNX Runtime (three pieces to assemble, no
Windows tokenizer build), Transformers.js in the webview (embedding would
depend on an open window and user data would go through the frontend),
text-embeddings-inference (no Windows build), Rust libraries (no published
binary) and pure-Go transformers (young projects, small models only).

## Decision

**Store.** `ports.KnowledgeIndex` is implemented by `internal/adapters/sqlite`
in a **separate file, `knowledge.db`**, with its own versioned migrations.
It is derived data: deleting it, or rebuilding it after a change of model,
never touches the conversations or the journal. Vectors live in a sqlite-vec
`vec0` table in **int8**, text in an FTS5 table with the tokenizer of the
conversation search. A search merges the vector top-k and the BM25 top-k
with **Reciprocal Rank Fusion**, in Go. Each chunk records the model and
the dimensions it was embedded with.

**Port.** `ports.Embedder` embeds a batch of texts for a purpose (query or
document) and names its model and dimensions. Vectors of two models are
never compared: changing the embedder means a full reindex, announced
before it is confirmed.

**Default embedder: an embedded, on-demand `llama-server`.**

- The build fetches a pinned llama.cpp release (build `b12620`) for the
  target, checks its SHA-256, keeps `llama-server` and the shared libraries
  it loads, and embeds them in the Kleia executable (`go:embed`, one archive
  per GOOS/GOARCH chosen by build constraints). A build without the archive
  (a developer's `go build`) still compiles; the local embedder then reports
  the runtime as missing.
- On first use, Kleia extracts it into its data folder (a protected zone)
  and checks the checksum of every file before each start.
- The server starts on the first embedding request, is ready once `/health`
  answers, and stops after an idle delay (one minute by default,
  configurable). It listens on `127.0.0.1`, on a free port, behind a random
  API key generated at each start, and runs with `--offline`.
- A crash is restarted on the next request. No orphan survives Kleia: on
  Windows the server runs in a job object killed with Kleia; elsewhere a
  small supervisor (Kleia's own executable, re-run in a dedicated mode)
  kills it as soon as Kleia's process is gone, crash included.

**Model.** `granite-embedding-311m-multilingual-r2` (IBM, Apache-2.0, French
among its 52 reinforced languages, no prefix to add, 768 dimensions),
quantised to Q8_0 in GGUF. It is **downloaded on first use** from a pinned
Hugging Face revision and verified by SHA-256: Hugging Face is only a file
host here, not an LLM provider, and the server then runs `--offline`. The
download resumes after an interruption and a partial or corrupted file is
never used. Mirroring the file on our own releases is left to E12
(Distribution).

**Optional provider.** An OpenAI-compatible `/v1/embeddings` provider from
the catalog (OpenAI, OpenRouter, LM Studio, Ollama), its key in
`ports.Secrets`. `llama-server` speaks the same protocol, so both embedders
share one HTTP client. Choosing a remote provider warns that the indexed
content leaves the machine.

**Security.** Only the sources the user picks are indexed, each path checked
by `fsguard`. `knowledge.search` is a Command built by the core like any
tool ([ADR 0005](0005-command-model.md)): read-only, and its output is
untrusted, so a result taints the conversation. Removing a source deletes its
chunks and vectors.

## Consequences

- Semantic search works with no configuration and no network after the
  first model download, on every target.
- The executable grows by the size of the embedded runtime (about 15 to
  25 MB per target, compressed).
- A second process runs while embeddings are needed: its lifecycle
  (on-demand start, idle stop, restart, no orphan) is code we own and test
  with a fake server executable.
- The extracted runtime is not signed by us. The official macOS build carries
  an ad-hoc signature, enough to start a file Kleia wrote itself (no
  quarantine attribute). Whether Windows SmartScreen or antivirus software
  flag it is checked by E16-9; signing it in CI is E12's job if they do.
- Exhaustive vector search is linear: at a million chunks it would take
  seconds, and we would then filter by source or pre-select in binary.
- Notes, emails and memory join the index once their modules exist.
- Changing the embedder or its model rebuilds the whole index.
