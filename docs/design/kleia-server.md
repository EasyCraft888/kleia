# Plan: an optional Kleia server

Kleia runs as one desktop process. Nothing answers when the computer is off,
nothing fires a schedule on time, and nothing keeps a copy of the data
elsewhere. This plan lists what an optional server could offer and in which
order. It is a product plan, not yet a set of tickets. The decision it rests
on is [ADR 0045](../adr/0045-optional-kleia-server.md).

A server adds almost no capability. It adds **presence** (always on,
reachable from outside) and **durability** (a copy elsewhere).

## Rules

These rules win over every later section.

1. **Without an account, Kleia stays entirely local.** The server is opt-in.
   Every feature that exists today keeps working without it.
2. **The computer is the source of truth.** The server holds a read replica
   and a drop box. It never edits replicated data. What it captures (a note,
   a task, a message) goes into the drop box, which the desktop merges when
   it comes back, with its provenance.
3. **The user chooses what the server can read.** A source is replicated in
   readable form only when the user marks it "available remotely". The
   natural unit is the search scope of
   [E23](https://github.com/EasyCraft888/kleia/issues/289). Everything else
   reaches the server encrypted or not at all. An incognito conversation is
   never replicated.
4. **The security core is the same on the server.** Every tool call goes
   through policy, `Command` and journal
   ([ADR 0005](../adr/0005-command-model.md)). No answer is a refusal. A
   remote approval is bound to the exact arguments it showed.
5. **The server is self-hostable.** It is Kleia without a window, built from
   the same core. The official server is the managed instance of that
   binary.
6. **The official server holds no user API key.** A model run on the server
   is paid with Kleia credits. A self-hosted instance may use its owner's
   key: it is their machine. How a self-hosted instance buys credits is
   open.

## What already exists locally

| Idea | Local today | What only a server adds |
|---|---|---|
| Vector index | Semantic search ([ADR 0014](../adr/0014-local-semantic-search.md)); scopes, email and local sources planned (E23–E25); a replaceable `vector_store` planned (E31) | An index available while the computer is off |
| Background jobs | [Schedules](schedules.md) (E22): a schedule due while the app is closed is missed | The job starts on time |
| WhatsApp, Telegram | Parked tickets E13-23 and E13-24, no server design | An entry point that is always on |
| Transcription | A chosen provider, the Kleia toolkit or a third party ([ADR 0057](../adr/0057-provider-choice-per-capability.md)); no embedded runtime since E38-16 | Voice notes from the phone |
| Backup, sync | Nothing planned, no export | Everything |

## Two regimes

- **Computer on.** The server is only a relay to the desktop. The desktop
  opens an outbound connection to the server; a message from Telegram goes
  down it and the answer comes back. Full power, local security core, the
  user's own keys, nothing stored on the server.
- **Computer off.** A restricted agent runs on the server, against the
  replica.

"Computer on" means "Kleia running": there is no launch at login today.

## Restricted mode

| | Detail |
|---|---|
| Read | Notes, tasks, memory, calendar, contacts, history and search, within the sources available remotely |
| Capture | A note, a task, a memory, a reminder: into the drop box, never written directly |
| Defer | "Do it when my computer is back": commands replayed locally under the normal policy |
| Forbidden | Local files, shell, plugins, sending an email, any change to the policy or the configuration |

- Identity: pairing with a code shown by the desktop; one messaging account
  accepted.
- A forwarded message or an attachment stays untrusted content.
- The consent screen says that Telegram (bot) and WhatsApp Business see the
  messages pass.

## Catalogue of services

### Presence

1. **Messaging gateway.** Telegram first (bot). WhatsApp next (Business
   Cloud API: Meta verification, 24-hour window, paid proactive messages).
   Inbound email and a minimal web page later.
2. **Remote approval** of a "to confirm" action.
3. **Notifications and proactive messages**: reminders on time, a morning
   brief.
4. **Webhook inbox**: Gmail push, calendar, n8n, GitHub events received
   while away.
5. **OAuth helpers**: an https redirect and the Client ID Metadata Document
   left for later by [ADR 0044](../adr/0044-mcp-oauth-sign-in.md). This
   unlocks MCP servers that refuse a loopback redirect.

### Data

6. **Encrypted backup with history**, and restore on a new machine.
7. **Sync between devices.**
8. **Hosted index**, embedder, reranker and heavy OCR.

### Compute

9. **Schedules run on the server**, within restricted mode.
10. **Long agents**: deep research, email triage, watches.
11. **Transcription**: a voice note from Telegram or WhatsApp becomes a note
    or a task; long meetings; a bot that joins a video call.
12. **Credit gateway**: models, transcription and web search with no key to
    configure.
13. **Managed connectors**: hosted MCP servers, browser automation.

### Towards other people

14. **Shared forms**: a generated form becomes a link.
15. **Booking link** on the calendar (E29).
16. **Share by link** a note or a view.
17. **Delegation** to a human assistant or a team (projects, E30).

### Platform

18. Plugin registry (already in the
    [specifications](specifications.md)), skill catalog, update manifest,
    mirror of models and runtimes.
19. Account and billing; team policies later.

## Architecture

What the code already allows:

- The core does not import Wails. `Approver`, `Questioner` and `Notifier`
  are ports: a Telegram adapter plugs in without touching the core.
- Storage is behind ports (`ConversationStore`, `MemoryStore`, `NoteStore`,
  `KnowledgeIndex`, `AttachmentStore`, `Journal`). `appdirs.In(root)` gives
  one data folder per user.
- The server is a **second composition root** (`cmd/server`) on the same
  core. [ADR 0001](../adr/0001-hexagonal-architecture.md) already notes that
  another interface (CLI, server) remains possible.
- The credit gateway is an ordinary provider (`ProviderConfig.BaseURL`).

What must change first:

- Tasks have no port (`todo.NewStore` is built in `cmd/assistant/main.go`).
- Pending approvals, questions and session grants live in memory and die
  with the process; the approval wait has no timeout.
- `ports.Secrets` is read-only; writing is spread across adapters.
- The Wails "server mode" files under `build/` are template leftovers and do
  not build.

## Order

1. **Account, pairing and relay.** Telegram to the running desktop; remote
   approval, question and notification. No data at rest.
2. **Credit gateway.** Any agent on the server needs it.
3. **Replica of the chosen sources, drop box, restricted mode.**
4. **Schedules on the server.**
5. **Voice notes and transcription** from messaging.
6. **WhatsApp.**
7. **Encrypted backup**, then sync between devices.
8. Later: services towards other people, registry.

The hosted index is not a step of its own. It is derived data the server
rebuilds from the replica in step 3.

## Before any of it

- Audit [2026-11-23](../audit/2026-11-23-architecture-security.md): K-2 (an
  approval covers the tool, not the arguments), K-4 (stored items lose their
  provenance), K-11 (data at rest is plaintext), K-12 (an unattended run
  must ignore session grants).
- Further decisions to record: replica and restricted mode; remote
  approval; remote transcription, beside ADRs 0037 to 0039.
- Operator duties: GDPR (EU hosting, data processing agreement, deletion),
  Meta verification for WhatsApp. A yearly CASA assessment applies if the
  server ever holds Gmail tokens
  ([ADR 0041](../adr/0041-kleia-google-client.md)); restricted mode avoids
  it by reading only the replica.

## Out of scope

- A server that is required for any existing feature.
- A user API key or a mail token stored on the official server.
- Sharing data between users.
