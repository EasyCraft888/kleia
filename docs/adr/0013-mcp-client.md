# 0013 – MCP client: the official Go SDK, and MCP tools are never trusted

- Status: accepted
- Date: 2026-11-22
- Supplements: [ADR 0004](0004-mcp-rather-than-grpc.md)

## Context

[ADR 0004](0004-mcp-rather-than-grpc.md) makes MCP the protocol of plugins
and plans an adapter, `internal/adapters/mcpclient`, for the MCP servers the
user declares. E8-8 delivers it: a local server started as a subprocess
(stdio) or a remote one (Streamable HTTP), whose tools are offered to the
assistant.

Two questions were open: which Go implementation of MCP, and how much the
core trusts what a server declares and returns.

Libraries considered:

- **`github.com/modelcontextprotocol/go-sdk`**, the official SDK: client and server, stdio (`CommandTransport`), Streamable
  HTTP, in-memory transports for tests, `tools/list_changed`, cancellation
  sent to the server when a call's context ends (`notifications/cancelled`).
  v1.8.0 is the latest stable version and follows the specification closely
  (2025-11-25 and 2026-07-28 protocols).
- **`mark3labs/mcp-go`**: older and widely used, but a second, unofficial
  reading of the specification, with its own API to follow.

A server is code we did not write. A local one runs with the user's rights;
a remote one receives the arguments of every call. Neither its tool
descriptions nor its results can be verified.

## Decision

**Library.** `github.com/modelcontextprotocol/go-sdk` v1.8.0, imported only
by `internal/adapters/mcpclient` (and its tests). The core (`command`,
`registry`, `ports`) does not know it.

**Tools.** Each tool of a server is a `command.Handler` named
`<server>.<tool>`, wrapped by `Core.Wrap` like a module's:

- the server id matches `^[a-z0-9_]+$` (checked in the settings); the tool
  name is lowercased and every character other than `a-z`, `0-9` and `_`
  becomes `_`. Of two tools with the same name once normalised, the first in
  the order of their names registers, the other is skipped
  (`mcp.name_collision`). A server whose id is already the prefix of other
  tools (a module's) is refused with the same code, and its prefix is never
  removed from the registry;
- the server's `inputSchema` is the Command's schema: argument validation
  happens before the server is reached. A schema outside the subset of
  generated forms ([ADR 0009](0009-generated-forms-json-schema.md)) skips
  that tool (`mcp.invalid_schema`); the server's other tools register;
- `tools/list_changed` lists the tools again and replaces the server's
  tools in the registry; a call in flight keeps the Command it started with.

**Trust.** Every MCP tool, local or remote, declares
`Impact: SideEffect` and `Output: Untrusted`. No module default applies to
them: with no rule of the user, every call asks for validation, and every
result taints the conversation
([ADR 0005](0005-command-model.md), [ADR 0012](0012-handler-raises-untrusted-mark.md)).
Tool annotations of the server (`readOnlyHint`…) are ignored: they are
claims, not guarantees.

**Local servers** are privileged plugins in the sense of
[ADR 0003](0003-wasm-plugins.md): the program the user declares runs with the
user's rights. It gets only its own variables plus the few a program needs
to run (`PATH`, `HOME`, the locale, the temporary folder…), never the rest
of Kleia's environment, which may hold `KLEIA_SECRET_…` or
`ANTHROPIC_API_KEY` fallbacks.

**Remote servers** receive the arguments of every call: the settings warn
that data leaves the machine.

**Secrets.** A variable or a header marked secret is written
`secret: true` in the configuration file, without its value; the value is in
the keychain under `mcp/<server>/<env|header>/<name in lowercase>`, derived
from the configuration, so nothing else is stored.

**Lifecycle.** Each server is supervised on its own: a failure to start
(`mcp.start_failed`), to complete the handshake (`mcp.handshake_failed`) or
a lost connection (`mcp.crashed`) removes its tools and is retried after
1 s, doubled each time up to 60 s; the sequence starts again after a
connection that lasted a minute. The other servers are not touched. A call
is bounded by the Command's time limit; its end, or the user's stop,
cancels the request on the server. A change of the settings restarts the
changed servers only.

## Consequences

- Any MCP server works without a dedicated module, through the same
  security core as the built-in tools.
- An MCP tool always asks the user and always taints the conversation,
  until the user sets its rule: safe by default, noisier than a module.
- Servers whose schemas use what generated forms do not support (`anyOf`,
  nested arrays of objects…) lose those tools, shown with
  `mcp.invalid_schema`, until the subset grows.
- We follow the SDK's releases and the specification's revisions; the
  in-memory transports keep the acceptance scenarios free of subprocesses
  and network.
- Plugins (E11) will reuse the adapter for their MCP channel, with the
  trust their capabilities give them.
