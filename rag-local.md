# Local RAG for Kleia, in the spirit of SQLite

Goal: semantic search over the user's data (notes, emails, files, memory), in a local file, usable 100% without an LLM provider and without anything the user has to install or start themselves.

## What we know

- We use `modernc.org/sqlite` v1.62.0, the pure-Go build of SQLite.
- This version contains the `modernc.org/sqlite/vec` package. It embeds **sqlite-vec v0.1.9**, compiled to Go like the rest. Checked in the module cache: it exists for darwin arm64/amd64, linux and windows, so for our three desktop targets.
- It is enabled with a single line:

  ```go
  import (
      _ "modernc.org/sqlite"
      _ "modernc.org/sqlite/vec"
  )
  ```

  Every connection then has the `vec0` virtual table and the distance functions.
- We already have FTS5 for full-text search (`internal/adapters/sqlite/search.go`). So both halves of a hybrid search sit in the same place.

## 1. Storage: sqlite-vec in the existing SQLite adapter

```sql
CREATE TABLE chunks (
    id          INTEGER PRIMARY KEY,
    source_kind TEXT,     -- note, email, file, memory...
    source_ref  TEXT,     -- identifier of the source
    text        TEXT,
    model       TEXT,     -- embedding model used
    created_at  INTEGER
);
CREATE VIRTUAL TABLE chunks_fts USING fts5(text, content='chunks', content_rowid='id');
CREATE VIRTUAL TABLE chunks_vec USING vec0(embedding float[768]);  -- rowid = chunks.id ; 768 = native size of Granite, reducible to 384
```

- **Hybrid search** in three steps: vector top-k (`chunks_vec`), BM25 top-k (`chunks_fts`), then an RRF (Reciprocal Rank Fusion) merge done in Go. No new dependency and no extra binary.
- sqlite-vec 0.1.x does an **exhaustive search**, with no approximate index. For one person's corpus (in the order of 10⁴ to a few 10⁵ chunks) it stays fast, especially when quantizing to int8 or binary. We will only move to something else if we measure a real problem.
- **Separate file** `knowledge.db`. It is derived data that can be rebuilt: it can be deleted or reindexed when the model changes, without touching the conversations or the journal.

## 2. Embeddings: this is where "local" is decided

SQLite stores the vectors, but a model is needed to compute them. **Rule: embedding must always be possible 100% locally**, without LM Studio, OpenRouter or any cloud service. A provider stays possible, but it is the user's choice, never a necessity. For the local mode, Kleia ships and drives the engine and the model itself, on darwin, linux and windows, in amd64 and arm64. The engine does not have to be in Go: cross-compilation already uses `CGO_ENABLED=1` (`build/docker/Dockerfile.cross`).

We add an `Embedder` port in `internal/ports`, with two adapters:

- **The local engine shipped with Kleia.** This is the default, and it must always be enough: Kleia works 100% locally without configuring anything.
- **A provider compatible with `/v1/embeddings`**, chosen by the user (LM Studio, OpenRouter, other). `llama-server` speaks the same protocol, so both adapters share the same HTTP client.

Two consequences of letting the user choose:

- Changing the embedder forces a full reindex, since the vectors of two models cannot be compared. The interface must say so before the user confirms.
- With a remote provider, the content of the indexed files leaves the machine. The interface must say it clearly at the time of the choice.

### The local engine: llama.cpp's `llama-server`, started by Kleia

Kleia starts `llama-server --embeddings` as a child process, talks to it locally, and stops it. The user sees nothing.

**The binary is embedded in ours.** At build time, the target's `llama-server` is included in Kleia's executable (`go:embed`, one file per target chosen by a build constraint). On first need, Kleia writes it to its data folder, checks its SHA-256 and starts it. So there is no second binary to sign in the build chain.

**The process only runs when it is needed.** Kleia starts it on the first embedding request and stops it afterwards. It is better to stop it after a short idle delay (for example one minute) than after every call: an indexing run chains thousands of calls, and several searches in a row would otherwise pay for loading the model each time. The cold start time has not been measured; it will set the right delay.

- **MIT license**, the reference project for local inference (v1.0.0 of November 13, 2026).
- **Official CPU binaries exist for our six targets**, from 13 to 25 MB each (build `b12359`): macOS arm64 and x64, Windows x64 and arm64, Linux x64 and arm64. Vulkan variants exist for Windows and Linux.
- **Nothing is exposed to the network**: `--host` accepts a UNIX socket path (`.sock`), and `--api-key` protects access. `--offline` forbids any download by the server.
- **Almost every embedding model** exists in GGUF, so changing the model does not change the engine.
- The adapter talks to `/v1/embeddings`; pooling and normalization are set with `--pooling` and `--embd-normalize`.

