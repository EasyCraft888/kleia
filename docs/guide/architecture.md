# Architecture

Kleia est une application de bureau Wails v3 : un backend Go et une interface
React en TypeScript strict, servie dans le WebView natif du système.

Cette page donne la vue d'ensemble. Le détail est dans les
[spécifications fonctionnelles](../conception/specifications.md) et les
raisons de chaque choix dans les [ADR](../adr/README.md).

## Backend hexagonal

Le domaine (boucle de l'agent, conversations, politique de validation,
résumés) ne connaît que les ports. Les adaptateurs et les modules implémentent
ces ports ; seul `cmd/assistant` les assemble.

```mermaid
flowchart LR
  subgraph racine["cmd/assistant (composition)"]
  end

  subgraph coeur["Cœur"]
    domain["internal/domain<br/>agent · conversation · policy · summary"]
    ports["internal/ports<br/>LLM · Approver · ConversationStore<br/>Journal · Secrets · Config · Notifier<br/>Questioner · Usage · WebSearch · Memory<br/>ToolRunHistory · NoteStore · Embedder<br/>KnowledgeIndex<br/>Incognito"]
    noyau["internal/command · internal/registry<br/>noyau de sécurité"]
  end

  subgraph impl["Implémentations"]
    adapters["internal/adapters<br/>wails · sqlite · keyring · yamlconfig<br/>wasmhost · nativehost · mcpclient<br/>notesfs"]
    modules["internal/modules<br/>todo · notes · files · email · websearch · memory<br/>providers (anthropic, openai)"]
    plugins["internal/plugins<br/>catalog · installer · signing · lifecycle"]
  end

  domain --> ports
  noyau --> ports
  adapters -. implémentent .-> ports
  modules -. implémentent .-> ports
  racine --> domain
  racine --> adapters
  racine --> modules
  racine --> plugins
```

Ces frontières sont imposées par depguard dans `.golangci.yml` :

| Paquets | Ne peuvent pas importer |
| --- | --- |
| `internal/domain` | adaptateurs, modules, plugins, Wails |
| `internal/ports`, `internal/command`, `internal/registry`, `internal/fsguard`, `internal/appdirs` | adaptateurs, modules, plugins, Wails |

Un import interdit fait échouer `task lint`, donc la CI.

## Outils locaux, modèle distant

Le modèle n'exécute rien : il reçoit la liste des outils et répond par une
demande d'appel. Chaque demande traverse le noyau de sécurité avant d'être
exécutée localement.

```mermaid
sequenceDiagram
  participant U as Utilisateur
  participant A as Boucle de l'agent
  participant L as Port LLM
  participant P as Politique
  participant C as Command
  U->>A: message
  loop jusqu'à une réponse texte ou la limite de tours
    A->>L: historique + outils disponibles
    L-->>A: demande d'appel d'outil
    A->>P: automatique, à confirmer ou interdit ?
    P-->>A: décision (Approver si à confirmer)
    A->>C: exécution validée contre le schéma
    C-->>A: résultat (journalisé)
  end
  A-->>U: réponse
```

Between the policy and the approval, a handler that implements
`command.Preparer` completes its arguments (`email.send` fills in the only
enabled account), so the approval window shows what will really run; the
prepared arguments are revalidated against the schema. A forbidden tool is
never prepared. The preparation is read-only: settings and secrets, plus
at most one bounded lookup through a module's read port — a reply's
`email.send` reads the original's headers once, within
`email.ReplyLookupTimeout` (15 s), to write its threading
([ADR 0026](../adr/0026-reply-threading.md)). A tool may also restrict its
approvals to "once" (`Spec.OnceOnly`): no "for this session" grant ever
covers it ([ADR 0021](../adr/0021-tool-preparation.md)).

The preparation may also return details the window shows beside the
arguments (`Prepared.Details`, carried by `ApprovalRequest.Details`: the
sender address of an email draft, the original a reply answers); they are
neither run nor journaled. The user may edit the arguments before
approving: the edited ones are revalidated against the schema, and a tool
may declare top-level arguments the user cannot change (`Spec.Fixed`;
`email.send` fixes `account`, `inReplyTo` and `thread`) — an
approval that changes one is refused with `invalid_args` and nothing runs.
When the tool ran with arguments that differ in value from the proposal,
the Command marks the result `Edited` and the model is told, with the
arguments the tool ran with ([ADR 0023](../adr/0023-edited-arguments-reported-to-the-model.md)),
minus the fixed ones its call did not hold, which `Prepare` filled in
([ADR 0026](../adr/0026-reply-threading.md)).

The journal step records metadata only
([ADR 0025](../adr/0025-tool-warnings-in-the-journal.md)): `ArgsDigest` is
`sha256:` and the hex SHA-256 of the executed arguments in canonical JSON,
never their content, and a successful call keeps the warning codes its
handler returned (`command.Output.Warnings`, `<module>.<code>`; anything
else becomes `command.invalid_warning`). The core does not add the warnings
to the model's text: the handler's own result tells it.

The email module reads through `email.Mailbox` (`List`, `Search`, `Get`,
and `Headers`, what a reply needs of its original: sender, subject, date
and ids, never the body), which never changes the server, sends through
`email.Sender`, and saves the copy of what it sent
through `email.SentFolder`, the only port that writes to a mailbox
([ADR 0024](../adr/0024-sent-copy.md)). Every outgoing message is
rendered once by `email/compose` (`compose.Render`: the message as sent,
its copy with the `Bcc` header, and its `Message-ID`), shared by the
sending adapters; `email.Receipt.Copy` is that copy. SMTP submits the
message without `Bcc`, its recipients in the envelope; the Gmail and the
Outlook adapters submit the copy, because their API takes the recipients
from the headers and removes `Bcc` before delivery. `email.send` saves it
after a successful send, within `min(20 s, tool deadline − 2 s)`, unless
the account's `smtp.savesSentCopy` says the server keeps its own; a failed
copy keeps the call a success, tells the model `sentCopy: failed` with the
reason, and journals `email.sent_copy_failed`.

