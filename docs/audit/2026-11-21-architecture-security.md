# Architecture and security audit — 21 November 2026

Static review of the working tree on 21 November 2026, across security, data privacy, control of agent and model actions, architecture, and code quality. Source is the repository as checked out. The test suite was read, not re-run. This is not a dynamic penetration test.

This page is a frozen snapshot. A later audit adds a new dated page and a row in the [index](./index.md). It does not rewrite this one.

## Verdict

The security kernel is real and matches [ADR 0005](../adr/0005-modele-command.md). The default permission is confirm, a bad policy fails closed to confirm, forbidden tools are withheld and still refused, arguments are validated again after an edit, and a journal failure fails the call. The running app cannot yet send mail or touch files, so the live risk is privacy: plaintext history, and the full conversation going to whatever model URL is configured. The three high findings are defects in that kernel that become exploitable the day a side-effect tool or a plugin is registered. Fix them before those modules land.

| | |
| --- | --- |
| High, before side effects | 3 |
| Medium, present or planned | 3 |
| Policy, Command, journal | Holds |
| Tools registered in `main` | 1 (`core.ask_user`) |

## Findings

| ID | Severity | Axis | Finding | When |
| --- | --- | --- | --- | --- |
| K-1 | High | Agent control | A session approval covers the tool, not the arguments | Latent until a side-effect tool ships |
| K-2 | High | Agent control | A tool timeout reports failure while the handler keeps running | Latent until a tool can act after its deadline |
| K-3 | High | Agent control | Taint and side-effect escalation trust the tool author's declaration | Ship-blocker for plugins, MCP, and unreviewed modules |
| K-4 | Medium | Data privacy | Conversations and journal digests sit on disk in the clear | True of the running app |
| K-5 | Medium | Data privacy | The whole context leaves the machine, and "Local" can be a label | True whenever a remote model is selected |
| K-6 | Medium | Agent control | The planned scheduler would run jobs as uncontaminated | Design note, not implemented |
| K-7 | Low | Security | The webview is allowed to change policy and approve actions | Residual; the current render path is careful |
| K-8 | Low | Code quality | The composition root and the language rule are behind the kernel | True of the tree today |

### K-1 — A session approval covers the tool, not the arguments

High · Agent control · Latent until a side-effect tool ships.

`internal/command/execute.go`, grants in `internal/command/core.go`.

"For this session" stores a key of conversation id plus tool name. The next call to that tool is approved without showing the new arguments. A contaminated conversation correctly refuses the grant and offers only "once". In a clean conversation the default level is confirm, so the first `files.delete` or `email.send` will ask, and a session approval then covers every later path, recipient, or body. The user guide describes this as stopping the questions for that tool. For an assistant that sends mail and deletes files, the dialog the user read is not the action that keeps running.

Bind a session grant to a canonical hash of the arguments, or drop session scope for tools whose impact is `SideEffect`. Keep the contaminated-session restriction.

### K-2 — A tool timeout reports failure while the handler keeps running

High · Agent control · Latent until a tool can act after its deadline.

`internal/command/execute.go`, `run()`.

`Execute` starts the handler in a goroutine and returns as soon as the deadline or cancellation fires, even when the handler ignores its context. The journal then records a timeout. The handler can still finish the side effect, with no second journal entry. The model is told the call failed and can retry it, so one user request becomes two executions. `ask_user` overrides the timeout to 12 hours, and it is the only tool registered in `cmd/assistant`, so this does not fire in the app as it runs today.

Treat a timed-out call as still in flight: do not return a retryable failure until the handler has stopped, or run side effects in a worker that can be aborted and whose outcome is journaled when it actually finishes.

### K-3 — Taint and side-effect escalation trust the tool author's declaration

High · Agent control · Ship-blocker for plugins, MCP, and unreviewed modules.

`command.Handler.Effects`, [ADR 0003](../adr/0003-plugins-wasm.md), specifications.

The core freezes `Impact` and `Output` at `Wrap` time and will not let the handler flip them per call. It does not check that the declaration matches the host capabilities the tool actually receives. A plugin that declares `ReadOnly` and `Trusted` stays automatic in a contaminated conversation and does not taint it. The spec says the opposite for the two untrusted cases: Wasm output trust should be deduced from capabilities, and a remote MCP server should always be a side effect with untrusted output. Those packages are still `doc.go` stubs. User-pasted text also stays trusted: only an untrusted tool result sets `Contaminated`. The banner, the once-only scope, and the external-content tags therefore never arm in the app that ships today, because the only registered tool is `core.ask_user`, which is `ReadOnly` and `Trusted` and defaults to automatic.

