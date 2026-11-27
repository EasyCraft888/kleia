# Desktop assistant – Functional specifications

## Vision

A desktop application acting as an executive assistant: note taking, task management, emails, files, web search and interfaces generated on the fly. It must be able to connect to several AI models: Claude (Anthropic), OpenRouter, LM Studio (local).

## Technical choices

- **Framework**: Wails v3 (Go + web frontend, native WebView). Stable version 3.0.0 released on 26 October 2026, 3.1.0 on 1 November 2026. Multiple windows, system tray, native menus, services.
- **Backend**: Go.
- **Frontend**: React in TypeScript, with the strictest possible configuration (strict, noUncheckedIndexedAccess, exactOptionalPropertyTypes, no any), types generated from the Wails bindings.
- **Architecture**: hexagonal (ports and adapters), mandatory.

## Hexagonal architecture

- **Domain**: agent loop (sending the context and the tools to the model, receiving the tool call requests, execution, returning the results), validation policy, journal.
- **LLM port**: an Anthropic adapter, an OpenAI-compatible adapter (OpenRouter and LM Studio).
- **Tools port**: internal tool registry (name, description, JSON schema, risk level).
- **MCP client adapter**: to plug in external MCP servers.
- **UI adapter**: Wails, one adapter among others.

### Principle of local tools with a remote model

The remote model executes nothing. It receives the list of tools and answers with a call request (name + arguments). The Go backend executes locally and returns the result. Files leave the machine only if their content is explicitly sent back to the model, or when the user approves a tool call that sends them elsewhere (an upload to a cloud remote through rclone, a write the user confirms).

## Agent loop

The loop lives in the domain and depends on no provider and not on the UI.

1. The user sends a message, which is added to the conversation history.
2. The domain calls the LLM port with the history, the system prompt and the list of available tools.
3. If the model answers with text only: display, end of the turn.
4. If it requests one or more tool calls, the validation policy is consulted for each of them:
   - **Automatic**: direct execution.
   - **To confirm**: suspension, waiting for the user's decision.
   - **Forbidden**: normally impossible since the tool is not offered to the model; for safety, an error is still returned if the call arrives.
5. The results are added to the history and written to the journal, then back to step 2.

### Safeguards

- Maximum number of turns per request, to avoid infinite loops.
- The user can cancel at any time (propagated through `context.Context`).
- A refusal by the user does not break the loop: the model receives a "refused by the user" result and can propose an alternative.
- **Sub-agents** ([ADR 0059](../adr/0059-sub-agents.md), [ADR 0061](../adr/0061-background-sub-agents.md)): the core tool `core.delegate` starts a sub-agent in the background, an agent loop of its own on a subset of the tools, and returns at once; `core.subagent_wait` reads the answers of the sub-agents that ended, `core.subagent_stop` stops one. Every call of a sub-agent goes through the security core on the user's conversation. At most the number of the settings (1 to 8, 3 by default) work at once in a conversation; one still working when the user's message ends is stopped. A sub-agent never gets the sub-agent tools, `core.ask_user` nor `memory.save`.

### Validation port (Approver)

Domain port called before any "to confirm" action. The Wails adapter implements it with a dialog box; the tests use a fake implementation.

## LLM port contract

One main method, `Complete`, which receives a request and returns a stream of events (streaming from the start).

### Request

- System prompt.
- Message history, in a neutral format specific to the domain.
- List of tools (name, description, JSON schema).
- Parameters: model, temperature, maximum number of tokens.

### Stream events

- **Text**: a chunk of text, displayed as it arrives.
- **Tool call**: a complete request (name + arguments).
- **End**: stop reason and number of tokens consumed.

### Capabilities

A method tells what the model can do (tool calling, images…). Useful because some local models under LM Studio do not handle tools.

### Adapters

Each adapter translates the domain's neutral format: an Anthropic adapter, an OpenAI-compatible adapter for OpenRouter and LM Studio.

## Modules and plugins

Principle: everything is a plugin. The core contains only the agent loop, the registry and the validation policy. Two categories share the same contract: modules, included in the core (tasks, notes, files, emails, web search, LLM providers), and plugins, added and installed afterwards by the user. The registry treats them the same way.

### Contract shared by modules and plugins

- **Manifest**: identifier, version, description, expected configuration, requested permissions.
- **Init**: receives its configuration and the host's services (journal, storage, Approver).
- **Tools**: returns the list of its tools.
- **Shutdown**: releases its resources.

### Contract of a tool