An account kind maps to its adapters in `email.Deps`, by kind:
`imap_smtp` reads with the IMAP adapter and sends with the SMTP one;
`gmail` does both through the Gmail REST API (`email/gmail`), with no copy
saved, since Gmail files what it sends. A Gmail account carries
`email.Account.OAuth` (its client ID and the keychain references of its
client secret and refresh token): `email/oauth` signs it in in the system
browser (loopback redirect, PKCE) and hands out its access tokens, cached
in memory by `cmd/assistant`'s one `oauth.Cache`, renewed with the refresh
token read from the keychain on every call, a replaced one written back
([ADR 0027](../adr/0027-oauth-sign-in-for-mail-providers.md)).
`outlook` does both through Microsoft Graph v1.0 (`email/outlook`), with no
copy saved either, since Exchange files what it sends in Sent Items: a
public client of the user's own Microsoft Entra app (a client ID and a
tenant, `common` by default, no client secret), signed in by the same
`email/oauth` on the Microsoft identity platform (`oauth.Microsoft`,
loopback redirect to `localhost`), which rotates the refresh token on
every renewal. Every Graph request asks for immutable ids; a message is
read as HTML, its text derived with `email.HTMLText`; a reply is given to
`sendMail` as MIME, the only form that keeps `In-Reply-To` and
`References`. Graph gives the 100 matches of a text search it ranks
first by relevance, sorted newest first by the adapter, and cannot search
by read state: an unread-only search keeps the unread messages among the
100 most recent matches. The adapter says whenever Graph gave all 100
through `email.LimitedSearch`;
`email.search` then lists the account in its result's `limits`
(`[{account, searchedRecent}]`).
`apple_mail` does both through Apple Mail (`email/mailapp`,
[ADR 0029](../adr/0029-mail-app-automation.md)), with no copy saved: Mail
files what it sends. An account carries `email.Account.App`, the id Mail
gives the account, and no secret. The adapter reaches the app through a
`mailapp.Bridge` that runs a closed set of scripts embedded in the binary,
given their arguments as one JSON document, never as script text:
`mailapp.OSAScript` runs the JXA scripts with `/usr/bin/osascript`, the
JSON as one argument of the command line. A kind is the set of its
scripts on one JSON contract and the form of its message ids.
`outlook_classic` does the same through classic Outlook on Windows, its
COM object model driven by PowerShell scripts (`scripts/outlook/*.ps1`):
`mailapp.PowerShell` runs `powershell.exe -NoProfile -NonInteractive
-ExecutionPolicy Bypass -File <private copy>` from the Windows directory
the system gives (never `PATH`), without a console window, the JSON on its
standard input. The account is stored by the StoreID of its delivery
store (hexadecimal, up to 4096 digits: that of a data file holds its
path), a message id is its EntryID (`{e}`), a search restricts the inbox
with a DASL filter whose values are quoted literals, a reply goes through
`MailItem.Reply()` to the original found by `PR_INTERNET_MESSAGE_ID`.
`mailapp.Detect` tells which kinds are available on this computer, from
the OS and where the app is installed (Mail.app), or its COM class
registered (`HKCR\Outlook.Application\CLSID`, read with
`golang.org/x/sys/windows/registry` in the package's only Windows file),
without asking the app; `cmd/assistant`
gives it to `email.Deps.Available`, the settings offer only the kinds
available for a new account (`AccountKindView.Available`), and an account
of a kind not available fails with `email.app_unavailable`. A search scans
the 500 most recent messages of the mailbox and says so through
`email.LimitedSearch` when the mailbox holds more; a reply goes through the
app's own reply to the original found by its Message-ID; a permission
refused by macOS or in Outlook's programmatic-access warning, the app gone
and the account removed from the app have their own codes (`email.automation_denied`, `email.app_unavailable`,
`email.app_account_missing`).

The security core governs the tool calls the model initiates. A module's
panel is the user's own act: it reads through the module's use case
(`email.Inbox` for the Emails panel, bound as `wails.EmailService`), outside
the security core — no policy, no journal, no contamination of a
conversation. The email HTML it shows is rendered sandboxed
([ADR 0022](../adr/0022-untrusted-email-html.md)).

Voir [Boucle de l'agent](../conception/specifications.md#boucle-de-l-agent)
et l'[ADR 0005 – Modèle Command](../adr/0005-modele-command.md).

## Files module

`internal/modules/files` provides `files.search` (by name and/or content),
`files.read` (a text file, capped, binary refused), `files.create`,
`files.move` and `files.delete`. Every path goes through
`internal/fsguard`, built on each call from the allowed folders of the
current settings plus the protected zones of `appdirs.Dirs.Protected()`: a
change in the settings applies at once. The search never descends into a
protected zone and never follows a symbolic link to a folder.

The write tools check every path with `fsguard.Write`, which also refuses a
folder that contains a protected zone; a move checks both ends. A file is
written to a temporary file of the same folder, synced, then renamed, so it
is never half-written. A move or a deletion applies to the entry the path
names (a link itself, not its target) and never to an allowed folder itself.
`files.delete` removes files and empty folders only, after checking every
path (all or nothing), and declares the `files` view of the validation
dialog. The module's default levels (`files.Defaults()`: deletion "to
confirm", the rest automatic) are added by `corePolicy` in `cmd/assistant`
under the user's rules, which win.

A downloaded file (macOS `com.apple.quarantine`, Windows `Zone.Identifier`,
Linux `user.xdg.origin.url`, or a file under the user's Downloads folder) is
external content: the tool sets `Output.External` and the `Command` marks the
result untrusted ([ADR 0012](../adr/0012-handler-raises-untrusted-mark.md)).

## Tasks module

`internal/modules/todo` provides `tasks.add`, `tasks.list`, `tasks.update`,
`tasks.complete` and `tasks.delete`. The tasks live in one Markdown file,
`tasks.md` in `appdirs.Dirs.Data` (the composition root passes the path in
`todo.Deps`), readable and editable by hand, one task per line:
`- [ ] Title <!-- id=t7 due=2026-11-30 priority=high -->` (`[x]` when done;
`due` omitted when absent, `priority` when normal; unknown keys kept). Lines
that are not tasks are kept verbatim and in place; a hand-written task line
without the comment gets a fresh id. The comment is the last one of the
line, so a title may contain `<!--`.

Nothing else is stored: every operation rereads the file (a hand edit is
always seen), under a mutex shared by the five tools, and a change writes the
whole file through a temporary file of the same folder, synced, then renamed
(the module's own helper: modules do not import each other). Ids are `t<n>`,
the next one being the highest of the file plus one, so deleting the task of
the highest id lets it be reused. `tasks.list` is read-only, the others have
side effects; all are trusted, and `todo.Defaults()` makes them automatic
under the user's rules (a tainted conversation still asks, in the core).
`Output.Data` is a `todo.Task`, `{tasks: []Task}` for the list and `{id}` for
a deletion.

The tools and the tasks view of the interface share one `todo.Store`
(validation included), created by the composition root:
`store.Handlers()` are the tools, `TasksService` (`internal/adapters/wails`:
`List(status)`, `Add(Draft)`, `SetDone(id, done)`, `Update(id, Patch)`,
`Delete(id)`) is the view. A click is a direct action of the user: no agent,
no `Command`, no journal. Its refusals are error codes (`tasks.not_found`,
`tasks.invalid`). After every successful write, by a tool or by the view,
the store calls `todo.Deps.Changed`, which the composition root turns into
the `tasks:changed` event: every mounted tasks view refetches, and also when
the window gets the focus back (a hand edit of the file).

The interface previews a file the user clicks through `FilesService.Preview`
(`internal/adapters/wails`), built on the module's `files.Deps.Preview`: the
same guard and size cap as `files.read`, text only. It is a direct action of
the user, outside the agent loop: nothing reaches the model and nothing is
journaled. Its refusals are error codes (`files.no_folder`,
`files.outside_folders`, `files.protected_zone`, `files.not_found`,
`files.not_text`).

## Notes module

`internal/modules/notes` provides `notes.create` (`title`, `content`),
`notes.read` (`id`), `notes.update` (`id`, `title?`, and `content` to
replace the body or `append` to add a paragraph, not both), `notes.search`
(`query`, `limit`) and `notes.list` (`limit`, most recently updated first).
The tools depend on the `ports.NoteStore` port only (`Create`, `Get`,
`Update`, `List`, `Search`; domain types `ports.Note` and `ports.NoteHit`;
refusals `ports.ErrNoteNotFound` and `ports.ErrNoteInvalid`, the latter
turned into `command.ErrInvalidArgs`, and `ports.ErrNoteConflict` for a
conditional update, see below): an encrypted store or a notes app of
the system is another adapter, and no tool changes. Reads are `ReadOnly`,
writes `SideEffect`, all `Trusted`; `notes.Defaults()` makes them automatic
under the user's rules (a tainted conversation still asks, in the core).
`Output.Data` is a `notes.Summary` (`id`, `title`, `created`, `updated`)
for a write, a `notes.Note` (summary plus `body`) for a read,
`{notes: []Summary}` for the list and `{hits: []Hit}` (summary plus
`snippet`) for a search. `notes.Deps.Changed` is called after every
successful write.

The tools and the notes view of the interface share one `NoteStore`,
created by the composition root. `NotesService` (`internal/adapters/wails`:
`List()`, `Search(query)`, `Get(id)`, `Create(title, body)`,
`Update(id, title?, body?, base)`) is the view; it returns the module's
data types (`notes.Summary`, `notes.Note`, `notes.Hit`). Opening or saving
a note is a direct action of the user: no agent, no `Command`, no journal.
Its refusals are error codes (`notes.not_found` with the `id`,
`notes.invalid`, `notes.conflict` with the `id`). After every successful
write, by a tool or by the view, the composition root emits `notes:changed`:
every mounted notes view refetches, and also when the window gets the focus
back (a hand edit of a file).

A save of the editor is conditional: `base` is the `updated` date of the
note the editor loaded, passed to the store as `ports.NoteUpdate.IfUpdated`.
The store compares it with the note's current date and writes in the same
step, under its mutex; a different date is `ports.ErrNoteConflict` and
nothing is written. The tools never set it. For a date to name one version
of a note, every write gives the note a later `updated` than it had: now, or
one second after the previous date when now is not after it (the dates have
whole seconds). A hand edit that leaves the `updated` line alone is not
detected.

The first adapter, `internal/adapters/notesfs`, keeps one Markdown file per
note in `notes/` under `appdirs.Dirs.Data` (a protected zone of the files
module). A file is a YAML front matter (`id`, `title`, `created`,
`updated`, RFC 3339) then the body, byte for byte; other front matter keys
are kept in place on a rewrite. The file is named after the title at
creation (lowercase ASCII slug, `-2`, `-3`… on collision) and never renamed:
the id is the identity. Ids are `n` and 8 base32 characters drawn at random,
checked against the folder. A Markdown file without front matter (or with
an unreadable one) is a note too: its title is its first `# ` heading or its
file name, its id is derived from its file name, and it gets a front matter
on its next write. Nothing else is stored: every call rereads the folder
under the store's mutex, and a write goes through a temporary file of the
same folder, synced, then renamed. The clock and the source of the ids are
injectable (`notesfs.Deps`).

## MCP client

`internal/adapters/mcpclient` connects the MCP servers of the settings
(`mcp.servers`) with the official Go SDK
([ADR 0013](../adr/0013-mcp-client.md)): a local program over stdio (a
privileged plugin, ADR 0003) or a remote server over Streamable HTTP. The
composition root starts its `Manager` after the registry and stops it on
shutdown.

- Each server is a supervised connection: handshake, `tools/list`, then it
  waits for the end of the connection or `tools/list_changed`. A failure to
  start (`mcp.start_failed`), to answer (`mcp.handshake_failed`) or a lost
  connection (`mcp.crashed`) removes its tools and retries after 1 s,
  doubled up to 60 s (`mcpclient.Backoff`, clock injectable). The other
  servers are not touched.
- Each tool is a `command.Handler` named `<server>.<tool>` (tool name
  lowercased, other characters than `a-z0-9_` replaced by `_`), whose schema
  is the server's `inputSchema`. A tool the core cannot wrap is skipped
  with `mcp.invalid_schema`, a duplicate name with `mcp.name_collision`;
  a server whose id is a module's prefix is refused and never touches it.
  A list change replaces the server's tools (`UnregisterPrefix` then
  `Register`); a call in flight keeps its Command.
- Every MCP tool is `SideEffect` + `Untrusted`, with no default rule: it
  asks the user until a rule says otherwise, and its result taints the
  conversation. The handler's context carries the Command's time limit and
  the user's stop; the SDK cancels the request on the server.
- Output: the text contents joined, other contents summarised (`[image]`),
  the structured content as `Output.Data`; `isError` fails with the
  server's text.
- A local program gets its own variables and a short list of Kleia's
  (`PATH`, `HOME`, locale…), never the rest of the environment.
- Secret variables and headers are `secret: true` in the YAML, their values
  in the keychain under `mcp/<server>/<env|header>/<name in lowercase>`.

`MCPService` (`internal/adapters/wails`: `List()`, `Add(draft)`,
`SetEnabled(id, enabled)`, `Remove(id)`) is the "MCP servers" section of
the settings: each change is saved and applied at once (`Manager.Apply`
restarts the changed servers only), and every status change emits
`mcp:changed`. Its refusals are codes (`mcp.invalid_server` with the
`field`, `mcp.duplicate_server`, `mcp.unknown_server`,
`mcp.missing_secret`, `settings.keychain_unavailable`).

## Semantic search

Epic E16 lets the assistant search the user's files by meaning
([ADR 0014](../adr/0014-local-semantic-search.md)).

`ports.Embedder` turns a batch of texts into vectors: `Embed(ctx, purpose,
texts)` returns one vector per text, in order, and `Model()` names the model
and the size of its vectors. The purpose (`EmbedDocument` or `EmbedQuery`)
lets an embedder add the model's query or document prompt. Failures are
the port's sentinels (`ErrEmbeddingUnavailable`, `ErrEmbeddingUnauthorized`,
`ErrEmbeddingRateLimited`, `ErrEmbeddingMismatch`), tested with
`errors.Is`. Vectors of two models are never compared: a change of model
means a full reindex.

`internal/ports/embeddertest` is the deterministic fake of the tests: a
normalised bag of hashed words (lowercased, accents removed), so texts that
share words are close and a search over fake vectors behaves like a crude
semantic search.

`ports.KnowledgeIndex` keeps the chunks of the indexed sources and their
vectors. A source is a `KnowledgeRef` (kind `file` and an absolute path
today; notes, emails and memories later) with the fingerprint of its
content. `Upsert` replaces every chunk of a source in one transaction,
`Forget` removes them, `Sources` lists them with their chunk counts, and
`Search` returns the best chunks of a query (text and/or vector).

`internal/adapters/sqlite` implements it in its own database,
`appdirs.Dirs.Knowledge` (`knowledge.db` in the data folder), opened by
`OpenKnowledge` with its own versioned migrations:

- `knowledge_sources` and `knowledge_chunks` (text, position, model and
  dimensions of the vector); `knowledge_fts`, an FTS5 index with the
  tokenizer of the conversation search (`unicode61 remove_diacritics 2`);
- `chunks_vec`, a sqlite-vec `vec0` table of `int8` vectors (quantised from
  unit float32 vectors, `vec_quantize_int8(…, 'unit')`). Its size depends on
  the model, so `SetModel` creates it: a new model empties the index and
  returns `rebuild = true`. Vectors of another size are refused with
  `ports.ErrKnowledgeModelMismatch`;
- a search takes up to four times the limit (at least 20) from the vector
  search and from BM25, then merges them with Reciprocal Rank Fusion
  (k = 60). The keyword query is built from the words of the input, each one
  quoted and joined with `OR`: the FTS5 syntax of the input is never
  interpreted.

The knowledge index and `appdirs.Dirs.Models` (the downloaded models) are
protected zones.

### Embedded llama-server

`internal/adapters/llamaserver` runs the local embedding engine,
`llama-server` from llama.cpp, pinned to build `b12620` (`Build`,
`Releases`).

- **Payload.** `task llama:fetch` (a dependency of `task build`) runs
  `tools/fetchllama` for the target: it downloads the official CPU archive
  (cached in the user's cache folder), checks its SHA-256, and `Pack` keeps
  `llama-server`, its shared libraries (the `ggml-cpu-*` backends included,
  loaded at run time) and the license. It writes
  `payload/<goos>_<goarch>/runtime.tar.gz` and `manifest.json` (SHA-256 of
  every file, symbolic links), ignored by git and embedded by the
  `payload_<goos>_<goarch>.go` file of the target. A build without them
  compiles: `Install` then returns `ErrRuntimeMissing`.
- **Installation.** `Install(Payload(), dataDir/runtime)` extracts the
  archive into `runtime/<build>/` through a temporary folder renamed once
  every file matches the manifest; it runs before each start, so a modified
  file is extracted again.
- **Lifecycle.** `Server.Acquire` starts the server on the first request and
  returns its `Endpoint`; the last `release` arms the idle delay
  (`DefaultIdleTimeout`, one minute), after which the process stops. The
  server listens on `127.0.0.1` on a free port, with `--offline`
  `--embeddings` `--no-webui`; its random key goes through `LLAMA_API_KEY`,
  never the command line, and it gets only a few variables of Kleia's
  environment. Ready means `/health` answers 200 (503 while the model loads),
  within `StartTimeout`. A process that exited is noticed on the next
  `Acquire`, which starts a new one.
- **No orphan.** On macOS and Linux the server runs under a supervisor:
  Kleia's own executable re-run in supervisor mode (`RunSupervisorIfAsked`,
  first call of `main`), which kills the server as soon as its parent
  changes (Kleia is gone, crash included) and forwards a stop. Both are in
  their own process group, killed together after a 5 s grace. On Windows the
  server is put in a job object with `KILL_ON_JOB_CLOSE`.
- **Tests** run `llamaservertest/fakeserver`, a fake with the same flags,
  `/health` and `/v1/embeddings` (vectors of `embeddertest`), never the real
  binary.
- **Six targets.** `cmd/llamacheck` is the smallest program that embeds the
  runtime, in pure Go: `task llama:targets` fetches the payload of each of
  the six targets, cross-compiles llamacheck for it and checks the
  executable embeds that payload (`fetchllama -verify`). On a real machine,
  `llamacheck -models <dir>` downloads the pinned model, extracts the
  runtime, starts the server and embeds two sentences; the tag `llamareal`
  (`TestRealServer`, `KLEIA_TEST_MODEL`) does the same as a Go test. CI runs
  the first in the `llama-targets` job and the others in `embedded-runtime`,
  on every runner GitHub offers (Linux, macOS and Windows, x64 and arm64).

#### Signing the embedded runtime (for E12)

- **macOS.** The official binaries carry an ad-hoc signature, enough for
  arm64. Kleia writes the extracted files itself, so they have no
  quarantine attribute and Gatekeeper does not check them; the first start
  of a newly extracted executable takes a few more seconds (a one-time scan).
  The runtime is data inside Kleia's executable (a `tar.gz` in a Go
  variable), not code of the bundle, so notarizing Kleia does not need it to
  be signed. A hardened runtime does not limit a child process: library
  validation applies to the libraries Kleia loads itself, not to the
  server's. Nothing is required; signing the extracted files with Kleia's
  Developer ID would only remove the one-time scan.
- **Windows.** SmartScreen checks files that carry a Mark of the Web and are
  opened from the shell; a file Kleia writes and starts carries none.
  Antivirus software, however, may flag an unsigned executable written then
  started by an application. E12-2 should sign `llama-server.exe` and its
  DLLs with Kleia's certificate in the release pipeline, between
  `fetchllama` and `Pack` (the manifest's SHA-256 is computed after the
  signature), and test the result against Defender.
- **Linux.** Nothing to sign.

### Embedding model

`internal/adapters/embedmodel` downloads the local model on first use.
`embedmodel.Granite` pins it in the code: the Q8_0 GGUF of
`granite-embedding-311m-multilingual-r2` at a fixed Hugging Face revision,
its SHA-256 and size, 768 dimensions, no prefix.

`Downloader.Ensure` returns the path of the model in `appdirs.Dirs.Models`:

- a missing file is downloaded into `<file>.part`; a `.part` left by an
  interruption is resumed with a `Range` request (a server that answers 200
  instead restarts from the start), and progress (`Done`/`Total`) is
  reported to the caller as bytes arrive;
- the file is moved into place only once its SHA-256 matches; a mismatch
  deletes it (`ErrCorrupted`), a network failure or a non-2xx status is
  `ErrUnavailable`;
- a file in place is checked once per `Downloader`; one that does not match
  is deleted and downloaded again. A partial or corrupted file is never
  used;
- the download runs under its own context, shared by every caller of
  `Ensure` for that file: each waits with its own `ctx` and returns when it
  ends; the download stops only once every caller left, and the next
  `Ensure` resumes it. A response that sends nothing for `DefaultIdleTimeout`
  (60 s) fails with `ErrUnavailable`, and the next `Ensure` resumes from the
  `.part`.

Tests serve the file locally (`embedmodeltest`); the real download is the
`@reseau` scenario.

### Embedders

`internal/adapters/embedder` implements `ports.Embedder` twice over one
`Client` of the OpenAI-compatible `/v1/embeddings` endpoint: batches of 32
texts, vectors put back in the order of their `index` and scaled to unit
length (the index quantises unit vectors), a count or a size other than the
model's failing with `ErrEmbeddingMismatch`, 401/403 →
`ErrEmbeddingUnauthorized`, 429 → `ErrEmbeddingRateLimited`, anything else →
`ErrEmbeddingUnavailable`.

- `Local` is the default and needs no configuration: on the first `Embed`
  it downloads the model (`embedmodel.Downloader`, progress reported), then
  builds a `llamaserver.Server` on it (`--model`, a batch large enough for a
  chunk, `--pooling` when the model says so) and adds the model's query or
  document prompt. A build without the runtime fails with
  `ErrRuntimeMissing`, a failed download with `ErrModelDownload`; both are
  also `ErrEmbeddingUnavailable`. No lock is held across the download:
  `Running` and `Close` do not wait for it, and `Close` ends the calls in
  progress, after which `Embed` fails with `llamaserver.ErrClosed`.
- `Provider` calls an `openai` provider of the settings (OpenAI,
  OpenRouter, LM Studio, Ollama), its key read from `ports.Secrets` at each
  request. Its model is named `<provider>/<model>`: the same model name on
  two providers is two models for the index.
- `Select(choice, providers, local, …)` returns the local embedder for the
  zero `Choice`, else the provider it names (`settings.unknown_provider`
  when it is gone).
- `Code(err)` maps a failure to its code (`knowledge.runtime_missing`,
  `knowledge.model_download_failed`, `knowledge.embedder_unauthorized`,
  `knowledge.embedder_rate_limited`, `knowledge.embedder_unavailable`); the
  Wails classification uses it.

Real responses of `llama-server` (the same protocol as the providers, no
billed request) are recorded in `testdata/recorded` and replayed.

### Indexer

The user's choices are `ports.Settings.Knowledge` (`knowledge` in the YAML
file): `Sources` (absolute files and folders), `Embedder` (a provider, a
model and its dimensions; zero is local) and `IdleSeconds`.

