# Acceptance scenarios

Gherkin scenarios describing the tickets' acceptance criteria. They are run
by `internal/acceptance` with godog: see
[ADR 0007](../docs/adr/0007-test-strategy.md) and the
[contributing guide](../docs/guide/contributing.md#writing-tests).

Scenarios are written in English (`# language: en`, see
[ADR 0008](../docs/adr/0008-english-repository-language.md)).

| Folder | Domain |
| --- | --- |
| `security/` | Command, argument validation, policy, taint, registry |
| `agent/` | agent loop, event stream, summary |
| `providers/` | LLM adapters, replayed from `testdata/` |
| `config/` | configuration, secrets, forbidden zones, external changes |
| `persistence/` | conversations, search, journal, costs |
| `interface/` | Wails boundary: chat, validation, notifications, settings, forms, error codes |
| `plugins/` | plugin archive format, signatures, Wasm host functions, lifecycle |
| `websearch/` | web search port, Brave Search, Tavily and SearXNG adapters, module, result data, page reading |
| `files/` | files module: search, read, create, move, delete, allowed folders, files view (result data, preview) |
| `tasks/` | tasks module: add, list, edit, complete, delete, the hand-editable task file, tasks view (direct actions, change notification) |
| `notes/` | notes module: create, read, edit, search and list Markdown notes, one hand-editable file per note, notes view (direct actions, conflicts, change notification) |
| `attachments/` | attachments: the attachment part, the content-addressed store, media type detection, limits, deletion with the conversation, what each model reads natively, sending and reopening messages with attachments, the asset handler, the sweep of unreferenced blobs, attaching from the composer (native dialog, per-file refusals, removal), dropping files on the chat (native file drop, drop target, claimed once), the attachments of the thread (availability, Open, Save as), the images sent to the model (decoding, HEIC conversion, downscaling, orientation, metadata stripped, labels, image count), the text and code files (encodings, binary refused, the file delimiters, the text budget and the choice over it: truncated or summarized), the dictation (the recording transcribed to plain text, nothing of it stored, its limits and its cancel) |
| `knowledge/` | semantic search: the embedder port, the knowledge index (hybrid search, model change, forgetting a source), the embedded llama-server runtime (extraction, on-demand start, idle stop, restart, no orphan), the model download (pinned, resumed, checked), the local and provider embedders, the background indexer, the knowledge.search tool, the settings service, the six-target builds |
| `skills/` | skills (ADR 0017): store and format, index and loading, security and provenance, budget |
| `mcp/` | MCP client: discovery of a server's tools, calls through the Command, crash and restart, list changes, cancellation, secrets of the servers |
| `email/` | email module: IMAP connection security, listing and reading (E10-1); read and search tools over several accounts, through the agent (E10-2); sending through SMTP after the user's approval, once only (E10-3); the Emails panel's inbox and reading view, outside the security core (E10-4); the editable draft in the approval window, revalidated, the account fixed and the edit reported to the model (E10-5); the copy of a sent email saved in the Sent folder, never making the email unsent, and the journal holding a digest of the arguments (E10-11); replies landing in the original's thread, from its account, the original looked up once before the approval and the threading fixed (E10-10); Gmail accounts read and sent through the Gmail API, beside the other accounts, changing nothing, in the original's thread and with no copy saved (E10-7); Outlook accounts read and sent through Microsoft Graph, with immutable ids, changing nothing, an unread-only search telling the model it searched the 100 most recent matches, a reply given as MIME and no copy saved (E10-8); Apple Mail accounts read and sent through the app's automation behind a fake bridge, a search over the 500 most recent messages telling the model so, a reply through the app's own reply to the original found by its Message-ID, nothing sent when it is gone, the permission refused, the app gone and the account removed each failing with its own code (E10-9); classic Outlook accounts on Windows read and sent through its COM automation behind the same fake bridge, stored by StoreID, a search over the 500 most recent messages telling the model so, a reply through Outlook's own Reply to the original found by its Message-ID, nothing sent when it is gone, access denied in Outlook's warning failing with its own code, the kind offered only where classic Outlook is installed (E10-12) |
| `settings/` | settings screen: email accounts added, edited, tested and removed, passwords in the keychain only, changes applied without a restart, a re-created account not answering to its old references (E10-6); Gmail accounts signed in with Google in the system browser (loopback, PKCE), the address from Google, nothing written before Save, tokens in the keychain only and renewed by themselves (E10-7); Outlook accounts signed in with Microsoft with a client ID alone, on the tenant "common", the address from Microsoft Graph, the rotated refresh token kept (E10-8); Apple Mail accounts connected to Mail, its accounts listed with their addresses, the one picked saved by its id and address with no secret, a refused permission with its own code, the kind not offered where Mail is not available while an account saved earlier stays listed (E10-9); classic Outlook accounts connected to Outlook, its accounts listed with their addresses, the one picked saved by its StoreID and address with no secret, the kind not offered where classic Outlook is not available, the programmatic-access warning explained next to the button (E10-12) |
| `help/` | help module: the assistant lists, reads and searches the embedded user guide, in the interface language, trusted and on its own |
| `incognito/` | incognito mode (ADR 0036): the three switches in the settings and their defaults, activation in memory only (off after a restart, leaving no trace), the switches frozen at activation (E15-1) |
| `documents/` | document analysis: the router every reader of documents asks for their text, the type found from the media type, the ordered modules of the routing table, the next one tried only when a module does not support the type, is not configured or finds no text, a type with no module not configured, the embedded reader as the module of the default table (E38-4) |

Each scenario carries the tag of the ticket it checks (`@E2-5`). Tags
excluded by default: `@wip`, `@system-keychain`, `@network`.
