# 0004 – MCP rather than gRPC for the plugin protocol

- Status: accepted; superseded in part by [0086](0086-refocus.md)
  (the protocol of Wasm and privileged plugins)
- Date: 2026-11-21

## Context

A plugin exposes tools (name, description, JSON schema of the arguments)
that the core presents to the model, and can in return call the tools of the
host's modules (`files.read`, `email.send`…). A protocol is needed between
the host and the plugin, whether it is a Wasm module, a privileged binary
run as a subprocess or a remote server.

Options considered:

- **gRPC with hashicorp/go-plugin**: proven, typed, fast. But it assumes a
  subprocess and a local port, protobuf files to maintain, and it opens onto
  no ecosystem of existing tools.
- **MCP (Model Context Protocol)**: designed precisely to expose tools to
  models, with discovery (handshake, list of tools), JSON schemas, and
  bidirectional operation. Large ecosystem of existing servers.

## Decision

Plugins expose their tools according to the MCP protocol:

- Wasm plugins: MCP carried by the host functions;
- privileged plugins: MCP over stdio;
- remote servers: MCP through the `internal/adapters/mcpclient` adapter.

Plugins call the modules through an MCP server of the host, on a dedicated
channel protected by a token. Typing on the author's side is provided by the
SDK's generated clients (`pkg/sdk`, `tools/codegen`) from the schemas of the
tools.

## Consequences

- Compatibility with the whole MCP ecosystem: an existing MCP server becomes
  a plugin without adaptation.
- Plugins written in any language that has an MCP implementation.
- No network port opened for local plugins.
- The shape of the tools (JSON schema) is the same for the model, for the
  modules and for the plugins.
- gRPC's higher performance has no effect given the latency of the models.
- Trade-off: no strong typing on the wire; the arguments have to be
  validated against the schema on each call (done by the `Command`, see
  0005) and the evolutions of the MCP specification have to be followed.