`internal/modules/knowledge` runs the `Indexer`. A pass:

1. gets the embedder of the settings (`Deps.Embedder`; a provider no longer
   in the settings fails the pass instead of switching models) and calls
   `SetModel`: a new model empties the index, so everything is embedded
   again;
2. lists the `.md`, `.markdown`, `.txt` and `.text` files of the sources
   through a guard whose allowed roots are the sources and whose protected
   zones are the application's (`fsguard`): Kleia's folders inside a source
   are skipped, so are hidden folders, and a link cannot lead outside;
3. forgets first every indexed file no longer listed (deleted, or in a
   source the user removed), and a file that became too large or binary;
4. embeds, in batches of 16 chunks, each file whose SHA-256 differs from the
   fingerprint in the index, and stores it at once (`Upsert`): a pass
   stopped by a restart resumes with the files left.

`Chunk` keeps paragraphs together up to 1,200 characters, starts a chunk at
each Markdown heading and cuts a longer paragraph at a space. Every change
of `Progress` (`idle`, `indexing` with the current file, `failed` with an
error code) is emitted as `knowledge:progress`; the model download as
`knowledge:model`. `Start` runs a pass at once, then on `Trigger` (every
change of the settings) or every five minutes. `Trigger` cancels the running
pass, which read the old settings: a removed source is not read further and
nothing more is sent to an embedder the user left; what the old embedder
returns after the change is not stored, and the next pass starts at once. The composition root
(`cmd/assistant/knowledge.go`) assembles the index, the local embedder, the
guard's protected zones and the events, and stops the indexer before it
closes the index.