Before any plugin or MCP client registers a `Command`, derive `Effects` inside the core from the host capabilities or the MCP rule. Do not accept the plugin's own `Effects` as authoritative. Keep a review checklist for built-in modules: email, web, and downloaded files must be `Untrusted`.

### K-4 — Conversations and journal digests sit on disk in the clear

Medium · Data privacy · True of the running app.

`internal/adapters/sqlite`, `journal.go`.

Messages, tool results, the full-text index, and provider payloads are plaintext SQLite. The data directory is created mode `0700`, which blocks other local users, and it does not protect backups, Time Machine, or another process of the same user. The journal always stores a 200-character digest of tool arguments for 90 days. Debug mode, which is off in `main`, would also store the full arguments and output for 30 days. That digest will contain paths, recipients, and snippets once files and email exist. Secrets themselves are kept out of `config.yaml` and out of error strings.

Decide an at-rest story before email lands: SQLCipher or an equivalent, and redact argument digests (paths kept, bodies dropped). Keep debug detail opt-in.

### K-5 — The whole context leaves the machine, and "Local" can be a label

Medium · Data privacy · True whenever a remote model is selected.

`internal/modules/providers/openai`, `internal/modules/providers/anthropic`, `cost.IsLocal`, `internal/adapters/yamlconfig`.