- Name prefixed by the plugin (e.g. `files.delete`, `docker.list_containers`).
- Description and JSON schema of the arguments.
- No validation level: only the user sets it, in their configuration.
- `Execute(ctx, args)` returns a result or an error.

### Two categories

- **Modules**: written in Go, compiled into the application, registered at startup.
- **Plugins**: Wasm modules isolated by default, privileged native binaries as an exception (e.g. a future Docker plugin), or remote MCP servers.

Go's native `plugin` package is ruled out: fragile and not portable to Windows.

## Tool registry

- Aggregates the tools of all active plugins.
- Enables or disables a plugin without a restart.
- Guarantees that names are unique thanks to the prefix.
- Provides the LLM port with the list of allowed tools, pre-filtered according to the user's configuration: forbidden tools are never sent to the model, which avoids useless calls and saves tokens.

## Validation policy

- Only the user decides, in their configuration, that a tool is automatic or forbidden: a non-negotiable rule that cannot be bypassed. Modules ship with a cautious default configuration, which the user can change; every plugin tool is "to confirm" as long as the user has changed nothing.
- Override per tool (`files.delete`) or per pattern (`files.*`, `email.*`).
- Conditional rules on the arguments are possible, for example automatic in a working folder, to confirm elsewhere.
- An unknown external tool is to confirm by default.

### Permission check in the modules

- Each module checks its permissions itself in its call method, whoever the caller is (agent or plugin): cancellation if the tool is forbidden, confirmation request to the user if it is "to confirm".
- A plugin can state that it wishes an automatic call, but only the user's configuration for that module is authoritative.
- To avoid omissions, this check goes through a common and mandatory component of the core (a permission guard injected into each module), covered by tests that verify that no module tool executes without it.

### "Command" model (not modifiable)

Since Go has neither inheritance nor abstract classes, the equivalent is obtained through composition:

- A module writes only the business logic of its tool, through a small interface (e.g. `Handler` with a `Run` method).
- The core wraps each handler in a `Command` type whose fields are not exported: it looks up the permission associated with the tool's name, cancels if forbidden, asks for confirmation if needed, journals, then calls `Run`.
- The registry accepts only `Command` values built by the core: no execution path bypasses the check.
- This code belongs to the core and can be modified neither by modules nor by plugins.

### Application to plugin tools

- Same `Command` type: for a plugin tool, `Run` is a relay to the Wasm module (or the process of a privileged plugin). The check takes place in the core, before the plugin receives the call.
- **Double check**: when the agent calls a plugin tool, the permission of that tool is checked (prefixed name, e.g. `docker.list_containers`); a module call made by that plugin goes through the module's `Command` and its own permission. Both must be allowed.
- A confirmation of the plugin's tool does not cover its module calls: each "to confirm" call is asked again, and the window shows the complete chain (e.g. "the Docker plugin wants to send this email").
- The journal records the whole call chain.
- Full guarantee for Wasm plugins; a privileged plugin can access the system directly, hence its status as an exception with reinforced review.

## Conversations and memory

Two distinct needs: the conversation history (domain) and long-term memory (plugin).

### Conversation history

- `ConversationStore` port: records each conversation with its messages, tool calls and results.
- SQLite adapter: a single local file, full-text search.

### Long-term memory

- Durable facts about the user: preferences, frequent contacts, habits.
- Implemented as a module, with the tools `memory.save` and `memory.search`: the model decides by itself what to remember.

### Long conversations

- When the history approaches the model's context limit, the old messages are summarised and the recent ones kept in full.
- The limit depends on the model (exposed by the capabilities of the LLM port); a crucial point for local models with a short context.

## Configuration and secrets

A YAML file for the settings, the system keychain for the API keys.

### Configuration file

- YAML format, in the standard configuration folder (`os.UserConfigDir`).
- Four parts: LLM providers and models, enabled plugins and their settings, validation rules, allowed folders.

### API keys

- Never stored in the file: it contains only a reference.
- Stored in the system keychain through go-keyring: Keychain (macOS), Credential Manager (Windows), Secret Service (Linux).
- Environment variable as a fallback.

### Architecture

- A configuration port and a secrets port, each with its adapter.
- Each plugin describes its configuration in its manifest: validation at startup and automatic generation of the settings screens.

## User interface

A classic chat interface, enriched with dedicated views provided by the plugins.

### Module views

