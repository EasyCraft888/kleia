# 0057 – Provider choice per capability

- Status: accepted (amends [0037](0037-local-transcription.md) and
  [0039](0039-dictation.md) in part)
- Date: 2026-11-25

## Context

Kleia runs several capabilities besides the conversation model: it
transcribes audio and video ([ADR 0037](0037-local-transcription.md)) and
dictation ([ADR 0039](0039-dictation.md)), reads documents (attachments,
[ADR 0030](0030-attachments.md); PDF and OCR,
[ADR 0055](0055-pdf-text-and-ocr.md)), embeds text and stores the vectors
of the semantic search (E16). Each one has a built-in local implementation,
and only the embedder lets the user pick another provider. A user with a
slow machine, a team server (a Qdrant, a docling-serve) or a paid account
(an OpenAI transcription model) wants to choose, per capability, who does
the work (E38), without learning a new rule for each one and without
content leaving the machine behind their back.

## Decision

**A capability has a built-in local default and may use a remote
provider.** The capabilities are named, and these identifiers are used in
settings, logs and error parameters:

| Capability | What it does | Built-in local default |
|---|---|---|
| `transcription` | audio and video to text, dictation included | whisper.cpp ([0037](0037-local-transcription.md)) |
| `document_analysis` | text out of a document | the routing table below |
| `embedding` | text to vectors | the embedded llama-server |
| `vector_store` | keeps and searches the vectors | the SQLite index |

The Go constants of the identifiers arrive with their first caller.

**One shared type, typed options next to it.** `ports.CapabilityChoice
{Provider, Model}` is the choice. `Provider` is the id of an entry of
`Settings.Providers` for a model provider, or the endpoint's kind for a
service (`qdrant`); a non-empty `Provider` is that configured provider or
endpoint, an empty one the built-in local provider (`Local()`). `Model` is
the provider's model, empty for its default. Each capability's settings
struct embeds it and keeps its own typed options (the embedder keeps its
`Dimensions`); there is no untyped options map. `document_analysis` is the
exception: it does not embed `CapabilityChoice`, its setting is the routing
table below, whose entries name module ids.

**Two kinds of remote provider.**

- A provider that serves a model (transcription, embedding, an LLM read
  for vision) is an entry of `Settings.Providers`, with its key in the
  keychain as today: the choice names it by its id.
- A service that serves no model (Qdrant, docling-serve) is an endpoint in
  its capability's settings: a URL and a `ports.SecretRef` in the keychain.
  The URL is checked at the boundary (`settings.invalid_url`). Each
  endpoint's YAML is decided in its ticket.

**An explicit choice, local by default.** Nothing switches to a remote
provider on its own: the zero value of every choice is local, and a remote
provider is used only once the user has picked it for that capability.

**Consent when content leaves the machine.** A provider or an endpoint on
loopback (`localhost`, `127.0.0.0/8`, `::1`) is this computer: no warning.
Any other host shows that the content leaves the machine, unless the user
marked the provider or the endpoint `trusted`: a model provider gets a new
`trusted` field in its settings, added by E38-3, the first settings ticket
that needs it; an endpoint gets the same flag in its ticket. The existing
`local` field of a model provider (`ProviderConfig.Local`) keeps its
meaning, a model run locally at no cost, and is not the consent flag. The
consent is stored with the choice, dated, and is not asked again while the
choice stays the same.

**No silent fallback.** An unreachable or refused remote provider returns
its error code. Kleia never retries on another provider, nor degrades to
the local one on its own.

