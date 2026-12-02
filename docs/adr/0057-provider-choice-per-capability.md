# 0057 – Provider choice per capability

- Status: accepted (supersedes in part [0014](0014-local-semantic-search.md),
  [0037](0037-local-transcription.md) and [0039](0039-dictation.md));
  superseded in part by [0065](0065-self-hosted-toolkit.md) (the toolkit
  is a self-hosted endpoint, without the account credential) and by
  [0086](0086-refocus.md) (the per-type document routing table and the
  vision, OCR and docling modules on the desktop)
- Date: 2026-11-26

## Context

Besides the conversation model, Kleia runs four capabilities: it
transcribes audio and video ([ADR 0037](0037-local-transcription.md)) and
dictation ([ADR 0039](0039-dictation.md)), reads the text of documents
(attachments, [ADR 0030](0030-attachments.md)), embeds text and stores the
vectors of the semantic search ([ADR 0014](0014-local-semantic-search.md)).
Each one was designed around a runtime Kleia ships or fetches itself: an
embedded llama-server and its downloaded model, a downloaded whisper.cpp
and ffmpeg, an embedded document extractor (anydoc in WASI). Only the
embedder lets the user pick another provider.

Those runtimes are code to build, pin, supervise and sign on six targets,
and gigabytes of models on the user's machine, for results a hosted
service gives better. Kleia's offer is the connected services instead
(epic E38): a Kleia toolkit, sold with the Kleia account, covers
transcription, document reading and embeddings; a user who prefers a
third party (an OpenAI transcription model, a team's docling-serve or
Qdrant) picks it per capability. The user must learn one rule for all of
them, and no content may leave the machine behind their back.

## Decision

**Four named capabilities, no embedded runtime for three of them.** These
identifiers are used in settings, logs and error parameters:

| Capability | What it does | With no provider chosen |
|---|---|---|
| `transcription` | audio and video to text, dictation included | not configured |
| `document_analysis` | text out of a document | not configured (empty routing table, once anydoc is removed) |
| `embedding` | text to vectors | not configured (once the local embedder is removed) |
| `vector_store` | keeps and searches the vectors | the local SQLite index |

Kleia ships no runtime for `transcription`, `document_analysis` and
`embedding`. The local SQLite index (sqlite-vec, `knowledge.db`) stays the
default `vector_store`. The Go constants of the identifiers arrive with
their first caller.

