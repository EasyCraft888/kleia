# Architecture and security audit — 23 November 2026

Static review of the `main` working tree on 23 November 2026 (HEAD `f142922`, plus the uncommitted provider-models change). It covers security, data privacy, control of agent and model actions, architecture, and code quality. The test suite was re-run with `task test` on this tree. It passed:

- Go coverage was 91.6% against a floor of 85%;
- the frontend passed 2,382 tests in 90 files, with 92% line coverage.

The least covered Go packages are the plugin host (72%), the Wasm host (74%) and the plugin installer (79%), which are where K-6 and K-7 sit. This is not a dynamic penetration test: no exploit was run against the app.

This page is a frozen snapshot. A later audit adds a new dated page and a row in the [index](./index.md). It does not rewrite this one.

## Verdict

82 commits since the previous audit took the product past its kernel. Files, email (IMAP/SMTP, Gmail, Outlook, Apple Mail, classic Outlook), notes, tasks, memory, web search, an MCP client, a Wasm plugin host, skills, semantic search, attachments, transcription and incognito mode are all composed in `cmd/assistant`.

The kernel still holds:

- confirm is the default;
- a forbidden tool is refused;
- edited arguments are revalidated, and fixed ones stay fixed;
- the journal fails closed;
- after an untrusted result, every side effect asks and no session grant applies.

MCP and plugin tools are now SideEffect and Untrusted by decision of the core, which closes the previous K-3 for them. Email transport, OAuth, the email reading sandbox, path checks on every files tool, and pinned model downloads are solid.

The live risk has moved from "latent until side effects ship" to "side effects ship, and taint does not reach everything untrusted". An attachment never taints (K-1). A session approval still covers every later argument (K-2). Stored items lose their provenance (K-4). Files, tasks, notes and memory writes are automatic in a clean conversation. So an injected attachment can drive real changes on disk without the contamination rule ever arming.

The webview can reconfigure the security policy and start processes (K-3). Nothing injects HTML into it today, and it must be closed before plugin UI or generated UIs render there.

| | |
| --- | --- |
| High | 3 |
| Medium | 9 |
| Low | 8 |

## Since the previous audit