### knowledge.search

`knowledge.NewSearch` is the `knowledge.search` tool (`query`, optional
`limit` up to 20, default 5), wrapped by `Core.Wrap` and registered by the
built-in catalog as the `knowledge` module, on by default. It embeds the
query (`EmbedQuery`) with the embedder of the settings and searches the
index by vector and keyword; if the query cannot be embedded, or the index
is being rebuilt for another model, it searches by keyword only and says
so. The model reads numbered passages under their file
(`1. /path/file.md (passage 2)`); `Output.Data` is `knowledge.Results`
(`query`, `results[]` with `kind`, `source`, `chunk`, `text`, `score`) for
the result view. An empty index tells the model where the user adds sources.

It is `ReadOnly` and `Untrusted`: the passages are file content anyone may
have written, so a result taints the conversation and shows the
contamination banner. `knowledge.Defaults()` makes it Automatic under the
user's rules: it reads only what the user chose to index, like `files.read`.

### Settings section

`KnowledgeService` (`internal/adapters/wails`) is the "Semantic search"
section of the settings: `Get` (the sources with their kind — folder, file
or missing — and what the index holds of each, the embedder, the
OpenAI-compatible providers and whether they are remote, the progress, the
local model and whether the build embeds the engine), `Choose` (the native
picker of files and folders, `Desktop.PickFilesAndFolders`), `AddSources`,
`RemoveSource` and `SetEmbedder`. Each change is saved to the configuration
file and asks the indexer for a pass. Its refusals are codes:
`knowledge.invalid_source` (`path`), `knowledge.invalid_embedder` (per
field), `settings.unknown_provider`.

