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
| `knowledge/` | semantic search: the embedder port, the knowledge index (hybrid search, model change, forgetting a source), the embedded llama-server runtime (extraction, on-demand start, idle stop, restart, no orphan), the model download (pinned, resumed, checked), the local and provider embedders, the background indexer, the knowledge.search tool, the settings service, the six-target builds |
| `skills/` | skills (ADR 0017): store and format, index and loading, security and provenance, budget |
| `mcp/` | MCP client: discovery of a server's tools, calls through the Command, crash and restart, list changes, cancellation, secrets of the servers |

Each scenario carries the tag of the ticket it checks (`@E2-5`). Tags
excluded by default: `@wip`, `@coffre-systeme`, `@reseau`.