**Incognito keeps the chosen providers.** As for the conversation model
([ADR 0036](0036-incognito-mode.md), the user guide's incognito page), the
mode does not change who does the work. One carve-out: content of an
incognito conversation is never written to a remote store (no indexing
into a remote vector store), told by `ports.Incognito.State()`.

**Traceability without a new journal writer.** The journal records tool
calls only ([ADR 0005](0005-command-model.md),
[ADR 0025](0025-tool-warnings-in-the-journal.md)):

- each successful tool call that uses a capability records `provider: <id>`
  (or `provider: local`; `module: <id>` for `document_analysis`) in the
  facts of its own journal entry, through `command.Output.Journal`
  ([ADR 0054](0054-bash-tool-sandbox.md));
- a failed call is not in the journal's facts: a `settings.*` failure
  carries the provider id in its params (`{id}`); a capability's own code
  (`knowledge.embedder_*`, `transcription.*`, `dictation.*`) carries none,
  so each remote adapter writes the provider id in one application-log line
  when it fails — an obligation of every ticket that brings a remote
  provider (E38-2 onward);
- a change of provider in the settings writes one info line in the
  application log, `{capability, from, to}`, provider ids only;
- dictation and indexing, which are not tool calls, are traced by that log
  line only;
- in incognito with the audit switch on, no journal entry is written at all
  ([ADR 0036](0036-incognito-mode.md)): the facts are then absent too.

**Error codes.** The `settings.*` codes of the providers are reused:
`settings.unknown_provider`, `settings.provider_unreachable`,
`settings.provider_unauthorized`, `settings.provider_key_missing` (params
`{id}`). `settings.provider_unsupported` (`{id, capability}`), a provider
that cannot serve the capability, is added by its first emitter. A failure
while the capability runs keeps the capability's own codes
(`knowledge.embedder_*`, `dictation.*`, `transcription.*`…). The code for
a document no module of the table can read, which names the type and the
modules tried, is added by the ticket that brings the table (E38-4).

**Documents follow a routing table.** `document_analysis` is not one
provider but an ordered list of modules per document type:

- the types are: PDF with text, scanned PDF (no usable text layer), image,
  office document (docx, xlsx, pptx), other;
- for a document, the modules of its type are tried in order; the next one
  is tried only when the current module's program is missing or the module
  does not support the type. A result that is unreadable, encrypted or too
  large is returned as is, as [ADR 0055](0055-pdf-text-and-ocr.md) does
  today: the next module is not tried;
- when none can, the error code names the type and the modules tried;
- Kleia never adds a remote module to the table itself.

The defaults are per entry point, exactly today's behaviour, and E38-4
reproduces them:

| Entry point | Type | Modules, in order |
|---|---|---|
| `pdf.read` | PDF | pdftotext when installed, the embedded extractor (`docextract`) otherwise |
| `pdf.ocr` | scanned PDF | ocrmypdf |
| `pdf.ocr` | image | tesseract |
| attachment | PDF, office document | the embedded extractor |
| attachment | image | none: the image goes to the model |
| attachment | any other kind (text, audio and video aside) | none: refused, `attachment.kind_not_supported` |

OCR runs only when `pdf.ocr` is called, never on its own: `pdf.read` only
tells the model which pages have no text layer, and an attached PDF with no
text is `attachment.no_text_layer`. An automatic OCR step (a scanned PDF
handed to an OCR module) exists only once the user puts one in the table.
Trying the next module of the table is the user's order, not a fallback:
the rule above forbids switching provider when one fails, not reading a
document the next way the table says.

**Amends 0037 and 0039 in part.** Their local design stays the default;
what changes is that transcription and dictation may, by explicit choice,
use a remote provider under the rules above.

## Consequences

- Every capability follows the same rule; a new remote provider is an
  adapter behind the capability's port, chosen by a `CapabilityChoice`.
- The embedder's own choice (`KnowledgeEmbedder`) moves onto the shared
  type when it is migrated.
- A remote choice is visible in the consent of the settings and the log
  line of the switch, and in the journal of each successful tool call
  unless incognito suspends the journal.
- A remote vector store departs from [ADR 0014](0014-local-semantic-search.md)
  § Store (a local, derived, rebuildable `knowledge.db`); E38-11 records
  whether it amends 0014.
- A remote provider that is down stops the capability until the user picks
  another one; there is no hidden second path to audit.

## Alternatives rejected

- **A `provider.*` error family**: it would duplicate the `settings.*`
  codes the frontend already maps for the same failures.
- **A synthetic journal entry for a settings switch**: the journal is the
  record of tool calls; a second writer would break that and add a path
  the security core does not govern.
- **An untyped options map in the choice**: every option would be
  validated by hand, and the type system would no longer catch a wrong
  one; each capability keeps typed options instead.
- **Incognito forces local**: it would change what incognito means for the
  conversation model, and fail silently for a user with no local model; the
  carve-out on remote stores covers what incognito must not leave behind.