- Each tool returns structured data with a view type (e.g. "task list", "email draft").
- The frontend maps each view type to a polished, dedicated React component.
- All modules have their views: tasks, notes, emails, files, web search.
- The view also serves as the validation screen: the email draft is displayed, the user edits it then clicks Send. The Approver and the interface are one and the same.

### Plugin views

- A plugin can provide its MCP and its frontend code, as web components (HTML, JS).
- Execution in an isolated iframe, communication only through messages with the host, no access to the Go bindings.
- Lead to check: aligning with the MCP Apps extension to be compatible with the ecosystem.

## Remote plugin registry

- Remote catalogue that can be browsed from the application: what's new, search, details.
- Hot installation, without reinstalling or restarting the application.
- At installation, the remote files are downloaded, verified (digest, signature) and copied locally; only this copy is executed.
- Pinned version; updates are offered and applied with the user's agreement.
- The permissions requested by the plugin are displayed and accepted at installation.

### Backend plugins

- Go does not hot-load packages: a backend plugin is a WebAssembly module executed by wazero in an isolated space; only privileged plugins are native binaries launched as subprocesses.
- A plugin exposes its tools according to the MCP protocol: through host functions for a Wasm plugin, through stdio for a privileged plugin.
- MCP rather than gRPC (go-plugin): compatibility with the whole MCP ecosystem, plugins in any language, no network port, a protocol that is already bidirectional. gRPC's performance has no effect given the latency of the models, and typing is provided by the SDK's generated clients.
- The registry provides a single Wasm file for all systems, along with its web components if any; only privileged plugins have one binary per system and architecture.
- Stored in the application's plugin directory.

### Trust and review

- Every plugin is necessarily reviewed by the team, even on the open source repository.
- After review, the binary is compiled by the team from the reviewed source code, then signed with its key.
- The application refuses any binary or frontend file whose signature is invalid.

### Plugin format

A plugin is an archive with a fixed structure:

- **`plugin.yaml`** (required): identifier, version, author, description, minimum version of the application, requested permissions, configuration schema, view types provided, plugin type (Wasm or privileged), module tools used, allowed network domains.
- **`bin/`** (optional): the backend module plugin.wasm, or the native binary for a privileged plugin.
- **`ui/`** (optional): the web components.
- Icon and README.

Possible combinations: backend only, interface only, or manifest only pointing to a remote MCP server (URL).

A single archive for all systems; only privileged plugins have one archive per system and architecture.

### Registry index

The remote registry is an index: for each plugin, its versions; for each version, the link to each archive with its digest and its signature.

## Plugin lifecycle

Five states: installed, enabled, started, stopped, failed.

### Startup

- When the application launches, each enabled plugin is started; the MCP handshake retrieves its list of tools.
- The list is cached, to allow starting on the first call later on.

### Monitoring

- The backend tracks each process. On a crash: automatic restart with an increasing delay.
- After three failures: "failed" state, tools removed from the list sent to the model, user warned.
- Maximum delay per tool call; the user's cancellation is passed on to the plugin.

### Shutdown and updates

- Shutdown request, then forced shutdown after a few seconds without an answer.
- Update: the old version is stopped, the files are replaced, the new one is started.

### Dependencies

- A plugin declares the plugins it depends on (id and version range) and calls the tools they export to plugins through the host, never directly: each call goes through the security core with the chain agent then plugin ([ADR 0074](../adr/0074-plugin-dependencies-and-exports.md), superseding "no plugin calls another plugin").
- A plugin exports a tool to other plugins only or to plugins and the model; an unlisted tool is for the model only.
- Install refuses a dependency that is missing, installed outside its range, or that closes a cycle, with an error code naming it.
- A manifest can require a minimum version of the application or the presence of a module.

### Module calls by plugins