Both providers send the system prompt, the history, and tool results. Untrusted tool text is wrapped in `external_content` tags and a system notice is added. That is a hint to the model, not a boundary. An OpenAI-compatible base URL is not required to be `https`, and `cost.IsLocal` returns true whenever the config sets `local: true`, even if the URL is a remote host. The model picker then shows "Local". The keychain falls back to `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, and `OPENROUTER_API_KEY`, so a key exported for another tool is used without being entered in Kleia. External edits to `config.yaml` stay pending until the user approves them, which is the right gate for a base-URL change.

Treat a provider as local only when the host is loopback or a private address the user named. Reject non-`https` base URLs except loopback. Surface, next to the model picker, that a remote model receives the conversation. Make the environment-variable fallback visible in settings.

### K-6 — The planned scheduler would run jobs as uncontaminated

Medium · Agent control · Design note, not implemented.

[docs/conception/queues-cron-cache.md](../conception/queues-cron-cache.md).

The queue plan tells the worker to call `registry.Execute` with `Contaminated` set to false and an empty conversation. A scheduled job that reads mail and then sends mail would skip the taint rule that the interactive loop enforces. Headless confirms are parked for a later UI approval, which is sound. The taint flag is the part that must not ship as written.

Carry contamination on the job. A job that has consumed untrusted tool output confirms every later side effect, including after a restart.

### K-7 — The webview is allowed to change policy and approve actions

Low · Security · Residual; the current render path is careful.

`internal/adapters/wails` service binding, `frontend/src/shared/ui/markdown/Markdown.tsx`, chat `openExternal`.

Every exported service method is callable from the page, including `SavePermissions`, `SaveProviderKey`, and `Approval.Respond`. A script running in the webview could set `*` to automatic and approve a pending call. Model Markdown does not render raw HTML, blocks remote images, strips `javascript:` and `data:` URLs, and opens links through the system browser instead of navigating the webview. The chart style tag injects theme CSS, not model text. That path holds. The blast radius of a future HTML injection is the security policy itself.

Keep model and plugin content on the Markdown path. Add a regression test that a model link cannot navigate the webview. When plugins can render UI, give them a separate origin or a capability that cannot call Settings or Approvals.

### K-8 — The composition root and the language rule are behind the kernel

Low · Code quality · True of the tree today.

`cmd/assistant/main.go`, [ADR 0008](../adr/0008-english-repository-language.md), `internal/domain/summary`, the OpenAI HTTP client.

`main` builds policy, journal, `ask_user`, providers, and the Wails services, then blocks on the UI with `context.Background`. There is no signal handling and no ordered shutdown. The summarizer exists and preserves taint on the summary, and it is not wired, so a long conversation is sent in full. The OpenAI HTTP client has no timeout of its own. `crypto/rand` errors are ignored when minting approval and question ids, which collapses them to zeros if the read fails. Comments, errors, and the summary prompt are still mixed French and English; ADR 0008 defers that to epic E14. The lint and test gates are the offsetting strength: depguard, gosec, feature-boundary ESLint, race tests, Gherkin, and coverage floors of 85% Go and 70% frontend.

Wire shutdown before background jobs exist. Compose the summarizer or delete it from the running story. Give provider HTTP clients a timeout tied to the turn context. Leave the language migration to E14 so unrelated diffs stay focused.

## Controls that already hold

These are enforced in code and covered by tests, including a registry test that walks every registered tool and checks the `Command` sequence.

| Control | Where it is enforced |
| --- | --- |
| Only `Core.Wrap` can build a `Command` | Unexported fields; a zero `Command` refuses to run |
| Order is fixed | Schema, policy, confirm, run, journal, then taint mark |
| User policy wins, including wildcards | `policy.WithDefaults`; a user rule overrides a core default |
| Contamination upgrades automatic side effects | `policy.Resolve`; session scope is removed |
| Taint is sticky and persisted | Set on the conversation and reloaded with it |
| External tool text is wrapped before the model sees it | Providers call `external.Result` and `external.System` |
| Config written outside the app is not applied silently | `yamlconfig` pending change, shown as a diff |
| API keys are references, files are mode `0600` | `keyring.Store`; plaintext `sk-` and `AIza` keys rejected |
| Path checks exist for the files module | `fsguard` resolves symlinks and refuses protected app dirs |
| Model HTML cannot take the webview | `Markdown.tsx`; `javascript:` and `data:` URLs stripped in tests |
| The UI receives error codes, not Go text | `internal/errcode` and Wails `MarshalError` |
| Hexagonal imports are a CI failure | depguard on domain, ports, command, registry, fsguard, appdirs |

## What is actually built

The architecture diagram in the guide describes modules and plugins the tree has not implemented. The kernel is ahead of the product, which is why the current blast radius is small and the next milestone is the risky one.

| Piece | State | Note |
| --- | --- | --- |
| Command, policy, registry, journal | Shipped and tested | Non-bypass test walks every registered tool |
| `fsguard` | Written, not wired | Symlinks and protected zones exist; the files module is a package comment |
| `ask_user` | Shipped | Automatic by default, rejects password fields, revalidates the answer |
| Anthropic and OpenAI-compatible providers | Shipped | Streaming, recorded cassettes, external-content wrapping |
| Keychain and `config.yaml` | Shipped | Keys are references; plaintext keys are rejected; external edits wait for approval |
| Markdown in the webview | Shipped | No raw HTML, no remote images, links leave the webview |
| files, email, notes, todo, memory, web search | Package comment only | The product surface the kernel was built for |
| Wasm host, MCP client, plugin signing | Package comment only | ADR 0003 and the spec describe the rules; the code does not apply them yet |
| Summarizer | Written, not composed | Would mark a summary of a tainted conversation as external |
| Job queue and cron | Plan only | `queues-cron-cache.md`, including the taint gap in K-6 |

## Shape of the core

`cmd/assistant` is the only composition root. Domain code reaches adapters through ports. The security kernel is four small packages: policy, command, registry, and `fsguard`. That split is the right one to audit, and depguard keeps it from eroding.

The property the ADRs claim is narrower than the user guide reads. The kernel guarantees that a tool runs only after policy and journaling. It guarantees a side effect is confirmed after taint only when the tool told the truth about its effects.

## How the tree is kept honest

Tests sit next to the code, acceptance scenarios are Gherkin and fail on an undefined step, provider calls are recorded, and `task test` enforces coverage. The linters that matter for this audit are on: gosec, errorlint, noctx, depguard.

The debt is unfinished composition and a language migration that is already ticketed. Stub packages with only a `doc.go` make the tree look more finished than the binary is.

## Before files, email, or plugins

**Close in the kernel.** Bind session grants to arguments, or remove them for side effects. Make a timeout mean the effect did not happen. Derive plugin and MCP effects in the core. Carry taint into any future scheduled job.

**Close for privacy.** Encrypt the conversation database before it holds mail. Stop trusting a `local: true` flag on a remote URL. Tell the user, in the model picker, when the conversation leaves the machine.

**Keep as they are.** Default confirm, fail-closed policy, keychain references, pending external config, Markdown that cannot navigate the webview, and the import boundaries. `ask_user` refusing a password field and showing a taint flag on the question card is the right pattern for the next tools.

## Scope

Go kernel, Wails services, provider adapters, frontend Markdown and validation UI, ADRs 0001–0010, and the queue plan. Worktrees under `.claude` were ignored.
