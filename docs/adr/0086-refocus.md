# 0086 – Refocus: a core, one default adapter and one alternative per port

- Status: accepted; superseded in part by [0087](0087-code-execution.md)
  (programs run for the model: model-written Python in WebAssembly) and
  [0099](0099-programs-back.md) (the CLI runner, its profiles and the
  bash tool come back)
- Date: 2026-12-02
- Supersedes: [0003](0003-wasm-plugins.md),
  [0031](0031-wasm-plugin-crash.md),
  [0032](0032-plugin-acceptance-marker.md),
  [0033](0033-plugin-archive.md), [0034](0034-wasm-host-abi.md),
  [0035](0035-plugin-signature-envelope.md),
  [0053](0053-allowlisted-cli-runner.md),
  [0054](0054-bash-tool-sandbox.md), [0082](0082-projects.md)
- Supersedes in part: [0004](0004-mcp-rather-than-grpc.md) (MCP as the
  protocol of Wasm and privileged plugins; MCP servers stay),
  [0014](0014-local-semantic-search.md) (the embedded llama-server),
  [0025](0025-tool-warnings-in-the-journal.md) (the facts 0054 added to
  the journal), [0057](0057-provider-choice-per-capability.md) (the
  per-type document routing table and the vision, OCR and docling modules
  on the desktop), [0058](0058-qdrant-knowledge-index.md) and
  [0083](0083-qdrant-over-grpc.md) (the desktop setting that points at the
  user's own Qdrant server; the adapter stays for the toolkit gateway),
  [0064](0064-search-scopes.md),
  [0069](0069-conversation-settings-and-policy-resolution.md) and
  [0079](0079-permission-constraints-and-requests.md) (what 0082 added to
  them: the scope of a project conversation, the project in the resolution
  chain, the `project` grant scope)

## Context

Kleia was specified as a small core: a conversation, an agent loop, a
validation window, and a few modules delivered in waves (files, tasks,
notes; web search and memory; emails). Thirty epics later the code holds
about 103,000 lines of Go outside the tests, and much of it sits around
that core: Wasm plugins, a CLI runner and a bash tool, projects, three web
search engines, three stores for the knowledge index, four document
readers.

Breadth outran quality. The bug epic has 55 open bugs, QA fails on
dictation and on email accounts, and several of the additions never
worked for a user:

- the Wasm plugins installed from a zip are not started again at launch,
  their supervisor is wired only in tests, and their catalog, development
  kit and native host are empty packages;
- three of the four document readers are registered on the desktop with a
  configuration that is always empty, so only the toolkit can read a PDF;
- the CLI tools are off by default and carry open security tickets.

Each of them still costs its share of every change: scenarios to keep
green, settings to migrate, error codes to translate, guide pages to
update, and a larger surface for the security core to defend.

## Decision

### The rule

**A port keeps its core, one default adapter and one alternative
adapter.** The default is what works with the least setup; the
alternative is there for a user the default cannot serve. Anything beyond
those two is removed.

A feature that is not part of the product's core, and that does not work
end to end for a user, is removed rather than kept half wired.

### A third adapter

A third adapter is added only when all of this holds:

- the two existing adapters pass their acceptance scenarios and their QA
  tickets;
- a named kind of user can be served by neither;
- the adapter comes with its recorded responses or its fake, like the
  others;
- a new ADR records it.

### What is removed

| Area | Kept | Removed |
|---|---|---|
| Plugins | MCP servers, skills, sub-agents | the Wasm plugins: host, archive, signature, acceptance marker, supervisor, SDK |
| Programs | none | the allowlisted CLI runner, its `gh` and `pandoc` profiles, the bash tool and its sandbox |
| Projects | conversations, per-conversation settings, named search scopes | projects |
| Web search | Brave (default), Tavily | SearXNG |
| Knowledge index | local SQLite (default), the Kleia toolkit | the user's own Qdrant server, set on the desktop |
| Document analysis | the Kleia toolkit | the vision model, Mistral OCR and docling modules on the desktop, and the per-type routing table |
| Agent loop | the context budget and the document summaries | the conversation summarizer, which production never wired |

Document analysis keeps a single adapter on the desktop: the toolkit
already puts docling and pandoc behind one address, and a second reader
would be a third way to do the same thing. With no toolkit, the desktop
reads a PDF or an image only through the model's own attachments.

Removal means deleting the code, its tests, its scenarios, its guide
pages and its locale keys. Git history keeps them.

### What is kept as it is

**Model providers** already follow the rule: `anthropic` is the default,
`openai` the alternative, and OpenRouter, LM Studio and Ollama are
presets of the latter.

**Email, calendar and contacts keep all their account kinds.** This is a
recorded exception to the rule: an account kind is not interchangeable
with another, since a user has the mailbox they have. IMAP and SMTP
cannot reach a Microsoft 365 mailbox, and the installed apps are the only
kind that needs no sign-in.

**The toolkit gateway** ([ADR 0084](0084-toolkit-gateway-over-grpc.md))
is untouched. It still uses the docling, pandoc, Qdrant, embedder and
transcriber adapters, which therefore stay in the repository.

Incognito mode, the `server` build tag, the scratchpad and the embedded
help stay.

### Retired configuration

The configuration is read strictly: an unknown key puts Kleia in safe
mode. A key or a value this decision retires must not do that to a user
who upgrades. The loader removes a declared list of retired keys and
values before the strict read, and tells the user once which ones it
ignored. The file itself is rewritten without them at the next save.

### Projects: data and permissions

- A conversation that was in a project stays, as an ordinary conversation.
- A project's name, instructions, rules, grants, folders, scope and
  default model are deleted with it.
- Memories written in a project become global. Two memories with the same
  text in two projects become one.
- A note or a task keeps the `project` key it was written with; nothing
  reads it.
- The `project` field stays in the knowledge index and in the toolkit
  protocol, which only grows. The desktop always writes it empty.

A project's rules were a ceiling under the user's, and its folders
narrowed the files tools. **Without projects, a conversation that was in
one follows the user's own rules and all the allowed folders**, which can
be wider than what the project allowed.

## Consequences

- The security core defends less: no plugin caller, no plugin source of
  contamination, no shell, no program run for the model, one level fewer
  in the policy resolution.
- A user who relied on a project's ceiling has to set per-conversation
  rules instead.
- Reading a PDF or an Office file in `files.read`, in an attachment over
  the budget or in the index needs the toolkit.
- wazero leaves the dependencies.
- The epics and tickets that extended what is removed are closed as not
  planned: plugin kinds (E31), messaging plugins (E43), the remaining CLI
  tickets, the remaining project tickets.
- The specifications and the design brief describe a plugin catalog, a
  plugin editor and a generated interface that have no code. They are
  brought in line with the product separately.
- ADRs 0053 and 0054 justified running the user's programs; if that need
  comes back, MCP servers are the way in.