- The host exposes the module tools to the plugins through a local API (the host's MCP server, on a dedicated channel protected by a token).
- The manifest declares the module tools used (e.g. `files.read`, `email.send`); the user accepts them at installation.
- These calls go through the same registry and the same validation policy: an `email.send` requested by a plugin remains to confirm.
- The journal records the calling plugin.

## Repository layout

The domain imports only the ports, never the adapters; only `cmd/assistant` assembles the pieces.

```
assistant/
├── go.mod
├── Taskfile.yml              build tasks (Wails v3 uses Task)
├── cmd/assistant/            main.go: composition root, wires everything
├── internal/
│   ├── domain/
│   │   ├── agent/            agent loop, turn limit, cancellation
│   │   ├── conversation/     Conversation, Message, Part, taint
│   │   ├── policy/           permission resolution, pattern rules
│   │   └── summary/          summary of long conversations
│   ├── command/              Command, Handler, Effects, permission guard
│   ├── registry/             aggregation of the commands, filtering of the forbidden ones
│   ├── ports/                LLM, Approver, ConversationStore, Journal, Secrets, Config, Notifier
│   ├── adapters/
│   │   ├── wails/            services exposed to the frontend, Approver, Notifier
│   │   ├── sqlite/           conversations, journal, costs
│   │   ├── keyring/
│   │   ├── yamlconfig/       loading, validation, detection of external changes
│   │   ├── wasmhost/         wazero, host functions, capabilities
│   │   ├── nativehost/       privileged plugins as subprocesses
│   │   └── mcpclient/        remote MCP servers
│   ├── modules/
│   │   ├── todo/  notes/  files/  email/  websearch/  memory/
│   │   └── providers/anthropic/  providers/openai/
│   └── plugins/
│       ├── catalog/          client of the remote registry
│       ├── installer/        download, verification, local copy
│       ├── signing/          keys, signatures, trusted authors
│       ├── lifecycle/        startup, monitoring, restart, shutdown
│       └── devkit/           local editor, Go and TypeScript compilation
├── pkg/sdk/                  public Go SDK, generated typed clients
├── sdk-ts/                   TypeScript SDK for QuickJS
├── frontend/
│   └── src/
│       ├── app/              shell: layout, routes, providers, init
│       ├── features/
│       │   ├── chat/         thread, tool blocks, taint banner
│       │   ├── approval/     validation window
│       │   ├── conversations/ list, search, pinning
│       │   ├── todo/  notes/  email/  files/  websearch/
│       │   ├── notifications/
│       │   ├── settings/     forms generated from the manifests
│       │   ├── plugin-catalog/
│       │   ├── plugin-host/  iframe host of the web components
│       │   ├── plugin-editor/
│       │   └── costs/        cost tracking
│       ├── shared/
│       │   ├── ui/           component library without business logic
│       │   ├── lib/          generic utilities
│       │   └── types/
│       └── bindings/         generated by Wails, never edited
├── examples/plugins/         example plugins in Go and in TypeScript
├── tools/codegen/            generation of the SDK's typed clients
├── docs/
│   ├── design.md
│   ├── design-brief.md
│   └── adr/                  architecture decisions, one per file
├── testdata/                 recorded LLM responses, fake servers
└── .github/workflows/        CI, per-system builds, signing
```

- `command` and `registry` are separate packages: an isolated security core that is easy to audit.
- `docs/adr`: one record per architecture decision (e.g. Wasm rather than native binaries, MCP rather than gRPC).
- SDKs in the same repository for V0, to stay in sync.

### Frontend: feature-based architecture

- Each feature is self-contained: `components/`, `hooks/`, `api/` (calls to the Wails bindings), `model/` (types and state), `index.ts`.
- `index.ts` is the feature's public API: no deep import from the outside.
- A feature never imports another feature; composition happens in `app/`. Allowed dependencies: `app` → `features` → `shared`.
- The only accesses to the Wails bindings go through each feature's `api/` folder.
- Rules enforced by tooling (ESLint, import boundaries), not only by convention.

`pkg/sdk`: public kit for plugin authors, which lets them write an MCP server and a manifest in a few lines. It also exposes typed clients to call the modules (e.g. `sdk.Files.Read`, `sdk.Email.Send`), generated from the schemas of the module tools: the plugin calls a Go function, the SDK goes through the host's local channel.

## Test strategy

1. **Domain**: unit tests of the loop with a scripted fake LLM (tool calls, refusals, turn limit, cancellation), without network.
2. **Adapters**: real integration tests. SQLite on a temporary database, LLM providers on recorded and replayed responses, email on a local fake IMAP/SMTP server.
3. **Plugins**: minimal test plugin compiled during the tests (startup, crash and restart, maximum delay, signature verification).
4. **Interface**: end-to-end tests of the key journeys (validating an email draft, refusing a deletion).

**Evaluations**: a battery run by hand with real models, to check that the right tools are chosen and to compare models, local ones in particular.

## Application distribution

- **macOS**: Developer ID certificate and Apple notarisation.
- **Windows**: code signing certificate, to avoid SmartScreen warnings.
- **Linux**: AppImage or .deb package.
- Compiled by CI (e.g. GitHub Actions), one machine per system.
- **Automatic updates**: signed manifest, download, signature verification, replacement of the executable. Same principle as for plugins.
- To check: what Wails v3 already offers for updates.

## Token and cost tracking

- The end event of the LLM port provides the consumption, recorded in SQLite with the provider and the model.
- Configurable price grid (prices change): cost per conversation, per day, per month.
- Optional budget alert.
- Local models: zero cost, tokens still counted.

## Security: prompt injection

Any external content is considered untrusted. Any action with a side effect that follows its entry into the conversation must be validated by the user.

- **Provenance**: each message carries its origin (user, tool, external content). External content is wrapped and flagged as such to the model.
- **Tool marking**: each tool declares whether its result is untrusted (e.g. `email.read`, `web.search`, reading downloaded files).
- **Session taint**: as soon as an untrusted result enters the context, the conversation is marked as tainted. There is no reliable way to know which action stems from which text: any outgoing action or action with a side effect (sending, writing, deletion, web request) becomes "to confirm", whatever the configuration.
- **Configurable sources**: each untrusted tool declares the family of its content (web search, web page, MCP, plugin, email, semantic search, downloaded file, imported skill). The user can choose that a family, or a tool pattern, no longer taints; its content is still flagged as external to the model ([ADR 0048](../adr/0048-configurable-contamination.md)).
- Marking the content is only one defence among others: the model can still be manipulated, validation is what is authoritative.

**Information banner**: as soon as a conversation is tainted, a banner tells the user, for example "This conversation contains external content: every action will require human validation".

## Security: plugin isolation

Decision: WebAssembly is the default format of plugins. The manifest's permissions are thus actually enforced, and no longer merely declared.

- **Wasm plugins (default)**: executed in Go with wazero, with no dependency. No access to files or to the network by default; only the host functions allowed by the manifest are available. Each call goes through validation. A single file for all systems.
- **Privileged plugins (exception)**: native binaries for system needs (e.g. Docker). Reinforced review, explicit warning at installation.
- **Remote MCP servers**: treated as untrusted content, with a warning stating that data leaves the machine.
- Trade-off: languages limited to those that compile well to Wasm (Go, Rust…).
- A plugin declares no validation level: only the user sets it (see "Validation policy").

The sections "Backend plugins" and "Plugin format" are aligned with this decision.

## Security: protecting the configuration

The agent must never be able to change its own permissions.

1. **Hard-coded forbidden zones**: the configuration folder, the plugins folder, the SQLite database and the journal are always inaccessible to the files module, whatever the allowed folders. The list is coded in the core, not configurable.
2. **No tool to change permissions**: they are changed only from the interface, by a direct action of the user, never through the agent.
3. **Detection of external changes**: a change to the file made outside the application is never applied silently; at startup, the changes are displayed and the user must confirm them.

## Go interfaces of the ports (first version)

Six ports, all in `internal/ports`. Tools have no free port: on the domain side, they are `Command` values built by the core from the `Handler`s of the modules and plugins, so that no path bypasses security.

```go
type LLM interface {
    Complete(ctx context.Context, req Request) (<-chan Event, error)
    Capabilities() Capabilities
}

type Approver interface {
    Approve(ctx context.Context, req ApprovalRequest) (Decision, error)
}

type ConversationStore interface {
    Save(ctx context.Context, c Conversation) error
    Load(ctx context.Context, id ConversationID) (Conversation, error)
    Search(ctx context.Context, query string) ([]ConversationSummary, error)
}

type Journal interface {
    Record(ctx context.Context, e JournalEntry) error
}

type Secrets interface {
    Get(ctx context.Context, ref SecretRef) (string, error)
}

type Config interface {
    Load(ctx context.Context) (Settings, error)
    Watch(ctx context.Context) (<-chan ConfigChange, error)
}
```

- **LLM**: stream of events (text, tool call, end) and capabilities of the model.
- **Approver**: the user's validation decision.
- **ConversationStore**: saving, loading, search.
- **Journal**: recording of the actions (metadata by default).
- **Secrets**: reading by reference only.
- **Config**: loading and watching, to detect external changes.

### Types of the LLM port

```go
type Request struct {
    Model       string
    System      string
    Messages    []Message
    Tools       []ToolSpec
    MaxTokens   int
    Temperature *float64
}

type Message struct {
    Role    Role      // user, assistant, tool
    Parts   []Part
    Origin  Origin    // user, tool, external
}

type Part interface{ isPart() }   // TextPart, ToolCallPart, ToolResultPart, ImagePart, AttachmentPart

type ToolSpec struct {
    Name        string
    Description string
    InputSchema json.RawMessage
}

type Event interface{ isEvent() }

type TextDelta struct{ Text string }
type ToolCall  struct{ ID, Name string; Args json.RawMessage }
type Done      struct{ Reason StopReason; Usage Usage }
type Failure   struct{ Err error; Retryable bool }
```

- **Messages in parts**: a message can contain text and several tool calls, as with both providers.
- **Origin**: the adapter wraps external content before sending; the domain marks the session as tainted.
- **Closed interfaces**: `Part` and `Event` have an unexported method, only the package defines the variants; the domain handles them with a type `switch`.
- **Failure**: tells whether the error allows a retry (network, rate limits).

### Types of the Approver port

```go
type ApprovalRequest struct {
    ID           ApprovalID
    Tool         string            // e.g. email.send
    Args         json.RawMessage
    View         ViewType          // dedicated view: email draft, file deletion…
    Chain        []Caller          // agent → docker plugin → email.send
    Reason       ApprovalReason    // policy or contaminated
    Conversation ConversationID
    CallID       string            // the model's call: the call itself, or a sub-agent's delegate call
}

type Decision struct {
    Verdict      Verdict           // approved, rejected
    EditedArgs   json.RawMessage   // arguments edited by the user
    Note         string            // message returned to the model on refusal
    Scope        Scope             // once, session
}
```

- **EditedArgs**: the user edits before validating (e.g. email draft); the edited arguments are validated again against the tool's schema.
- **Reason**: the interface displays the cause of the request (configuration or tainted session).
- **Note**: explanation of the refusal passed on to the model, which adjusts its proposal.
- **Scope**: "once" or "for this session", never "always"; a permanent change is made only in the settings. Tainted session: "for this session" stays offered behind a warning and a second click, the grants given before the taint are revoked, and the user can restore "once" only ([ADR 0048](../adr/0048-configurable-contamination.md)).
- Without an answer, the request counts as a refusal; never an automatic validation on expiry.
- **CallID**: the model's tool call the request belongs to. For a sub-agent's call it is the delegate call that started the sub-agent, so the interface attaches the confirmation to that call's block, even when two sub-agents ask for the same tool ([ADR 0061](../adr/0061-background-sub-agents.md)).

### Conversation, JournalEntry and Settings types

```go
type Conversation struct {
    ID           ConversationID
    Title        string
    Messages     []Message
    Summary      *Summary          // summary of the old messages
    Contaminated bool
    Provider     string
    Model        string
    CreatedAt    time.Time
    UpdatedAt    time.Time
}

type JournalEntry struct {
    At           time.Time
    Conversation ConversationID
    Chain        []Caller
    Tool         string
    ArgsDigest   string            // "sha256:" + hex SHA-256 of the executed arguments, never their content
    Decision     DecisionKind      // auto, approved, rejected, forbidden
    Outcome      Outcome           // success, error, cancelled
    Duration     time.Duration
    Warnings     []string          // codes of a successful call, e.g. email.sent_copy_failed
    Detail       json.RawMessage   // debug mode only
}

type Settings struct {
    Providers      []ProviderConfig
    DefaultModel   string
    Modules        map[string]ModuleConfig
    Plugins        map[string]PluginConfig
    Permissions    []PermissionRule // tool or pattern → auto, confirm, forbidden
    AllowedFolders []string
    Notifications  NotificationSettings
    Budget         *BudgetConfig
}
```

- **Conversation**: the tainted state is persisted; a reopened conversation stays tainted.
- **JournalEntry**: metadata only — a SHA-256 digest of the arguments, never their content, and the warnings of a successful call as codes ([ADR 0025](../adr/0025-tool-warnings-in-the-journal.md)); the detail in debug mode only; decision and outcome kept apart (an approved call may fail).
- **Settings**: read-only for the domain, loaded, validated then frozen; only the configuration adapter, triggered by the interface, produces a new version. Providers carry a `SecretRef`, never the key.

### Command type

```go
// package command — in the core
type Handler interface {
    Spec() ToolSpec
    Effects() Effects          // ReadOnly or SideEffect, Trusted or Untrusted output
    Run(ctx context.Context, args json.RawMessage) (Output, error)
}

type Command struct {
    handler  Handler
    effects  Effects
    policy   Policy
    approver ports.Approver
    journal  ports.Journal
    schema   *jsonschema.Schema
    timeout  time.Duration
}

type Invocation struct {
    Conversation ConversationID
    Chain        []Caller
    Contaminated bool
    CallID       string            // the model's call at the root of the chain
}

func (c *Command) Execute(ctx context.Context, inv Invocation, args json.RawMessage) (Result, error)
```

Sequence of `Execute`, always in this order:

1. **Integrity**: a command not built by the core (empty value) refuses to execute.
2. **Validation of the arguments** against the tool's schema.
3. **Permission resolution**; tainted session and tool with a side effect: "automatic" becomes "to confirm".
4. **Forbidden**: immediate refusal, journaled.
5. **Preparation**: a handler that implements `Preparer` completes its arguments (read-only and fast: settings and secrets, plus at most one bounded lookup through a module's read port, [ADR 0026](../adr/0026-reply-threading.md)); the prepared arguments are revalidated, then approved, run and journaled. A refusal is `invalid_args`, any other error `failed`, before any approval ([ADR 0021](../adr/0021-tool-preparation.md)).
6. **To confirm**: call to the Approver; refusal returned to the model with the note; edited arguments validated again. A tool declared `OnceOnly` is offered the scope "once" only and never covered by a session grant.
7. **Execution** of `Run`, with a maximum delay and cancellation passed on.
8. **Journal**, whatever the outcome.
9. **Marking of the result** as untrusted by the command, never by the handler.
   A handler can only raise the mark for one result (`Output.External`, a downloaded file), never lower it: see [ADR 0012](../adr/0012-handler-raises-untrusted-mark.md).

The registry accepts only `*Command` values, obtained solely through the core's constructor.

### Trust levels of the `Effects` declarations

| Source | Handling of the declaration |
| --- | --- |
| Modules | Declaration in the reviewed code of the core: trusted. |
| Reviewed and signed Wasm plugins | Declaration enforced by the capabilities: a read-only plugin receives only read-only host functions. Untrusted output deduced from the capabilities (network, reading emails…). |
| Reviewed privileged plugins | Trust in the review; checking the declaration is a mandatory item of the review checklist. |
| Remote MCP servers | Unverifiable: always side effect and untrusted output. |

## Local plugins and built-in editor

The user can create their own plugins in the application, outside the registry. On their machine, they remain in charge: the framework informs and protects against mistakes, it does not block.

### "Local" trust level

- "local, unreviewed" badge wherever the plugin appears, including in the validation windows.
- `local.` prefix on all its tools: it can never pass itself off as a registry plugin.
- Wasm by default; privileged plugin (native binary) allowed if the user chooses it explicitly, with a clear warning: isolation no longer applies.
- Signed with a key specific to the machine, kept in the system keychain.

### Sharing between users

- Plugin signed with the machine's key: recognised as created by the user, a simple local badge.
- Plugin signed with another key: warning "unknown author, are you sure?". The user can declare that they trust this author (their key), like the trust in extension authors in VS Code; later plugins by this author no longer ask.
- The list of trusted authors is managed in the settings and can be revoked.

### Editor

- Dedicated view: code editor (Monaco), starter templates provided by the SDK, manifest form.
- Test console: manual tool calls, detail of the calls to the host and of the permissions.
- Sources in a dedicated working folder, automatic recompilation.

### Languages

- **Go**: compiled to Wasm through Go or TinyGo, detected on the machine or downloaded on demand.
- **TypeScript**: executed by QuickJS compiled to Wasm, without a heavy build toolchain (lead to check). TypeScript SDK equivalent to the Go SDK.

### Non-negotiable rules

- The assistant can help write the plugin, but compiling, enabling, granting capabilities or switching to privileged remain direct actions of the user in the interface, never through the agent.
- A new build that requests new capabilities asks for the user's agreement again.
- The user's permissions on the modules always apply to the plugin's calls.

### Submission to the registry

"Submit" button: export of the archive and opening of a proposal on the repository. Then the usual circuit: review, recompilation by CI, signing.

## Features

### 1. Tasks

To-do list stored in a local file (Markdown or JSON). Add, list, edit, complete, delete.

E8-4 delivers `tasks.add`, `tasks.list`, `tasks.update`, `tasks.complete` and `tasks.delete`, on a Markdown checklist `tasks.md` in the data folder, readable and editable by hand (one task per line, its id, due date and priority in a trailing comment). Every operation rereads the file; writes are atomic. The five tools are automatic by default; a tainted conversation asks for every change.

### 2. Notes

Note taking stored locally, search in the notes.

E8-6 delivers `notes.create`, `notes.read`, `notes.update` (replace or append), `notes.search` and `notes.list`, behind a `NoteStore` port. The first adapter keeps one Markdown file per note in the `notes` folder of the data folder, with a YAML front matter (id, title, dates); hand-written Markdown files are notes too. Every call rereads the folder; writes are atomic. The five tools are automatic by default; a tainted conversation asks for every change. `notes.delete` (and the Delete button of the notes view) removes a note's file for good; it asks for confirmation by default.

### 3. Emails

Read, search and send emails, on several accounts at once. From V0: IMAP/SMTP, Gmail, Outlook and the installed mail app, behind a dedicated port.

### 4. Files

Search by name or by content, read, create, move, delete. Access limited to allowed folders.

E8-1 delivers `files.search` and `files.read`. The allowed folders are read from the current settings on every call; a downloaded file (system marker, or under the Downloads folder) is external content and taints the conversation ([ADR 0012](../adr/0012-handler-raises-untrusted-mark.md)).

E8-2 delivers `files.create`, `files.move` and `files.delete`. Every path is checked for writing (a protected zone, or a folder that contains one, is refused); a write goes through a temporary file renamed into place; nothing is ever overwritten unless `files.create` is asked to. Only files and empty folders are deleted, for good. By default creating and moving are automatic and deleting is "to confirm"; a rule of the user overrides these defaults.

E8-3 delivers the files view: a search shows its results in the thread (name, folder, size, modification date, line and snippet of a content match), a read shows a preview (monospace text, truncated notice, "downloaded · untrusted" badge). Clicking a result previews the file in the side panel, read-only and through the same folder rules, without involving the model. The confirmation of a deletion lists every file concerned.

### 5. Validation loop

Each tool has a configurable risk level:

- **Automatic**: executed without asking.
- **To confirm**: the user must validate before execution.
- **Forbidden**: never executed.

By default, deleting files and sending emails are to confirm. The configuration can be changed by the user.

### 6. Web search

Through an API (Brave, Tavily…) or a self-hosted SearXNG instance, behind a port, to switch providers easily.

### 7. Generative interface

The model can return frontend code (React) displayed on the fly. Security: execution in an isolated iframe (sandbox) without access to the Go bindings, or as an alternative by assembling predefined components described in JSON.

### 8. Action journal

Trace of all executed actions. By default, only metadata is recorded: the tool called, a SHA-256 digest of the arguments (never their content), the approval decision, the outcome and its warnings as codes, the call chain, the time ([ADR 0025](../adr/0025-tool-warnings-in-the-journal.md)). Full contents (emails, files, results) are recorded only in debug mode, with a limited retention period (e.g. 30 days).

### 9. Notifications

The application handles notifications, native to the system and in an internal notification centre.

- **Use cases**: validation pending while the application is in the background, scheduled task completed, failed plugin, budget alert, important new email.
- **`Notifier` port** in the domain; Wails adapter for native notifications (Wails v3 support to be checked).
- A click opens the relevant conversation or view.
- Modules and plugins can notify through a host function, declared in the manifest; the user tunes notifications per source.
- Minimal content in the system notification (no sensitive content visible on the lock screen).

## Delivery order of the modules

- **From the start**: Anthropic and OpenAI-compatible (OpenRouter, LM Studio) provider modules.

1. **Wave 1 – Files, tasks, notes**: no external dependency; makes it possible to test the loop, validation (file deletion) and the first dedicated views.
2. **Wave 2 – Web search, memory**: simple to build, high value.
3. **Wave 3 – Emails**: the most complex (IMAP, SMTP, authentication, draft view), once the foundation is solid.

## Plugins considered next

In order of usefulness for an executive assistant role:

1. **Calendar**: read and create events, find a free slot; complementary to emails.
2. **Contacts**: find addresses and numbers ("write to Marie").
3. **Document reading**: extract text from PDF, Word, Excel.
4. **Scheduled tasks**: recurring actions (e.g. summary of the emails every Monday); makes the assistant proactive.
5. **Clipboard and screenshots**: summarise copied content, analyse the screen.
6. **Voice dictation**: transcription, possibly local with Whisper.

Later, as external plugins: Notion, Google Drive connectors, etc.

## Features planned after V0

- **Sensitive content reserved for local**: each provider carries a level (local or remote), always displayed in the interface. The user can mark folders or senders as sensitive; their content is then sent only to local models.

## Next steps

- No open point for now.

The other topics are covered in the sections above.