The section of the interface (`features/settings`, `KnowledgeSection`)
follows the `knowledge:progress` and `knowledge:model` events, warns when
the chosen provider is remote, and asks to confirm a change of engine, which
reindexes everything.

## Incognito mode

[ADR 0030](../adr/0030-incognito-mode.md) amends [ADR 0005](../adr/0005-modele-command.md):
incognito may suspend the *recording* step of policy → Command → journal,
never the policy, the validation, the approval or the timeout.

`ports.Incognito` is the single place that knows whether incognito is on:
`State()` (`Active` plus the `Switches` in effect), `Activate`,
`Deactivate` and `Subscribe`. `internal/domain/incognito` implements it in
memory: the app always starts with incognito off, activation is never
written anywhere, and the switches are read from `ports.Settings.Incognito`
(`incognito: {audit_log, history, logs}` in the YAML, each `true` by
default) when incognito is turned on and frozen until it is turned off.
`ports/incognitotest` is the fake for tests.

The user acts through `IncognitoService` (`internal/adapters/wails`:
`State`, `Activate`, `Deactivate`, event `incognito:changed`). No tool is
registered for incognito: the model can neither read nor change it.

Each switch ("incognito disables this") is honoured by its own layer:

| Switch | Layer | Ticket |
|---|---|---|
| `audit_log` | audit journal (security core) | E15-2 (done) |
| `history` | conversation persistence | E15-3 (done) |
| `logs` | application logging | E15-4 (done) |

