# 0001 – Hexagonal architecture

- Status: accepted
- Date: 2026-11-21

## Context

The assistant has to talk to several model providers (Anthropic,
OpenRouter, LM Studio locally), store its data locally (SQLite, system
keychain, YAML), expose a desktop interface and host plugins. Each of these
elements will evolve or be replaced independently.

The core of the value and of the risk lies elsewhere: the agent loop, the
validation policy and the taint rule. This code must be testable without
network, without interface and without database, with a scripted fake LLM,
and remain readable for a security audit.

## Decision

The backend follows a hexagonal architecture (ports and adapters):

- `internal/domain` contains the agent loop, the conversations, the
  validation policy and the summaries. It imports only `internal/ports`.
- `internal/ports` declares the interfaces: LLM, Approver, ConversationStore,
  Journal, Secrets, Config, Notifier. It imports no implementation.
- `internal/adapters` and `internal/modules` implement the ports (Wails,
  SQLite, keyring, YAML, wazero, LLM providers…).
- `cmd/assistant` is the only composition root: it instantiates the
  adapters and injects them into the domain.
- `internal/command` and `internal/registry` form a separate security core,
  which also depends only on the ports.

These boundaries are checked by tooling (depguard in `.golangci.yml`), not
only by convention. The frontend applies the same principle with its
features (ESLint rule `kleia/feature-boundaries`).

## Consequences

- The domain is tested entirely with doubles of the ports; the adapters have
  their own integration tests (temporary database, recorded LLM responses,
  fake IMAP/SMTP servers).
- Adding an LLM provider or a storage comes down to writing an adapter,
  without touching the domain.
- The Wails interface is only one adapter among others: another interface
  (CLI, server) remains possible.
- Cost: more interfaces and more translation types between the domain's
  neutral format and that of each adapter.
- A forbidden import fails the lint, and therefore CI.
