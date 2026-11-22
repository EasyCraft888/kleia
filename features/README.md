# Acceptance scenarios

Gherkin scenarios describing the tickets' acceptance criteria. They are run
by `internal/acceptance` with godog: see
[ADR 0007](../docs/adr/0007-strategie-de-tests.md) and the
[contributing guide](../docs/guide/contribuer.md#writing-tests).

New scenarios are written in English (`# language: en`, see
[ADR 0008](../docs/adr/0008-english-repository-language.md)); existing ones
are still in French (`# language: fr`) until epic E14 translates them.

| Folder | Domain |
| --- | --- |
| `securite/` | Command, argument validation, policy, contamination, registry |
| `agent/` | agent loop, event stream, summary |
| `fournisseurs/` | LLM adapters, replayed from `testdata/` |
| `config/` | configuration, secrets, forbidden zones |
| `websearch/` | web search port and Tavily adapter, module, result data |
| `files/` | files module: search, read, create, move, delete, allowed folders, files view (result data, preview) |
| `tasks/` | tasks module: add, list, edit, complete, delete, the hand-editable task file, tasks view (direct actions, change notification) |
| `notes/` | notes module: create, read, edit, search and list Markdown notes, one hand-editable file per note, notes view (direct actions, conflicts, change notification) |
| `attachments/` | attachments: the attachment part, the content-addressed store, media type detection, limits, deletion with the conversation, what each model reads natively, sending and reopening messages with attachments, the asset handler, the sweep of unreferenced blobs, attaching from the composer (native dialog, per-file refusals, removal), dropping files on the chat (native file drop, drop target, claimed once), the attachments of the thread (availability, Open, Save as), the images sent to the model (decoding, HEIC conversion, downscaling, orientation, metadata stripped, labels, image count), the text and code files (encodings, binary refused, the file delimiters, the text budget and the choice over it: truncated or summarized) |
| `mcp/` | MCP client: discovery of a server's tools, calls through the Command, crash and restart, list changes, cancellation, secrets of the servers |

Each scenario carries the tag of the ticket it checks (`@E2-5`). Tags
excluded by default: `@wip`, `@coffre-systeme`, `@reseau`.