`command.Core` (`Deps.Incognito`, optional: nil means never incognito) reads
the state once per call when it records: with incognito on and `audit_log` in
effect it returns before building the journal entry, so nothing is written
and a journal failure cannot fail the call. Validation, policy, approval,
timeout and error codes are unchanged.

The logs switch (E15-4) is `internal/adapters/applog`: a `slog.Handler`
wrapping the base handler that reads `State()` on every call and discards
the record while incognito is on with `logs` in effect (the frozen switch,
never the live settings). `cmd/assistant` installs it as slog's default as
soon as the incognito instance exists and hands the same logger to the Wails
application (`wails.NewDesktop`), so Wails system messages follow it too.
On the frontend, `shared/logging` is the only writer to the console (ESLint
`no-console`); `features/incognito/api` follows the `incognito:changed` event
(and reads the state at startup) and silences it.

Usage is still recorded while incognito is on (E15-5), and there is no cost
switch: the budget needs the spending. `cost.Tracker.Record` is the single
place where it is anonymised: with `cost.WithIncognito` (the same instance as
everywhere) and incognito on, the conversation is set to "" before
`ledger.RecordUsage`; provider, model, tokens, cost and time are unchanged, and
the budget check and its notification still run. `cost.WithIncognitoConversation`
(backed by `history.IsIncognito`, true for current and discarded incognito
conversations) anonymises a late record of a turn cancelled when incognito was
turned off. SQLite is untouched: the empty key groups into one
`ConversationCost{ID: ""}`, which `wails.CostService` sends as
`incognito: true` with no id, no title and never `deleted`. Only the monthly
budget exists; there is no daily budget.

The history switch (E15-3) is `internal/domain/history`, the
`ports.ConversationStore` everything uses (sessions, the Wails services),
built in `cmd/assistant` over the SQLite store and `internal/adapters/memstore`
(an in-memory store). `Open` creates a conversation that is incognito iff
incognito is on with `history` in effect at that moment; the owner is
recorded at creation and fixed for life, so a later `Save` (the session
manager saves in a goroutine) goes where the conversation was created, not
where the mode is. Incognito conversations are never listed or searched, and
never written to SQLite. `History` also implements `ports.Incognito`:
`IncognitoService` toggles through it, and a change of mode discards the
incognito conversations (cancelling their running request through
`session.Manager.Cancel`; a late `Save` of a discarded conversation is
refused with `ErrConversationNotFound`), opens a new conversation in the new
mode and emits the `conversation:current` event with its id. A normal
conversation stays persisted as it was; nothing is persisted retroactively.

The interface (E15-6) is `frontend/src/features/incognito`: `useIncognito()`
reads `State()` and follows `incognito:changed` (through `api/incognito.ts`,
the only place that subscribes), so the indicator shows the frozen switches,
never the settings. The feature exports `IncognitoControl` (header button,
`aria-pressed`), `IncognitoIndicator` (a region that `app/` mounts through
`Shell`'s `banner` on every screen; it also puts the `incognito` class on
`<html>`, which `shared/ui/theme/theme.css` turns into tinted chrome in light
and dark), `IncognitoAnnouncer` (an always-mounted polite live region) and
`useFollowCurrentConversation`, which `App` uses to show the conversation
announced by `conversation:current`. The three switches are edited in
Settings › Incognito: `SettingsService.SaveIncognito` saves that section only
and never touches the running mode.

## Skills

A skill is a folder of instructions and text resources the assistant loads
on demand ([ADR 0017](../adr/0017-skills.md)): a `SKILL.md` whose YAML front
matter gives `name`, `description`, and optionally `version` and
`allowed-tools`, then the instructions in Markdown.

- `internal/domain/skill` is the format: `Parse` checks the files of a
  skill (names, front matter, allowed resource types, limits) and returns
  it, or an error code: `skills.invalid_name` (`name`),
  `skills.missing_manifest`, `skills.invalid_manifest` (`field`),
  `skills.invalid_file` (`path`), `skills.too_large` (`limit`, `path`). It
  reads no disk.
- `ports.SkillStore` (`List`, `Get`, `Create`, `Update`, `Delete`,
  `SetEnabled`) is the port; its refusals add `skills.not_found` and
  `skills.duplicate` (`name`).
- `internal/adapters/skillfs` keeps one folder per skill in `skills/`
  under `appdirs.Dirs.Data` (a protected zone of the files module), and
  Kleia's state (`enabled`, `origin`, `source`, `imported_at`) in
  `skills/state.json`, never in the user's `SKILL.md`. Every call rereads
  the folder; a folder that breaks the format is not listed; a folder
  without state counts as imported and disabled. A skill is written to a
  hidden temporary folder then renamed, and an update swaps the old folder
  for the new one (a new name in the manifest renames it).
- At each message, `session.Manager` lists the skills and adds
  `skill.WithIndex` to the system prompt: one line per enabled skill, its
  name and description (on one line; an imported one is marked). With no
  enabled skill the prompt is unchanged and the tool `skills.load` is hidden
  from the model (neither offered nor run).
