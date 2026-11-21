# Architecture

Kleia is a Wails v3 desktop application: a Go backend and a React interface
in strict TypeScript, served in the system's native WebView.

This page gives the overview. The details are in the
[functional specifications](../design/specifications.md) and the reasons
for each choice in the [ADRs](../adr/README.md).

## Hexagonal backend

The domain (agent loop, conversations, validation policy, summaries) knows
only the ports. The adapters and the modules implement these ports; only
`cmd/assistant` assembles them.

```mermaid
flowchart LR
  subgraph root["cmd/assistant (composition)"]
  end

  subgraph core["Core"]
    domain["internal/domain<br/>agent · conversation · policy · summary"]
    ports["internal/ports<br/>LLM · Approver · ConversationStore<br/>Journal · Secrets · Config · Notifier"]
    security["internal/command · internal/registry<br/>security core"]
  end

  subgraph impl["Implementations"]
    adapters["internal/adapters<br/>wails · sqlite · keyring · yamlconfig<br/>wasmhost · nativehost · mcpclient"]
    modules["internal/modules<br/>todo · notes · files · email · websearch · memory<br/>providers (anthropic, openai)"]
    plugins["internal/plugins<br/>catalog · installer · signing · lifecycle"]
  end

  domain --> ports
  security --> ports
  adapters -. implement .-> ports
  modules -. implement .-> ports
  root --> domain
  root --> adapters
  root --> modules
  root --> plugins
```

These boundaries are enforced by depguard in `.golangci.yml`:

| Packages | Cannot import |
| --- | --- |
| `internal/domain` | adapters, modules, plugins, Wails |
| `internal/ports`, `internal/command`, `internal/registry`, `internal/fsguard`, `internal/appdirs` | adapters, modules, plugins, Wails |

A forbidden import fails `task lint`, and therefore CI.

## Local tools, remote model

The model executes nothing: it receives the list of tools and answers with a
call request. Each request goes through the security core before being
executed locally.

```mermaid
sequenceDiagram
  participant U as User
  participant A as Agent loop
  participant L as LLM port
  participant P as Policy
  participant C as Command
  U->>A: message
  loop until a text answer or the turn limit
    A->>L: history + available tools
    L-->>A: tool call request
    A->>P: automatic, to confirm or forbidden?
    P-->>A: decision (Approver if to confirm)
    A->>C: execution validated against the schema
    C-->>A: result (journaled)
  end
  A-->>U: answer
```

See [Agent loop](../design/specifications.md#agent-loop)
and [ADR 0005 – Command model](../adr/0005-command-model.md).

## Feature-based frontend

`frontend/src` is split into `app/` (shell and composition), `features/<name>/`
and `shared/`. The ESLint rule `kleia/feature-boundaries`
(`frontend/eslint-rules`) fails the lint on:

- an import between two features;
- a deep import into a feature instead of its `index.ts`;
- an import of `features` or `app` from `shared`;
- an access to the Wails bindings or runtime outside an `api/` folder.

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
| unsupported interface language | `settings.unsupported_language` | `language` |
| settings rejected on save (`yamlconfig.InvalidError`) | `settings.invalid` | |
| anything else | `internal` | |

A new code is added to `internal/errcode`, to `Catalogue()` and to both
locale files.

Notifications follow the same rule: `ports.Notification` carries a code
(`ports.NotificationCodes()`) and parameters, translated by the frontend
under `notifications.code.<code>`. The native notification is written by the
frontend in the user's language and handed to `NotificationCenter.ShowNative`.

## Repository layout

| Folder | Role |
| --- | --- |
| `cmd/assistant` | composition root, the only place that assembles the pieces |
| `internal/domain` | agent loop, conversations, policy, summaries |
| `internal/command`, `internal/registry` | security core: Command and tool registry |
| `internal/ports` | port interfaces |
| `internal/adapters` | Wails, SQLite, keyring, YAML, Wasm, MCP… |
| `internal/modules` | modules (tasks, notes, files, emails…) and LLM providers |
| `internal/plugins` | catalogue, installation, signing, lifecycle |
| `pkg/sdk`, `sdk-ts` | public SDKs for plugin authors |
| `frontend` | React interface |
| `docs` | this site: guide, design and ADRs |