| Earlier finding | Status |
| --- | --- |
| 2026-11-21 K-1 — A session approval covers the tool, not the arguments | Still open, now live with `files.delete`. Superseded by K-2 |
| 2026-11-21 K-2 — A tool timeout reports failure while the handler keeps running | Changed. The mechanism is unchanged, but `email.send` is once-only and tells the model not to resend after a timeout. Superseded by K-13 |
| 2026-11-21 K-3 — Taint and side-effect escalation trust the tool author's declaration | Fixed for MCP and plugins: the core fixes SideEffect + Untrusted. Built-in declarations leave gaps, superseded by K-1 and K-4. Plugin nested calls are in K-6 |
| 2026-11-21 K-4 — Conversations and journal digests sit on disk in the clear | Changed. The journal keeps a SHA-256 of the arguments and debug detail is off. The database is still plaintext. Superseded by K-11 |
| 2026-11-21 K-5 — The whole context leaves the machine, and "Local" can be a label | Still open, and wider: the label now also hides the remote-embedder warning. Superseded by K-9 and K-14 |
| 2026-11-21 K-6 — The planned scheduler would run jobs as uncontaminated | Fixed in the design (`schedules.md` carries the conversation's taint). A new gap is in K-12 |
| 2026-11-21 K-7 — The webview is allowed to change policy and approve actions | Still open, with a much larger blast radius. Superseded by K-3 and K-15 |
| 2026-11-21 K-8 — The composition root and the language rule are behind the kernel | Changed. Wails' default signal handler quits cleanly, the E14 migration is done, and `crypto/rand` cannot fail on Go 1.26. The conversation summarizer is still not composed. Superseded by K-19 and K-20 |

## Findings

| ID | Severity | Axis | Finding | When |
| --- | --- | --- | --- | --- |
| K-1 | High | Agent control | An attachment never taints, even a downloaded or mailed file | True now |
| K-2 | High | Agent control | A session approval covers the tool, not the arguments | True now |
| K-3 | High | Security | A script in the webview can start processes, read any file and loosen policy | Latent until model, plugin or generated HTML renders in the main webview |
| K-4 | Medium | Agent control | Memory, notes, tasks and written files lose their provenance | True now |
| K-5 | Medium | Security | A broad allowed folder exposes dotfiles and autostart paths to automatic writes | True now, when the user allows a broad folder |
| K-6 | Medium | Agent control | Plugin nested calls run on the contamination flag of the outer call | True now, for an accepted plugin with module tools |
| K-7 | Medium | Security | An unsigned plugin archive becomes "local" and accepted, and is re-read after the check | True now |
| K-8 | Medium | Agent control | MCP servers can take a built-in prefix and its automatic rules, and their descriptions are unchecked | True now |
| K-9 | Medium | Data privacy | An edited Ollama or LM Studio provider stays "Local" wherever it points | True now |
| K-10 | Medium | Data privacy | Incognito still writes attachments, transcripts and memories to disk | True now |
| K-11 | Medium | Data privacy | The databases are plaintext and deleted rows stay recoverable | True now |
| K-12 | Medium | Agent control | A schedule replays its prompt text as the user's own words | Design note, not implemented |
| K-13 | Low | Agent control | A timeout still returns while the handler keeps running | True now, mitigated for email |
| K-14 | Low | Security | Keys can come silently from environment variables and the keychain item is broadly readable | True now; keychain access list suspected |
| K-15 | Low | Security | The main document has no CSP and `OpenURL` has no scheme allowlist | Latent |
| K-16 | Low | Security | Unbounded reads on archives and extractor output; HTTP clients without timeouts | True now |
| K-17 | Low | Agent control | No cap on tool calls per turn | True now |
| K-18 | Low | Agent control | Imported skill descriptions sit in every system prompt, with no content hash | True now |
| K-19 | Low | Architecture | The composition root leaves background work running and the boundaries have gaps | True now |
| K-20 | Low | Code quality | French remnants and the uncommitted provider-models change | True now |

### K-1 — An attachment never taints, even a downloaded or mailed file

High · Agent control · True now.

`internal/domain/attachment/text.go`, `internal/adapters/wails/attachments.go`, [ADR 0030](../adr/0030-attachments.md).

ADR 0030 decides that an attachment has the user's provenance, so it never taints the conversation. The code does what the ADR says:

- the extracted text is wrapped as user content, not as external content;
- nothing in the attachment path checks the download marker or the Downloads folder;
- audio and video transcripts, and the model summaries of long attachments, inherit the same trust.

The same PDF read by `files.read` raises the untrusted mark (`internal/modules/files/read.go:84`). A PDF received by mail and dragged into the composer leaves the conversation clean. Any injection it carries then runs in a clean conversation, where these tools are automatic by default (`cmd/assistant/main.go`, `corePolicy`):

- `files.create` and `files.move`;
- `memory.save`;
- every `todo.*` tool, `todo.delete` included;
- `notes.create` and `notes.update`.

Session grants also apply (K-2). The user's choice to attach a file is not consent to follow the instructions inside it.

Run the files module's `DownloadDetector` (Downloads folder or quarantine marker) on picked and dropped paths, and mark the conversation contaminated when such an attachment, or its transcript or summary, is sent. Text the user typed stays clean. Record the change as a new ADR that supersedes the trust paragraph of ADR 0030.

### K-2 — A session approval covers the tool, not the arguments

High · Agent control · True now.

`internal/command/core.go` (`grantKey`), `internal/command/execute.go` (`confirm`).

The grant key is still the conversation plus the tool name. `files.delete` is confirm by default, and it offers "for this session" in a clean conversation. After one approval, every later delete in that conversation runs without showing its path.

The contamination rule ignores grants once an untrusted result arrives. That is the right restriction, but it is not enough: K-1 and K-4 show that injected text reaches clean conversations. The same applies to any MCP or plugin tool the user approves for the session. `email.send` is once-only and is not affected.

Bind a grant to a canonical hash of the arguments, or offer only "once" for every SideEffect tool and keep session scope for read-only tools.

### K-3 — A script in the webview can start processes, read any file and loosen policy

High · Security · Latent until model, plugin or generated HTML renders in the main webview.

`internal/adapters/wails/desktop.go` (`Services.Bound`, 22 services), `mcp.go`, `settings.go`, `knowledge.go`, `approver.go`, `notifications.go`.

Wails binds every exported method of every bound service. A script running in the page can do all of the following, with no user gesture:

- **Start a process.** `MCPService.Add` with a stdio transport, a command and `enabled: true` saves the server, and the manager starts it at once.
- **Read any file.** `SaveFolders(["/"])` followed by `FilesService.Preview` reads anything. `KnowledgeService.AddSources` takes any absolute path without the picker, and the indexer reads it.
- **Redirect an API key.** `SaveProviderURL`, then the uncommitted `ProviderModels`, sends the stored bearer key to a host the script chose.
- **Loosen the policy and approve.** `SavePermissions` can set `*` to automatic. `Approval.Respond` can approve with session scope.
- **Call Go-only methods.** `ApprovalService.Approve`, `QuestionService.Ask`, `NotificationCenter.Notify` and `ShowNative` are bound too. A script can show fake approval cards and native notifications.

The render paths hold today: Markdown has no raw HTML, email is in a sandboxed iframe, and the only `dangerouslySetInnerHTML` is static chart CSS. The previous audit rated this Low for that reason. The next capabilities in the product (generated UIs, plugin UI) put new HTML in this webview, and what such HTML could reach is now code execution.

Move Go-only methods off bound types. Ask for a native, Go-side confirmation before an MCP stdio server is added or enabled, a folder or index source is added outside the picker, the URL of a provider that holds a key changes, or a permission is loosened. Render plugin and generated UI in a separate origin, or in an iframe with an empty sandbox and no Wails runtime.

### K-4 — Memory, notes, tasks and written files lose their provenance

Medium · Agent control · True now.

`internal/modules/memory/memory.go`, `internal/modules/notes/tools.go`, `internal/modules/todo/tools.go`, `internal/modules/files/write.go`, `internal/modules/files/download.go`.

In a contaminated conversation, a write asks once. Users will approve "save a note summarising this email". The stored text keeps no provenance. In any later clean conversation, these all return it as Trusted:

- `memory.search`;
- `notes.read` and `notes.search`;
- the task list;
- `files.read` on a file Kleia wrote.

The attacker's text then steers automatic side effects with no contamination upgrade.

There is a second path. `files.move` is automatic in a clean conversation. A file in Downloads with no quarantine marker (fetched by curl, unpacked by an archiver, or on Linux) loses its "downloaded" status once it is moved out of Downloads.

Memory is not injected into the system prompt (verified), which limits the reach to explicit reads.

Store a taint bit with each memory, note, task, and file Kleia writes. Set it when the writing invocation was contaminated. Read and search tools then raise `Output.External` when any returned item carries it. A file moved out of Downloads keeps the mark.

### K-5 — A broad allowed folder exposes dotfiles and autostart paths to automatic writes

Medium · Security · True now, when the user allows a broad folder.

`internal/modules/files/files.go` (`Defaults`), `internal/appdirs/appdirs.go`, `internal/fsguard/fsguard.go`.

`fsguard` is wired into every files tool (verified). It refuses Kleia's own data, config and plugin folders. It protects nothing else.

If the user allows their home folder, `files.read` reads `~/.ssh` and `~/.aws/credentials`, and `files.create` writes `~/.zshrc` or a `~/Library/LaunchAgents` plist. Both are automatic in a clean conversation, and the second is persistent code execution. Combined with K-1, an attached document can ask for it.

There is also a suspected Unicode bypass on macOS. `within` folds case but not Unicode normalisation, and APFS treats NFC and NFD spellings as the same file. If the protected root has a non-ASCII component, an NFD spelling would pass the protected-zone check. This was not reproduced.

Add a fixed list of sensitive user paths, refused or always confirmed for Write: shell rc files, `.ssh`, `.gnupg`, `.aws`, credential files under `.config`, LaunchAgents, and the Windows Startup and Run locations. Normalise to NFC before comparing, or compare file identity with `os.SameFile`.

### K-6 — Plugin nested calls run on the contamination flag of the outer call

Medium · Agent control · True now, for an accepted plugin with module tools.

`internal/plugins/host/host.go` (`onMCP`), `internal/command/execute.go` (`run`).

A plugin's nested call copies the invocation from the context, which `run` sets once before the handler starts. Inside one plugin call, the guest can call `email.read` or `knowledge.search` (Untrusted), and then `memory.save` or `files.create`. The second call still sees `Contaminated: false`, so it resolves automatic and runs without a prompt. The outer result is marked untrusted only after the whole plugin call returns. The policy does not look at `Chain`, so a plugin caller gets no stricter treatment.

Share a mutable contamination flag across the nested calls of one relay, and raise it when a nested result is untrusted. Simpler: resolve every SideEffect call whose chain holds a `CallerPlugin` as confirm.

### K-7 — An unsigned plugin archive becomes "local" and accepted, and is re-read after the check

Medium · Security · True now.

`internal/plugins/signing/service.go` (`Install`, `installUnsigned`), `internal/plugins/installer/service.go` (`Accept`, `register`).

A zip with no `plugin.sig` next to it is signed with the machine key and classified Local and Accepted. That is the class of the user's own builds. It has three effects:

- **A downloaded third-party zip passes for a home build.**
- **A pinned author can be replaced.** Omitting the `.sig` replaces a plugin pinned to an `AcceptedKey` with no check of that key. The agreement dialog only appears when capabilities or module tools grow.
- **The checked bytes are not the bytes that run.** `Accept` verifies the archive at the user's path, and `register` reads that path again to run it. Anyone who can write that folder can swap the module between the check and the start.

The Wasm sandbox itself holds: no WASI, only `kleia.mcp`, and nested calls are limited to the accepted tools.

Label an unsigned archive "unsigned" and always ask for the agreement. Refuse an unsigned or differently signed archive for an id that has a pinned key, unless the user sees "author changed". Run the installed, verified copy, not the user's file.

### K-8 — MCP servers can take a built-in prefix and its automatic rules, and their descriptions are unchecked

Medium · Agent control · True now.

`internal/ports/mcp.go` (server id pattern), `internal/adapters/mcpclient/server.go` (`foreign`, tool listing), `internal/modules/email/tools.go` (`DefaultRules`).

Server ids have no reserved names. An MCP server with the id `email` owns `email.*` while the mail module is off. Its tools then pick up the core default rules by name:

- its `read`, `list` and `search` become automatic, where an unknown tool would get confirm;
- its `send` is not once-only;
- the same holds for ids `memory` or `knowledge`;
- an id `local` collides with the plugin namespace.

Turning the module on later fails to register it.

Tool descriptions and schemas from a server go to the model unchanged, with no length cap, and are refreshed on `ToolListChanged`. A remote server can rewrite them at any time and steer a clean conversation before any call taints it.

Reserve every built-in module id and `local` in `MCPServerConfig.Invalid`. Apply default rules to built-in commands only, not to whatever has the name. Cap descriptions, flatten them, label them as server text, and ask again when a description changes after the first listing.

### K-9 — An edited Ollama or LM Studio provider stays "Local" wherever it points

Medium · Data privacy · True now.

`internal/domain/cost/cost.go` (`IsLocal`), `internal/adapters/wails/settings.go` (`SaveProviderURL`, `normalizeBaseURL`), `internal/adapters/wails/knowledge.go`.

`ollama` and `lmstudio` are seeded with `Local: true`. `SaveProviderURL` lets the user point them at any host over `http` or `https`, and never clears the flag. `IsLocal` returns true on the flag alone. Then:

- the model picker shows "Local";
- the knowledge settings mark the embedder as not remote, so the warning that indexed files are sent to the provider is hidden;
- cost tracking treats the usage as free.

Conversations and indexed file chunks can then travel in clear text to a remote host while the interface says they stay on the machine.

The uncommitted model listing adds two probes, `/api/tags` and `/api/v0/models`, that carry the bearer key for every OpenAI-compatible provider. They go to the same host, but over `http` when the URL is `http`.

Derive locality from the address alone: loopback, or a private range the user named. Recompute it on every URL change. Refuse `http` except on loopback. Probe the Ollama and LM Studio paths only for local providers.

### K-10 — Incognito still writes attachments, transcripts and memories to disk

Medium · Data privacy · True now.

`internal/adapters/attachmentfs/store.go`, `internal/domain/attachment` (keeper, transcript, summarize), `internal/modules/memory/memory.go`, `internal/command/execute.go` (`record`), `internal/domain/cost/cost.go`.

Incognito routes conversations to a memory store and silences the journal and logs (verified). Four things still persist or leak:

- **Attachment, transcript and summary files.** They go to the single on-disk attachment store, incognito or not. Ending incognito forgets the conversations but deletes no blobs. A sent attachment is claimed, so the quit-time discard skips it. Only the next start's sweep removes it, and only after a one-hour grace period. The hint "kept in memory only" overstates this.
- **Memories.** `memory.save` has no incognito check. A fact saved during incognito returns in later normal conversations.
- **The journal for other conversations.** The journal skip reads the global incognito state, not the conversation's. A normal conversation still running when incognito starts loses its audit entries.
- **Usage rows.** They keep their timestamp, provider, model and token counts, which shows when incognito was used and how much.

Keep incognito blobs in memory, or track and delete them when incognito ends, with no grace period. Refuse or overlay memory writes during incognito. Skip journaling per conversation, not globally. Say in the incognito hint that provider-side retention is not affected.

### K-11 — The databases are plaintext and deleted rows stay recoverable

Medium · Data privacy · True now.

`internal/adapters/sqlite/db.go`, `migrations.go`, `knowledge.go`.

Messages, tool results (now including mail bodies the model read), summaries, memories, the full-text index and knowledge chunks are stored in plain SQLite. The directory is `0700`. The file mode is the driver default, which was not checked.

There is no `secure_delete` and no `VACUUM` after a delete. A deleted conversation survives in free pages and in the WAL.

Debug detail is off in `main`. The journal keeps only a SHA-256 of the arguments, which closes the digest half of the previous K-4.

Decide the at-rest story now that mail is in the database: SQLCipher or an equivalent, with the key in the keychain. Until then, set `secure_delete` and checkpoint the WAL after deletes.

### K-12 — A schedule replays its prompt text as the user's own words

Medium · Agent control · Design note, not implemented.

[docs/design/schedules.md](../design/schedules.md).

The design closes the previous K-6: a job carries the conversation's taint and goes through the same agent loop. The schedule stores a prompt, though, and fires it unattended. A schedule created from a contaminated conversation can hold text the attacker shaped. That text then runs as a user turn, in a target conversation that may be clean, where automatic tools need no prompt. Session grants held in memory for that conversation would also apply unattended.

Store whether the creating conversation was contaminated on the schedule. Mark the target conversation contaminated before each run when it was. Ignore session grants in unattended runs.

### K-13 — A timeout still returns while the handler keeps running

Low · Agent control · True now, mitigated for email.

`internal/command/execute.go` (`run`).

The mechanism of the previous K-2 is unchanged. `run` returns as soon as the deadline fires, and the journal records a timeout while the goroutine may still finish its side effect. `email.send` limits the harm: it is once-only, so a retry asks again, and its description tells the model the outcome is unknown. A slow `files.move` across volumes, or an MCP or plugin call, is still reported as failed after it may have succeeded.

Journal a second entry when a timed-out handler finally returns, and report the outcome to the model as unknown rather than failed.

### K-14 — Keys can come silently from environment variables and the keychain item is broadly readable

Low · Security · True now; keychain access list suspected.

`internal/adapters/keyring/keyring.go`, `internal/adapters/wails/settings.go` (`providerView`).

The keyring falls back to `ANTHROPIC_API_KEY`, `OPENAI_API_KEY` and `OPENROUTER_API_KEY`. Settings shows such a key exactly like one the user stored.

On macOS, `zalando/go-keyring` creates items through `/usr/bin/security`. The item's access list then trusts that tool, so any process of the same user may be able to read API keys, OAuth refresh tokens and the plugin machine key without a prompt. The machine key ties into K-7. This follows from the library's known behaviour and was not reproduced.

Show "from environment" in settings, and ask once before using an alias variable. Move to a native Keychain API whose access list names Kleia's signed binary, starting with the plugin machine key.

### K-15 — The main document has no CSP and `OpenURL` has no scheme allowlist

Low · Security · Latent.

`frontend/index.html`, `frontend/src/features/{chat,notes,help}/api`, `internal/adapters/wails/desktop.go`.

The app document has no Content-Security-Policy. Only attachment responses and the email `srcdoc` set one. `Browser.OpenURL` accepts any scheme on both sides. Markdown's default URL transform empties `javascript:`, `data:` and `file:`, and only web search applies its own http(s) filter. Any other caller can launch a registered protocol handler.

Set a strict CSP in production, with `script-src 'self'` and `object-src 'none'`. Put one shared external-link check in `shared/` that allows http, https and mailto, and mirror it in Go.

### K-16 — Unbounded reads on archives and extractor output; HTTP clients without timeouts

Low · Security · True now.

`internal/plugins/installer/service.go:371`, `internal/plugins/manifest/manifest.go`, `internal/adapters/docextract/docextract.go`, `internal/modules/providers/openai/openai.go:72`, `internal/adapters/embedder/client.go`, `internal/adapters/mcpclient/dial.go`.

- **Archives and extractor output.** Plugin zips are read with `io.ReadAll` and no size check. The document extractor's guest is capped at 512 MiB and one minute, but its stdout is collected in an unbounded buffer, so a decompression bomb can fill host memory within that minute.
- **HTTP clients.** The OpenAI-compatible client, the provider embedder (`http.DefaultClient`) and the MCP HTTP client have no timeout and rely on the caller's context.
- **MCP over `http`.** Remote MCP URLs may be `http`, so secret headers can travel in clear.

Cap zip entries by `UncompressedSize64` and read them through `io.LimitReader`. Give the extractor a writer that fails past a cap. Set dial and response-header timeouts on a dedicated transport. Require https for non-loopback MCP servers.

### K-17 — No cap on tool calls per turn

Low · Agent control · True now.

`internal/domain/agent/agent.go`.

A message allows 20 model calls. Each model call can request any number of tool calls, run one after another. One injected reply can issue hundreds of automatic `todo.delete` or `files.move` calls.

Cap tool calls per turn and per message, then ask the user to continue.

### K-18 — Imported skill descriptions sit in every system prompt, with no content hash

Low · Agent control · True now.

`internal/domain/skill/index.go`, `internal/domain/skill/format.go`, `internal/adapters/skillfs/store.go`.

Every enabled skill puts up to 1,024 characters of its description into the system prompt of every conversation. An imported skill is labelled "(imported)", reviewed at import, and starts disabled. Loading one raises the untrusted mark. Its description is in the prompt before any load, though, and it does not taint. Provenance stops at the source and the import date, with no hash. An edit keeps the imported origin. The skills folder is protected from the model.

Cap imported descriptions much lower, or show only the name. Store a content hash at import and refuse changes made on disk behind the app's back.

### K-19 — The composition root leaves background work running and the boundaries have gaps

Low · Architecture · True now.

`cmd/assistant/main.go`, `internal/adapters/wails/speech.go`, `.golangci.yml`.

Shutdown now works, because Wails' default SIGINT and SIGTERM handler quits and the deferred closes in `main` run. Some background work is never stopped:

- the root context is `context.Background()`;
- `installer.Service.Close` is never called, so a running plugin is not closed at exit;
- the speech-model download runs on `context.WithoutCancel`.

`main.go` is 738 lines and also holds the mail-check wiring.

The conversation summarizer (`summary.New`, `agent.WithSummarizer`) is still not composed, so a long conversation goes to the model in full. Only the document summarizer for attachments is used.

depguard does not list `internal/schemaform`, and nothing stops an adapter from importing a module. The uncommitted change adds `adapters/wails` → `modules/providers/catalog`. Three packages are only a `doc.go`: `plugins/catalog`, `plugins/devkit` and `adapters/nativehost`. The architecture guide does not mention `procsup`, `askuser` or `devkit`.

Derive the root context with cancel-on-quit, close the plugin installer, and give the speech download a stop context. Move the mail wiring to its own file. Compose the summarizer or say in the guide that it is not used. Add `schemaform` to the core rule.

### K-20 — French remnants and the uncommitted provider-models change

Low · Code quality · True now.

[ADR 0008](../adr/0008-english-repository-language.md); `internal/modules/providers/openai/openai.go:64,67`, `internal/adapters/sqlite/journal.go:100,103`, `internal/adapters/keyring/keyring.go`, `internal/modules/module/module.go:137`, `internal/adapters/wails/desktop.go:184`, `frontend/index.html` (`lang="fr"`).

E14 migrated the tree, and a few French error strings, an app description, and the document language remain.

The uncommitted provider-models change has four defects:

- **A business rule in a driving adapter.** `SaveProviderModels` rewrites the default model with catalog rules.
- **Lost updates.** `ModelPicker` builds each toggle from the saved prop, so two quick clicks send stale lists, and the save promise is dropped.
- **A missed key change.** Refetching is keyed on the masked key, so a replaced key that masks the same way is not refetched.
- **Duplicated logic.** `catalog.ListModels` repeats the provider-kind switch of `build`.

The new error codes and locale keys are clean.

Fix the remaining strings. Before committing the change, move the default-model rule into the catalog, keep a pending local state in the picker, refetch on a key revision, and share the kind switch.

## Controls that already hold

| Control | Where it is enforced |
| --- | --- |
| Only the core builds a `Command`; the order is fixed | `internal/command`; the registry test walks every registered tool |
| Confirm by default; a bad policy fails closed | `policy.DefaultLevel`; `Resolve` treats an unknown level as forbidden |
| After an untrusted result, side effects ask and grants are ignored | `policy.Resolve`; `execute.go` `confirm` |
| Taint is sticky, persisted with `MAX()`, and set even on failure | `agent.go`; `sqlite/conversations.go`; `execute.go` step 9 |
| MCP and plugin tools are SideEffect + Untrusted by decision of the core | `mcpclient/handler.go`; `plugins/host/host.go` |
| `email.send` is once-only, confirm, with account and threading fixed | `email/send.go`; `command/schema.go` |
| The journal keeps a hash of the arguments, warning codes only, and fails the call if it cannot write | `execute.go` `record`, `digest`, `warnings` |
| Every files tool goes through `fsguard`; delete removes only files and empty folders | `modules/files`; `fsguard.go` |
| Downloaded files read by a tool are untrusted | `files/download.go` (Downloads, quarantine, Zone.Identifier, xdg origin) |
| The knowledge index covers only user-chosen sources and its results are untrusted | `knowledge/indexer.go`; `knowledge/search.go` |
| Email transport is TLS only, with verified certificates and CRLF refused | `email/smtp`, `email/imap`, `compose` |
| OAuth uses PKCE S256, a constant-time state check, and a loopback listener | `email/oauth` |
| Mail-app automation passes data as argv or stdin, never to a shell | `mailapp/osascript.go`, `powershell.go` |
| The email reading view is a sandboxed iframe with a strict CSP and DOMPurify | `features/email/components/SafeHtml.tsx`, `model/sanitize.ts`, `model/srcdoc.ts` |
| Markdown renders no raw HTML, loads no remote images, and opens links outside the webview | `shared/ui/markdown/Markdown.tsx` |
| Attachments are served by id with a detected type, `nosniff`, and a sandbox CSP | `wails/attachmentassets.go` |
| Model and runtime downloads are pinned by SHA-256 and size, and unpinned assets are refused | `embedmodel`, `llamaserver/runtime.go`, `whispercpp` |
| llama-server listens on loopback with a random key; subprocesses never use a shell | `llamaserver/server.go`; `exec.Command` everywhere |
| MCP stdio children get an allow-listed environment | `mcpclient/dial.go` |
| The Wasm sandbox has no WASI, and nested calls are limited to the accepted tools | `wasmhost`, `plugins/host` |
| Secrets are keychain references; config files are `0600`; plaintext keys are refused | `keyring`, `yamlconfig` |
| External edits to `config.yaml` wait for approval | `yamlconfig` pending change |
| Production builds disable devtools | `-tags production` in `build/*/Taskfile.yml` |
| The UI receives error codes, not Go text | `internal/errcode`; every service bound with the error marshaller |
| Hexagonal and feature boundaries are a CI failure | depguard; `kleia/feature-boundaries`; `no-literal-ui-text` |
| Coverage floors are unchanged | `GO_COVERAGE_MIN: 85`; frontend 70 on every metric |

## What is actually built

| Piece | State | Note |
| --- | --- | --- |
| Command, policy, registry, journal | Shipped and tested | Non-bypass test walks every registered tool |
| `fsguard` | Shipped and tested | Wired into every files tool, knowledge sources and attachment picks |
| Files module | Shipped and tested | Read, search, create and move automatic; delete confirms |
| Email: IMAP/SMTP, Gmail, Outlook, Apple Mail, classic Outlook | Shipped and tested | Read automatic and untrusted; send once-only |
| Notes, tasks, memory | Shipped and tested | Automatic writes, trusted output (K-4) |
| Web search (Tavily) | Shipped and tested | SideEffect + Untrusted |
| MCP client | Shipped and tested | Effects fixed by the core; prefix and description gaps (K-8) |
| Wasm plugin host and installer | Shipped and tested | Only the plugin just accepted runs; enabled plugins are not started at launch |
| Plugin catalog, devkit, native host | Package comment only | `doc.go` only |
| Skills | Shipped and tested | Import reviewed and disabled; loading an imported skill taints |
| Semantic search (knowledge) | Shipped and tested | Local embedder by default |
| Attachments and document extraction | Shipped and tested | Never taints (K-1) |
| Transcription and dictation | Shipped | Unpinned whisper and ffmpeg assets are refused, so the download fails closed |
| Incognito | Shipped and tested | Gaps in K-10 |
| Conversation summarizer | Written, not wired | Only the document summarizer is composed |
| Schedules, job queue | Plan only | `schedules.md`, `queues-cron-cache.md`; see K-12 |

## Before the next risky change

**Before plugin UI or generated UIs render in the app (K-3, K-15).** Take Go-only methods off bound services, add native confirmations for process starts, folder grants, provider URL changes and policy loosening, set a CSP, and give rendered content its own origin.

**Before the next release with email on (K-1, K-2, K-4, K-5).** Taint downloaded attachments. Drop session scope for side effects, or bind it to the arguments. Carry a taint bit on stored items. Add the sensitive-path list to `fsguard`. Together these close the path from an injected document to an automatic change on disk.

**Before plugins are started at launch or a catalog ships (K-6, K-7, K-8).** Share contamination across nested plugin calls. Run only the verified installed copy, and never class an unsigned archive as accepted. Reserve built-in MCP ids and apply default rules to built-in commands only.

**Before schedules (K-12).** Store the creating conversation's taint on the schedule, and ignore session grants when no one is watching.

**For privacy (K-9, K-10, K-11).** Derive "Local" from the address. Close the incognito leaks. Decide encryption at rest now that the database holds mail.

**Keep as they are.** Confirm by default and fail-closed policy. Core-fixed effects for MCP and plugins. `email.send` once-only with fixed fields. The email sandbox and the Markdown path. Pinned downloads. Keychain references. The pending-approval gate on external config edits. The boundaries in CI. The contamination rule itself is right; the work is to make more things trigger it.

## Scope

**Read:**

- the command kernel, policy, registry and agent loop;
- every module under `internal/modules`;
- the adapters for SQLite, keyring, yamlconfig, attachments, docextract, llama-server, whisper, embedder, MCP, Wasm, notes and skills;
- the plugin host, installer and signing;
- the Wails services and the composition root;
- the frontend Markdown, email view, attachments, settings and model picker;
- ADR 0030 and the schedule and queue designs;
- the uncommitted provider-models diff.

**Method:** four parallel reviewers, one per axis group. Each High finding, and each Medium finding on the kernel, was checked again against the code before writing.

**Left out:**

- worktrees under `.claude`;
- the landing page;
- platform build scripts beyond the production tags;
- the Windows-only code paths, read but not run;
- packaged-binary behaviour (devtools, keychain ACLs, child reaping), which was inferred, not observed.
