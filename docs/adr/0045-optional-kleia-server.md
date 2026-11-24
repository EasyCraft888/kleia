# 0045 – An optional Kleia server and account

- Status: proposed
- Date: 2026-11-24

## Context

Kleia is one desktop process on the user's machine. The product says so in
several places: "Kleia has no account, no telemetry and no server of its
own" (landing page), "one owner, no Kleia account, and no server" (epic
E21). Every accepted decision keeps data, secrets and tool execution local
([ADR 0001](0001-hexagonal-architecture.md),
[ADR 0005](0005-command-model.md),
[ADR 0014](0014-local-semantic-search.md),
[ADR 0037](0037-local-transcription.md)).

Three needs cannot be met by a process that stops with the computer:
answering the user on their phone (Telegram, WhatsApp) while the computer is
off, starting a schedule on time, and keeping a copy of the data elsewhere.
The plan is in [the Kleia server design](../design/kleia-server.md).

## Decision

- **Kleia may have a server and an account, both optional.** Without an
  account Kleia stays entirely local and every existing feature keeps
  working. No feature that exists today may come to depend on the server.
- **The promise becomes: nothing leaves the machine that the user did not
  choose to send.** It replaces "no account and no server of its own" in the
  product texts. The local guarantees of ADRs 0014 and 0037 are unchanged:
  embedding and transcription stay possible fully locally.
- **The computer is the source of truth.** The server holds a read replica
  and a drop box. It never edits replicated data; what it captures is merged
  by the desktop, with its provenance.
- **The user chooses what the server can read.** Only sources marked
  "available remotely" are replicated in readable form. Anything else
  reaches the server encrypted or not at all. An incognito conversation is
  never replicated ([ADR 0036](0036-incognito-mode.md)).
- **The server is the same core behind a second composition root.** Every
  tool call on the server goes through policy, `Command` and journal
  (ADR 0005). No answer is a refusal. A remote approval is bound to the
  arguments it showed.
- **The server is self-hostable.** The official server is the managed
  instance of the same binary.
- **The official server stores no user API key and no mail token.** A model
  run on the server is paid with Kleia credits.
- With the computer off, the server runs a **restricted mode**: read the
  replica, capture into the drop box, defer commands to the desktop. It
  never touches local files, runs a plugin, sends an email or changes the
  policy.

## Consequences

- The landing page, the user guide and the local-unlock texts must be
  reworded before the first server feature ships.
- `cmd/assistant` is no longer the only composition root; `CLAUDE.md` and
  the architecture guide change with the first server ticket.
- The official server makes Kleia a data processor: EU hosting, a data
  processing agreement, deletion on request.
- Messages sent through Telegram or WhatsApp are seen by those services;
  the consent screen says so.
- Audit findings K-2, K-4, K-11 and K-12 of
  [2026-11-23](../audit/2026-11-23-architecture-security.md) become
  prerequisites.
- Further records are needed for the replica and restricted mode, remote
  approval, and remote transcription.

## Alternatives considered

- **End-to-end encryption everywhere.** The server could then only queue
  and capture while the computer is off; it could not show or search
  anything. Rejected: it does not meet the main need.
- **A full readable replica.** The richest restricted mode, and a clean
  break with the local-first promise. Rejected in favour of sources the user
  chooses.
- **An official server only.** Simpler to run and to charge for, but it
  asks the user to trust Kleia with no way out. Rejected.
- **The user's API key stored on the official server.** Rejected: it moves
  a secret out of the keychain
  ([ADR 0027](0027-oauth-sign-in-for-mail-providers.md),
  [ADR 0044](0044-mcp-oauth-sign-in.md)).