- `skills.load` (`internal/modules/skills`, a core tool wrapped by the
  security core, `ReadOnly`, automatic by `skills.Defaults()` under the
  user's rules) returns the instructions and the resource paths of an
  enabled skill, or one resource (`resource`). Refusals are codes in the
  result: `skills.not_found`, `skills.disabled` (`name`),
  `skills.unknown_resource` (`name`, `path`). `Output.Data` is
  `{name, resource?, origin}`. The journal entry's arguments name the skill.
- Provenance: a skill created in Kleia is trusted; loading an imported one
  sets `Output.External` (ADR 0012), so the conversation is tainted and
  side-effect tools ask again. `allowed-tools` changes no rule.
- A skill invoked from the composer (`ChatService.Send(id, text, skill)`)
  is preloaded: `session.StartWithSkill` → `agent.SendWith` runs
  `skills.load` right after the user's message, before the model is
  called, with `ports.CallerUser` as the caller, and adds the call and its
  result to the history like a call of the model.
- Budget: the agent passes each tool call what remains of the model's
  context window (`skill.WithBudget`, estimated like the summary, four
  characters per token); `skills.load` refuses a text larger than that
  with `skills.context_exceeded` (`name`, `tokens`, `remaining`).
  `ports.MessageUsage.SkillTokens` records, per model call, the estimate
  of the index plus the skills loaded so far; the chat shows it in the
  usage line. Incognito mode (E15) has no special case: a load is a tool
  call like any other.

## Frontend par features

`frontend/src` est découpé en `app/` (shell et composition), `features/<nom>/`
et `shared/`. La règle ESLint `kleia/feature-boundaries`
(`frontend/eslint-rules`) fait échouer le lint sur :

- un import entre deux features ;
- un import profond dans une feature au lieu de son `index.ts` ;
- un import de `features` ou `app` depuis `shared` ;
- un accès aux bindings ou au runtime Wails hors d'un dossier `api/`.

## Error codes at the Wails boundary

The backend never sends human text to the interface. Every error that
crosses the Wails boundary is a stable code of the catalogue
`internal/errcode` with string parameters; the frontend maps it to the locale
key `errors.<code>` (`frontend/src/shared/errors`).

- A bound method returns its errors through `fail(err)`, and
  `Options.MarshalError` sends `{ "code": …, "params": { … } }` as the cause
  of the rejected call: the message itself is the code, never the Go text.
- Events carry the same payload (`AgentEvent.error`).
- `wails.Classify` gives known domain errors their code; any other error
  becomes `internal` and is logged on the Go side.
- The email errors are mapped by `email.ErrorCode(account, err)`, shared by
  every email service; in the inbox, each failing account is reported by its
  payload beside the others' messages.
- The catalogue is exported to TypeScript as the `Code` enum of the
  generated bindings. `TestCatalogueIsTranslated` fails when a code has no
  `en` or `fr` translation; an unknown code shows a generic message with the
  code and is logged.

| Error reaching the interface | Code | Parameters |
| --- | --- | --- |
| user cancellation (`context.Canceled`) | `cancelled` | |
| agent turn limit (`agent.TurnLimitError`) | `agent.turn_limit` | `max` |
| model provider failure (`agent.ErrModel`) | `model.failed` | |
| unknown conversation (`ports.ErrConversationNotFound`) | `conversation.not_found` | `id` |
| unknown memory (`ports.ErrMemoryNotFound`) | `memory.not_found` | `id` |
| unsupported interface language | `settings.unsupported_language` | `language` |
| settings rejected on save (`yamlconfig.InvalidError`) | `settings.invalid` | |
| malformed month (costs screen) | `costs.invalid_month` | `month` |
| no enabled email account (`email.ErrNoAccount`) | `email.no_account` | |
| email account not configured (`email.ErrUnknownAccount`) | `email.unknown_account` | `account` |
| mail server unreachable (`email.ErrUnreachable`) | `email.unreachable` | `account` |
| mail server refused the credentials (`email.ErrAuthFailed`) | `email.auth_failed` | `account` |
| secure connection to the mail server failed (`email.ErrTLS`) | `email.tls` | `account` |
| message gone from the server (`email.ErrMessageNotFound`) | `email.message_not_found` | |
| malformed message id or reference (`email.ErrInvalidMessageID`, `email.ErrInvalidRef`) | `email.invalid_message_id` | |
| account name outside lowercase letters, digits and `_` | `settings.account_id_invalid` | `id` |
| account name longer than 32 characters | `settings.account_id_too_long` | `id`, `max` |
| account name already taken | `settings.account_exists` | `id` |
| account edited but not configured | `settings.unknown_account` | `module`, `id` |
| account kind not declared by the module | `settings.unknown_account_kind` | `kind` |
| module whose accounts have no connection test | `settings.account_test_unsupported` | `module` |
| account of a connectable kind saved without a sign-in of its own | `settings.sign_in_required` | `id` |
| sign-in refused, or without the reading of the mail (`email.ErrSignInDenied`) | `email.sign_in_denied` | `account` |
| sign-in not completed in 5 minutes (`email.ErrSignInTimeout`) | `email.sign_in_timeout` | `account` |
| account not granted sending (`email.ErrSendNotGranted`) | `email.send_not_granted` | `account` |
| system keychain refused to store or delete a secret | `settings.keychain_unavailable` | |
| file preview refused: no allowed folder, outside them, protected zone (`fsguard`) | `files.no_folder`, `files.outside_folders`, `files.protected_zone` | |
| file preview: missing file, not a text file | `files.not_found`, `files.not_text` | |
| tasks view: unknown id (`todo.ErrUnknown`) | `tasks.not_found` | `id` |
| tasks view: invalid task or status (`command.ErrInvalidArgs`) | `tasks.invalid` | |
| notes view: unknown id (`ports.ErrNoteNotFound`) | `notes.not_found` | `id` |
| notes view: invalid title, update, query or base (`ports.ErrNoteInvalid`) | `notes.invalid` | |
| notes view: the note changed since the editor loaded it (`ports.ErrNoteConflict`) | `notes.conflict` | `id` |
| MCP server down (status of the settings) | `mcp.start_failed`, `mcp.handshake_failed`, `mcp.crashed` | `id` |
| MCP tool skipped (status of the settings) | `mcp.invalid_schema`, `mcp.name_collision`, `mcp.invalid_tool_name` | `tool` |
| MCP servers section: invalid field, duplicate or unknown id, secret without value | `mcp.invalid_server`, `mcp.duplicate_server`, `mcp.unknown_server`, `mcp.missing_secret` | `field`, `id`, `name` |
| anything else | `internal` | |

A new code is added to `internal/errcode`, to `Catalogue()` and to both
locale files.

Notifications follow the same rule: `ports.Notification` carries a code
(`ports.NotificationCodes()`) and parameters, translated by the frontend
under `notifications.code.<code>`. The native notification is written by the
frontend in the user's language and handed to `NotificationCenter.ShowNative`.

## Generated forms

Module and plugin settings, and the arguments of a tool without a dedicated
view, are forms generated from JSON Schema
([ADR 0009](../adr/0009-generated-forms-json-schema.md)).

- `internal/schemaform` checks the supported subset (refused at module load
  and tool registration with `form.unsupported_schema`), compiles the schema
  (Draft 2020-12, formats asserted) and turns validation errors into
  per-field errors `{ instancePath, keyword, params }`, carried by an error
  code (`command.invalid_arguments`, `settings.invalid_config`).
- The frontend renders them with `SchemaForm` (`shared/ui/form`): RJSF with
  ajv (`Ajv2020`), the `@rjsf/shadcn` theme with our `shared/ui` widgets.
  ajv and backend errors share the locale keys `form.error.<keyword>`.
- A secret field (`"format": "password"`) is saved to the keychain under
  `module/<id>/<pointer>`, the `/` of a nested pointer written `.`
  (`/smtp/password` → `module/<id>/smtp.password`), and never written to
  `config.yaml`.
- A module may declare account kinds
  ([ADR 0019](../adr/0019-module-accounts.md)): each account of
  `modules.<id>.accounts.<accountId>` is validated against the schema of its
  kind, and its secret field, a top-level property named with lowercase letters and
  digits, lives under `module/<id>/accounts/<accountId>/<field>`. An invalid
  account disables only itself.
- `wails.SettingsService` adds, edits and removes accounts for any module
  with account kinds (`AddAccount`, `UpdateAccount`, `DeleteAccount`).
  Saving validates the account against its kind (`module.ValidateAccount`),
  writes the typed secrets to the keychain first, then the account, secrets
  removed, to `config.yaml`: a keychain that refuses leaves the file as it
  was. An empty secret keeps the stored one. Removing deletes the secrets of
  every kind first, then the account. `AddAccount` gives the account its
  stamp ([ADR 0019](../adr/0019-module-accounts.md)); it is kept on update.
- The connection test (`TestAccount`) checks the account as typed, before
  it is saved. The module's `module.AccountTester` comes from the catalogue
  (`ModuleCatalog.Tester`, nil for a module without one); it sees the typed
  secrets through an in-memory overlay of the keychain that never writes.
  It is the user's own act, not a tool call: neither approved nor
  journaled. The email module's tester checks the reading (IMAP: login,
  `EXAMINE INBOX`) and the sending side (SMTP: `AUTH`, never `MAIL`) in
  parallel, each within `email.CheckTimeout` (20 s).