**The Kleia toolkit is the default offer, chosen in the setup wizard.** The
setup wizard of the first launch (E38-15) asks for the conversation model,
the Kleia provider (#379) or the user's own, then preselects the Kleia
toolkit for transcription, document analysis and embedding. The user may
uncheck it, or replace it later per capability with a third party. The
toolkit authenticates with the Kleia account credential (E33, E34), never
with a key of its own in the settings.

**One shared type, typed options next to it.** `ports.CapabilityChoice
{Provider, Model}` is the choice. `Provider` is the id of an entry of
`Settings.Providers` for a model provider or the Kleia toolkit (the entry
of kind `kleia`), or the kind of an endpoint for a service that serves no
model (`qdrant`). `Model` is the provider's model, empty for its default.
An empty `Provider` (`Chosen()` false) is no choice: the capability is not
configured. The one exception is `vector_store`, whose empty choice is the
local SQLite index. Until a capability's embedded runtime is removed, its
empty choice still means that runtime (the transition below, in "An
explicit choice, never a hidden default"). Each capability's settings
struct embeds the choice and keeps its own typed options (the embedder
keeps its `Dimensions`); there is no untyped options map.
`document_analysis` does not embed it: its setting is the routing table
below, whose entries name module ids.

**Three kinds of provider.**

- The Kleia toolkit: Kleia's own services, reached through the
  `Settings.Providers` entry of kind `kleia` (#379), with the same account
  credential; the choice names that entry by its id.
- A third party that serves a model (transcription, embedding, an LLM read
  for vision) is an entry of `Settings.Providers`, its key in the keychain
  as today; the choice names it by its id.
- A service that serves no model (Qdrant, docling-serve) is an endpoint in
  its capability's settings: a URL and a `ports.SecretRef` in the keychain.
  The URL is checked at the boundary (`settings.invalid_url`). Each
  endpoint's YAML is decided in its ticket.

**An explicit choice, never a hidden default.** A capability with no
provider is unavailable and says so with `<capability>.not_configured`
(`transcription.not_configured`, `document_analysis.not_configured`,
`embedding.not_configured`), each added by its first emitter. Nothing
switches to a provider on its own: a provider is used only once the user,
in the wizard or in the settings, has picked it for that capability.

The transition: until a capability's embedded runtime is removed, its
empty choice still means that runtime. An empty embedder choice is the
embedded local embedder until E38-17, which brings
`embedding.not_configured`; the routing table keeps the embedded reader
until E38-18 (below).

**Consent when content leaves the machine.** A provider or an endpoint on
loopback (`localhost`, `127.0.0.0/8`, `::1`) is this computer: no warning.
Any other host, the Kleia toolkit included, shows that the content leaves
the machine, unless the user marked the provider or the endpoint
`trusted`: a model provider gets a new `trusted` field in its settings,
added by E38-3, the first settings ticket that needs it; an endpoint gets
the same flag in its ticket. The existing `local` field of a model provider
(`ProviderConfig.Local`) keeps its meaning, a model run at no cost, and is
not the consent flag. The consent is stored with the choice, dated, and is
not asked again while the choice stays the same. Accepting the toolkit in
the wizard is that consent, shown there. For `document_analysis`, whose
choice is a routing table, the consent is per remote module: stored dated
under `documents.consented` by module id, it is asked the first time the
module is added to any type, not again for another type, and kept when the
table is reset to its defaults (E38-9).

**No silent fallback.** An unreachable or refused provider returns its
error code. Kleia never retries on another provider.

**Incognito keeps the chosen providers.** As for the conversation model
([ADR 0036](0036-incognito-mode.md)), the mode does not change who does the
work. One carve-out: content of an incognito conversation is never written
to a remote store (no indexing into a remote vector store), told by
`ports.Incognito.State()`.

**Traceability without a new journal writer.** The journal records tool
calls only ([ADR 0005](0005-command-model.md),
[ADR 0025](0025-tool-warnings-in-the-journal.md)):

- each successful tool call that uses a capability records
  `provider: <id>` (`module: <id>` for `document_analysis`) in the facts of
  its own journal entry, through `command.Output.Journal`
  ([ADR 0054](0054-bash-tool-sandbox.md));
- a failed call is not in the journal's facts: a `settings.*` failure
  carries the provider id in its params (`{id}`); a capability's own code
  (`knowledge.embedder_*`, `transcription.*`, `dictation.*`) carries none,
  so each remote adapter writes the provider id in one application-log line
  when it fails, an obligation of every ticket that brings a provider
  (E38-2 onward);
- a change of provider in the settings or the wizard writes one info line
  in the application log, `{capability, from, to}`, provider ids only;
  until E38-17, `local` is the pseudo-id of the embedded embedder there;
- dictation, indexing and attachments (their transcription and their
  document reading), which are not tool calls, are traced by the
  application log only;
- in incognito with the audit switch on, no journal entry is written at all
  ([ADR 0036](0036-incognito-mode.md)): the facts are then absent too.

**Error codes.** The `settings.*` codes of the providers are reused:
`settings.unknown_provider`, `settings.provider_unreachable`,
`settings.provider_unauthorized`, `settings.provider_key_missing` (params
`{id}`). `settings.provider_unsupported` (`{id, capability}`), a provider
that cannot serve the capability, and `<capability>.not_configured` are
added by their first emitter. A failure while the capability runs keeps the
capability's own codes (`knowledge.embedder_*`, `dictation.*`,
`transcription.*`…).

**Documents follow a routing table.** `document_analysis` is not one
provider but an ordered list of modules per document type:

- the types are `pdf`, `image`, `office` (docx, xlsx, pptx) and `other`;
  a scanned PDF is not a type of its own;
- for a document, the modules of its type are tried in order; the next one
  is tried only when the current module does not support the type, is not
  configured, or finds no text (`ErrDocumentNoText`, added by E38-4), so
  that `pdf → [reader, OCR]` covers scans. A result that is unreadable,
  encrypted or too large is returned as is: the next module is not tried;
- when every module of the type does not support it or is not configured,
  an empty route included, the document is
  `document_analysis.not_configured` (`{type}`), emitted by E38-4 from the
  start (an image or an `other` document under the default table);
- when every module finds no text, the router returns the last result
  without text, so `attachment.no_text_layer` stays what an attachment
  answers;
- Kleia never adds a module to the table itself.

Until E38-18 removes it, the embedded anydoc reader stays registered as
the module `embedded`, and the default table is `pdf` and `office` →
`[embedded]`, so attached PDFs and office documents keep working between
tickets. Once anydoc is removed there is no built-in module: the default
table is empty until the wizard (E38-15, the Kleia toolkit) or the settings
(E38-9) fill it. Trying the next module of the table is the user's order,
not a fallback: the rule above forbids switching provider when one fails,
not reading a document the next way the table says.

**Long audio and other formats.** A third-party transcription provider
has an upload limit and a list of accepted formats. When a **system**
ffmpeg is installed, found through `ports.BinaryLocator`
([ADR 0053](0053-allowlisted-cli-runner.md)), it converts a format the
provider does not accept and splits a file over the limit; Kleia never
downloads one. Without it, a file over the limit is refused with
`transcription.file_too_large` (`{limit}`), and a format the provider does
not accept with `transcription.format_unsupported` (`{format}`), both added
by E38-2; the duration limit can then only be checked on the duration the
provider reports, after the upload. The Kleia service accepts long files
whole: nothing is split for it.

*Note (E38-3, 2026-11-26).* The picture of a video never leaves the machine
when it can be kept: with a system ffmpeg, every container that can carry
a picture (MP4, M4V, MOV, WebM, Matroska) is decoded to its sound alone
before the upload, even in a format the provider accepts as it is, the
dictation included. Only without a system ffmpeg is an accepted video sent
as it is, and the consent of the Transcription section says "the audio or
video file is sent". The upload limit is one value,
`transcription.max_upload_mib` (25 MiB by default), for the one provider
chosen for transcription, not a field of each provider entry. The
consent is bound to its destination: it is stored with the provider's
base URL it was given for (`transcription.consented_to`), and a choice
whose sound leaves the machine with no consent, or one given for another
address (a hand-written choice, a provider moved from loopback to a remote
host), is refused when the transcriber is built with
`settings.consent_required` {`id`}, which the session and the dictation
pass through.

**Supersedes in part 0014, 0037 and 0039.**

- [0014](0014-local-semantic-search.md): its founding rule, "embedding
  must always be possible 100% locally", is superseded, and with it the
  embedded, on-demand llama-server and the download of its embedding
  model; the embedder is a provider chosen as above, and its "optional
  provider" is now the only kind. What stays: the store (sqlite-vec in a
  separate, derived, rebuildable `knowledge.db`, int8 vectors, FTS5,
  Reciprocal Rank Fusion), the `Embedder` port and its rule that two
  models' vectors are never compared, and the security of the index
  (sources the user picks, `fsguard`, `knowledge.search` untrusted).
- [0037](0037-local-transcription.md): the local runtime is superseded:
  the downloaded whisper.cpp and LGPL ffmpeg, their pins and release, the
  speech model download and its consent, the supervision. What stays: the
  port takes the bytes of the file, the duration limit (checked before
  the upload when ffmpeg is there, otherwise on the reported duration),
  a transcript says how it was made, transcription is not a tool call,
  formats are recognised from the content.
- [0039](0039-dictation.md): "transcribed locally" is superseded: the
  dictation goes to the provider chosen for `transcription`, and without
  one it is `transcription.not_configured` instead of offering the speech
  model download. What stays: the capture by the webview, the main
  window's explicit capabilities, bytes in and text out, nothing kept, the
  limits of audio.

**The runtimes are removed after their replacements.** E38-16 removes the
local whisper.cpp and ffmpeg runtime, E38-17 the embedded llama-server and
E38-18 anydoc, each once the provider that replaces it has landed.
Until then the code still contains them, and they keep working as their
ADRs describe.

## Consequences

- Every capability follows the same rule; a new provider is an adapter
  behind the capability's port, chosen by a `CapabilityChoice`.
- Out of the wizard with nothing chosen, transcription, document reading
  and semantic search are unavailable, each with its code: the interface
  points to the settings instead of failing later.
- The installer no longer carries the llama-server archive nor anydoc once
  E38-17 and E38-18 land, and nothing downloads a model or a runtime.
- Using these capabilities needs the network and sends content off the
  machine, after a consent; a provider on loopback keeps it local for
  those who run one.
- The embedder's own choice (`KnowledgeEmbedder`) moves onto the shared
  type when it is migrated.
- A remote vector store (Qdrant) departs from
  [ADR 0014](0014-local-semantic-search.md) § Store (a local
  `knowledge.db`); a separate ADR 0058, brought by E38-11, amends it.
- A provider that is down stops the capability until the user picks
  another one; there is no hidden second path to audit.

## Alternatives rejected

- **Keep a local default for each capability**: every runtime is pinned,
  supervised, signed and tested on six targets by us, with a weaker result
  than the services; a user who wants local runs a server on loopback.
- **Default to the Kleia toolkit with no choice shown**: content would
  leave the machine without a consent; the wizard preselects it and shows
  it.
- **A `provider.*` error family**: it would duplicate the `settings.*`
  codes the frontend already maps for the same failures.
- **A synthetic journal entry for a settings switch**: the journal is the
  record of tool calls; a second writer would break that and add a path
  the security core does not govern.
- **An untyped options map in the choice**: every option would be
  validated by hand; each capability keeps typed options instead.
- **Incognito forces local**: there is no local provider any more, and it
  would change what incognito means for the conversation model; the
  carve-out on remote stores covers what incognito must not leave behind.