What it costs, and what remains to be checked:

- A process to drive: on-demand start, stop after idle, restart if it dies, no orphan process if Kleia crashes.
- **The extracted binary is not signed by us, and this is the riskiest point.** On macOS arm64, an executable must carry at least an ad hoc signature to start; we must check that the official binary has one. On Windows, an unsigned `.exe` written then launched by an application looks like what antivirus software and SmartScreen watch for. If the trial shows a block, there are two ways out: sign this binary anyway with our certificate (a CI step), or link llama.cpp into our own executable.
- Also unchecked: whether `llama-server` needs shared libraries next to it. If so, several files must be embedded and extracted.
- The binaries are published on the nightly builds (`bNNNNN`), not on the `v1.0.0` release. We must pin a build, re-host it and verify its SHA-256.
- Unchecked: the UNIX socket on Windows (otherwise `127.0.0.1` with `--api-key`), Metal usage by the macOS arm64 binary, and the exact content of the archives.

### The other engines we looked at

| Engine | Verdict | Reason |
|---|---|---|
| [yzma](https://github.com/hybridgroup/yzma): llama.cpp in the process, through purego | Later, maybe | Same engine without a child process. But llama.cpp's C API changes often (v1.0.0 removes 35 functions), and yzma lists neither macOS x64 nor Windows arm64 |
| ONNX Runtime, through [onnxruntime_go](https://github.com/yalue/onnxruntime_go) (MIT, CGO) or [hugot](https://github.com/knights-analytics/hugot) | Dropped for now | Probably the fastest on CPU for an encoder. But three pieces must be assembled: the shared library (tied to a precise version), the binding, and a tokenizer. [daulet/tokenizers](https://github.com/daulet/tokenizers) has no prebuilt library for Windows, and hugot is only tested on linux/amd64. ONNX Runtime's platform list could not be verified |
| [Transformers.js](https://github.com/huggingface/transformers.js) in the webview (Apache-2.0, v4.3.2) | Dropped | WASM works everywhere, but embedding would depend on an open window, and the user's data would go through the frontend instead of the security core |
| [text-embeddings-inference](https://github.com/huggingface/text-embeddings-inference) (Hugging Face) | Dropped | No Windows binary |
| fastembed-rs, candle | Dropped | These are Rust libraries with no published binary: we would have to write and build our own executable for six targets |

### The model

The scores come from the model cards. They cannot be compared with each other: they are not the same benchmarks.

| Model | License | Size | Dimensions | Max input | Reported score | Note |
|---|---|---|---|---|---|---|
| [granite-embedding-311m-multilingual-r2](https://huggingface.co/ibm-granite/granite-embedding-311m-multilingual-r2) (IBM) | Apache-2.0 | 311 M | 768, reducible to 512, 384, 256, 128 | 32,768 tokens | 65.2 (MTEB multilingual retrieval) | French is among the 52 enhanced languages. No prefix to add. No official GGUF: we have to do the conversion ourselves |
| [harrier-oss-v1-270m](https://huggingface.co/microsoft/harrier-oss-v1-270m) (Microsoft) | MIT | 270 M | 640 | 32,768 tokens | 66.5 (MTEB v2 multilingual) | French listed. The query must carry an instruction. Community GGUF only |
| [Qwen3-Embedding-0.6B](https://huggingface.co/Qwen/Qwen3-Embedding-0.6B) | Apache-2.0 | 600 M | up to 1024, reducible | 32,000 tokens | 64.33 (MTEB multilingual) | Twice as heavy |
| [embeddinggemma-300m](https://huggingface.co/google/embeddinggemma-300m) (Google) | Gemma terms | 300 M | 768, reducible | 2,048 tokens | 61.15 (MTEB v2 multilingual) | **Dropped**: access depends on accepting Google's terms, so redistribution is complicated |
| [bge-m3](https://huggingface.co/BAAI/bge-m3) | MIT | not stated | 1024 | 8,192 tokens | no figure on the card | No prefix. Heavier |
| multilingual-e5-small | MIT | small | 384 | 512 tokens | not verified | The previous choice: light, but from an earlier generation |

**Choice: `granite-embedding-311m-multilingual-r2` first, `harrier-oss-v1-270m` as the challenger.**

- Granite has the simplest license for a product, lists French, has no prefix to handle, and its vectors can be reduced from 768 to 384 without changing the model.
- Harrier reports a slightly better score, but on another benchmark. Only a trial on our own FR/EN corpus can tell them apart.
- For small machines, IBM publishes a 97 M version with 384 dimensions (60.3 on the same benchmark).
- To check first: that Granite's GGUF conversion runs well in `llama-server` (the model card says so, it is not tested).

Two "int8" exist and are independent: the one of the model weights (GGUF quantization) and the one of the vectors stored in `vec0` (appendix).

### Pure-Go options (fallback)

If we ever want to do without the child process and any native library. These options only run small models such as `multilingual-e5-small`.

| Library | Principle | Pros | Cons |
|---|---|---|---|
| [rembed](https://github.com/rostamlabs/rembed) (Apache-2.0) | Pure-Go transformer, reads safetensors | Outputs validated against PyTorch/ONNX for `multilingual-e5-small`, `paraphrase-multilingual-MiniLM` and `embeddinggemma-300m`. Pure-Go tokenizers (WordPiece, SentencePiece, BPE). Loads a local folder. Claims ONNX Runtime speed on amd64 (AVX2) | Young project: 12 stars, a single author, v0.3.0. Nothing is said about arm64, darwin or windows |
| [hugot](https://github.com/knights-analytics/hugot), Go backend (Apache-2.0) | Runs an ONNX with GoMLX | Maintained project: 665 stars, v0.8.6 of November 11, 2026. Loads a local folder, download can be disabled (`NODOWNLOAD`) | The Go backend is announced for small models and small batches. No multilingual model is cited as tested. Only tested on linux/amd64 |
| [go-potion](https://github.com/trengrj/go-potion) (MIT) | Static embeddings (model2vec): an average of token vectors, no transformer | Very fast (tens of thousands of vectors per second on one core). NEON and AVX2 assembly, plus a Go fallback | Lower quality than a transformer. The multilingual model weighs 531 MB. No documented loading from a local folder |

Also dropped: [go-sentex](https://github.com/edgetools/go-sentex) (a single model, English).

Among them, rembed is the most credible: it is the only one to have validated multilingual models.

### Delivering the model

The `llama-server` binary (13 to 25 MB compressed) is embedded in Kleia's executable. The model weighs a few hundred MB; there are two ways to deliver it, to be decided:

- **Downloaded on first use from Hugging Face**, by Kleia itself: pinned revision, SHA-256 checked, then `llama-server` runs with `--offline`. Hugging Face is only a file host here, not an LLM provider, and the file can also be mirrored on our releases. The installer stays light, but the network is needed once.
- **In the installer**: search works offline from the first launch, but the installer grows by as much.

For Granite there is no official GGUF: in both cases, we are the ones who publish the converted file.

The `model` and the dimensions must be recorded with each chunk. Changing the model forces a full reindex.

## 3. Place in the hexagon

- `ports.Embedder` and `ports.KnowledgeIndex` (index / search / forget a source), implemented by `internal/adapters/sqlite`.
- A `knowledge` module that exposes the `knowledge.search` tool. It goes through the security core like every tool (policy → Command → journal, ADR 0005).
- File ingestion goes through `fsguard`: only the allowed folders are indexed.
- **The user chooses in the interface what is indexed**: a settings page where they add and remove files and folders, see the indexing progress, and choose the embedder (local or provider). Nothing is indexed without this choice. Removing an item erases its chunks from the index (see the right to be forgotten). This page follows the usual rules: texts in the `en` and `fr` locale files, and the user guide page updated.
- Indexing runs as a background task and resumes where it stopped: computing the embeddings is the slow step.
- `memory.search` (the `internal/modules/memory` module, still empty) can use the same index.

## 4. Three security points not to miss

- **A remote provider receives the indexed content.** The local mode is the default. Switching to a provider requires an explicit choice by the user, with a clear warning.
- **Retrieved content is not trustworthy.** Emails and web pages are a prompt injection vector. This content must trigger the design brief's **taint banner**, like a tool output.
- **Right to be forgotten.** Erasing a source (a deleted email, a folder removed from the allowed list) must also erase its chunks in the index.

## 5. Next steps

1. **Embedding engine trial**: convert Granite to GGUF, serve it with `llama-server --embeddings` started by a small Go program, first on macOS arm64 then on the five other targets. The binary is embedded, extracted then started, as in the product: this is where we see whether macOS, SmartScreen or an antivirus blocks it. Measure the cold start time (it sets the idle-stop delay), the indexing throughput (chunks per second, hence the time for 100k chunks), the memory, and the gap with the Python reference vectors. Check along the way the UNIX socket on Windows and Metal usage.
2. **Quality trial**: compare Granite and Harrier on a small FR/EN corpus of our own (questions and expected passages), at 768 then 384 dimensions.
3. **Storage trial, second pass**: the trial on random vectors is done (see the appendix). Replay it with real embeddings, binary variant included.
4. **ADR**: sqlite-vec with modernc, `Embedder` port with `llama-server` embedded and started on demand by default, `/v1/embeddings`-compatible provider as an option, separate index file. Add a row in `docs/adr/README.md` and an entry in the `docs/.vitepress/config.mts` sidebar.
5. **RAG epic** in the backlog ("Kleia – Backlog V0"), split into tickets: embeddings port and adapter, embedding and lifecycle of `llama-server`, provider adapter, model delivery, settings page (choice of files and embedder), hybrid SQLite index, ingestion (notes, emails, files), `knowledge.search` tool, erasing sources.

## Appendix: performance trial (2026-11-21)

Machine: Apple M4 Pro, Go 1.27.4, `modernc.org/sqlite` v1.62.0 + `modernc.org/sqlite/vec` (sqlite-vec 0.1.9). 100,000 **random** unit vectors, 20 top-10 queries, recall measured against an exact search.

| Variant | Dim | Insert | File | Query (avg.) | Recall@10 |
|---|---|---|---|---|---|
| vec0 float32 cosine | 768 | 9.4 s | 311 MB | 141 ms | 1.00 |
| vec0 int8 | 768 | 2.4 s | 79 MB | 107 ms | 0.98 |
| vec0 bit (binary) | 768 | 1.0 s | 12 MB | 3.9 ms | 0.06* |
| vec0 float32 cosine | 1024 | 18.2 s | 414 MB | 190 ms | 1.00 |
| vec0 int8 | 1024 | 2.0 s | 105 MB | 127 ms | 0.96 |
| vec0 bit (binary) | 1024 | 1.1 s | 15 MB | 6.3 ms | 0.07* |
| bit + float32 rerank, 500 candidates | 768 | 3.0 s | 423 MB | 115 ms | 0.48* |
| Pure Go in memory (reference, full sort) | 768 | — | — | 112 ms | 1.00 |

The plan keeps 768 dimensions (Granite), so the 768 rows apply directly. Reducing to 384 was not measured; since the cost is linear, we expect about half the time and size.

\* Random vectors are the worst case for binary quantization. Real embeddings have structure and give a much better recall. We must measure with real embeddings before concluding on binary.

**Reading:**
- **100k vectors: about 100 to 190 ms per exhaustive search.** This is acceptable for a tool call, when the LLM takes several seconds to answer, but too slow for a search on every keystroke.
- **The cost is linear.** At 1M chunks, we would go to 1 to 2 s. We would then have to reduce the number of vectors scanned: filter by source type before the search (partition keys / metadata columns of vec0), or do a first pass in binary then rerank.
- **int8 is the right default**: a file 4 times smaller, a bit faster, and a recall of 0.96 to 0.98. The speed gain stays modest because the C transpiled by modernc has no SIMD: it runs at about the speed of a Go loop.
- **Insertion is not the bottleneck.** Computing 100k embeddings with the local engine, on CPU, will take minutes, even hours. Indexing must run as a background task and be able to resume where it stopped.
- **Reranking through an SQL join is expensive**: it reads one blob per candidate. If we adopt binary, it will be better to rerank in Go, from vectors kept in memory.

Next useful measurement: redo the binary test with real embeddings (the model shipped with Kleia) on a real corpus.

## Sources

- [modernc.org/sqlite/vec (pkg.go.dev)](https://pkg.go.dev/modernc.org/sqlite@v1.59.0/vec)
- [modernc.org/sqlite Now Supports sqlite-vec (Gorse)](https://gorse.io/posts/sqlite-vec)
- [viant/sqlite-vec](https://pkg.go.dev/github.com/viant/sqlite-vec@v0.1.1)
- [go-again/sqlite](https://github.com/go-again/sqlite)
- [sqlite-vec (asg017)](https://github.com/asg017/sqlite-vec)
- [llama.cpp](https://github.com/ggml-org/llama.cpp) and [its server](https://github.com/ggml-org/llama.cpp/blob/master/tools/server/README.md)
- [rembed](https://github.com/rostamlabs/rembed)
- [hugot](https://github.com/knights-analytics/hugot)
- [go-potion](https://github.com/trengrj/go-potion)
- [yzma](https://github.com/hybridgroup/yzma)
- [go-sentex](https://github.com/edgetools/go-sentex)