- An account kind may have a connect step
  ([ADR 0028](../adr/0028-account-connection-in-settings.md)): its
  `module.Manifest.AccountUISchemas` gives its identity field the widget
  `connect` and its token fields the widget `hidden`
  (`module.AccountConnectFields`). `ConnectAccount` validates the form as
  typed, those fields aside, and calls the module's
  `module.AccountConnector` (`ConnectorCatalog.Connector`) with the typed
  secrets; the identities it reports (address, fields filled in, secrets)
  are kept in memory under the module, the account and the kind, replaced
  by a new sign-in, dropped on Save, on `DiscardConnection` and after 10
  minutes; their secrets never reach the interface. Saving a connectable
  kind requires its configuration, secrets removed, to be a pending
  identity's, whose secrets are then saved as typed, or an existing account
  unchanged with its token stored; anything else is
  `settings.sign_in_required` and nothing is written. The connection test
  sees the pending secrets. On the frontend, `SchemaForm` takes the
  feature's extra `widgets`; the settings' `ConnectWidget` shows the
  address read-only, the sign-in button and its error, and Save stays
  disabled until signed in. The sign-in is the user's own act in the
  settings, outside the security core like the connection test; the tool
  calls on the account still go through it.
- A change of the settings reaches the module at once: the email use cases
  reread the settings on every call, and the email module's tools are
  registered and unregistered with the other built-in modules
  (`builtin.Catalog.Apply`, below).
- Built-in module labels are locale keys `modules.<id>.fields.<field>`;
  the fields of an account kind use `modules.<id>.kinds.<kind>.fields.<field>`
  and its name `modules.<id>.kinds.<kind>.label`. The help shown under a
  field, when it exists, is `<prefix>.help.<field>` beside its label
  (`modules.email.kinds.imap_smtp.fields.help.savesSentCopy`). Plugin labels
  are shown as their manifest gives them.
- Built-in modules are listed by `internal/modules/builtin`: enabling or
  disabling one in the settings registers or unregisters its tools at once
  (`Catalog.Apply`), from the next message, without a restart.

## Tool result views

A tool may return structured data for its view besides the text the model
reads ([ADR 0011](../adr/0011-structured-tool-results.md)).

- The handler fills `command.Output.Data`; the agent copies it into
  `agent.ToolCallFinished.Data` and `ports.ToolResultPart.Data`, on success
  only.
- The interface receives it as `data` on `ToolCallEvent` (live) and on
  `ChatToolCall` (reopened conversation); SQLite keeps it in the parts JSON
  under the `raw` key. Older rows have none.
- It never reaches a model: providers and the summary read
  `ToolResultPart.Content` only. The journal never records it.
- `features/chat` exposes `ResultViews`: tool name → `(data, call) =>
  ReactNode`, passed to `ChatView` as `resultViews`. `app/` registers the
  views of each feature and binds their callbacks: `fileResultViews({ onOpen
  })` (a found file opens its preview in the side panel), `taskResultViews()`,
  `noteResultViews({ onOpen })`, and `websearch.search` through
  `app/toolResults.tsx`, which needs the query of the call. Each view lives in
  its feature, validates the data first, and returns `null` when it does not
  understand it: the tool block then shows the text.
- A view may show the live state rather than the state of the call: the
  views of `features/tasks` look the tasks of the call up in one copy of the
  task list shared by every mounted tasks view (the side panel too), fetched
  again on `tasks:changed`. "Open" on a note opens it in the notes panel,
  which asks before it drops unsaved changes (a guard the shell runs before it
  closes or replaces the panel).
- The data is untrusted when the tool's output is: views render plain text,
  and only `http`/`https` links are clickable, opened in the system browser
  through the feature's `api/`.

| Tool | Data | View |
| --- | --- | --- |
| `websearch.search` | `{"results":[{"title","url","snippet"}]}` | `WebSearchResults` (`features/websearch`) |

## Organisation du dépôt

| Dossier | Rôle |
| --- | --- |
| `cmd/assistant` | racine de composition, seul endroit qui assemble les pièces |
| `internal/domain` | boucle de l'agent, conversations, politique, résumés |
| `internal/command`, `internal/registry` | noyau de sécurité : Command et registre des outils |
| `internal/ports` | interfaces des ports |
| `internal/adapters` | Wails, SQLite, keyring, YAML, Wasm, MCP… |
| `internal/modules` | modules (tâches, notes, fichiers, emails…) et fournisseurs LLM |
| `internal/plugins` | catalogue, installation, signature, cycle de vie |
| `pkg/sdk`, `sdk-ts` | SDK publics des auteurs de plugins |
| `frontend` | interface React |
| `docs` | ce site : guide, conception et ADR |
