# 0034 – Wasm host ABI

- Status: superseded by [0086](0086-refocus.md)
- Date: 2026-11-22

## Context

[ADR 0003](0003-wasm-plugins.md) runs plugins as WebAssembly and says the
only host functions a module receives are the ones the user accepted.
[ADR 0004](0004-mcp-rather-than-grpc.md) carries MCP on those functions.
[ADR 0005](0005-command-model.md) says every plugin tool call, and every
module tool call a plugin makes, goes through `Command` before the other
side runs.

E11-1 shipped `ports.WasmSandbox`. Its
`Instantiate` provides no host module and returns
`ports.ErrWasmUnresolvedImport` when the guest imports anything. Host
functions are not a flag on that port: a sandbox that sometimes links
imports is no longer a sandbox. `internal/plugins` cannot import
`internal/adapters`, and `cmd/assistant` does not start a plugin yet.
Tests pass the port in.

## Decision

**A second port, `ports.WasmHost`, links the host module.** The same
adapter implements it. `WasmSandbox` stays unchanged.

**Import.** The only host import in this epic is:

```text
kleia.mcp(ptr i32, len i32) -> (ptr i32, len i32)
```

It is linked only when the accepted capability set contains `modules`.
If the guest imports `kleia.mcp` and `modules` was not accepted,
instantiation fails with `ports.ErrWasmUnresolvedImport`. There is no
WASI, no sockets, no file import and no network import.

**Exports.** The guest exports `alloc(len i32) -> ptr i32` and
`mcp(ptr i32, len i32) -> (ptr i32, len i32)`, and has one linear memory.
The host calls `alloc`, writes the request at that offset, then calls
`mcp`. The guest calls `kleia.mcp` the same way: the host function reads
the request, calls `alloc`, writes the response, and returns the offset
and length. Pointers are offsets into the guest memory. A zero pointer
and a zero length is not a success.

**Bytes are JSON-RPC 2.0.** The methods are `initialize`, `tools/list`
and `tools/call`. No other method is required.

- `tools/list` result: `{"tools":[{"name","description","inputSchema"}]}`
- `tools/call` params: `{"name","arguments"}`
- `tools/call` result: `{"content":[{"type":"text","text"}]}`

**Identity.** At instantiation the host stores the plugin id on the
instance. A `tools/call` from the guest is authorized only against the
accepted module-tool list passed at instantiation. The caller appended
to the chain is `{Kind: ports.CallerPlugin, ID: plugin id}` using that
stored id. Any id or token inside the JSON is ignored. The guest cannot
name a different caller.

**Tools.** After instantiate, the host sends `initialize` and
`tools/list`. Each listed tool is wrapped with `command.Core.Wrap` and
registered as `local.<plugin id>.<suffix>`, where the suffix is the tool
name from `tools/list`. The manifest does not contain the `local.`
prefix. Every plugin tool is `SideEffect` and `Untrusted`. The host does
not trust an effects declaration from the guest. `inputSchema` is checked
with `schemaform.CheckSubset`. A tool outside the subset is not
registered, and the plugin fails to start with
`errcode.FormUnsupportedSchema`.

**Calls.** `registry.Execute` of a plugin tool runs `Command` first. If
the tool is forbidden, the guest is not called. The relay's `Run` is what
calls the guest `tools/call`. When the guest calls `kleia.mcp` with
`tools/call` and the name is in the accepted list, the host calls
`registry.Execute` for that module tool. The chain is the current
`command.Invocation` (from `command.InvocationFrom`) with the plugin
caller appended. If there is no invocation, the chain is only that
caller. If the name is not in the accepted list, `registry.Execute` is
not called and the guest receives a JSON-RPC error.

**Cancellation.** A cancelled or deadline-exceeded call returns
`ctx.Err()` and is not a lifecycle crash. Guest memory is not assumed to
survive a cancel: the sandbox replaces the instance on cancel.

## Consequences

- A module with no imports still runs on `WasmSandbox`. A module that
  imports `kleia.mcp` needs `WasmHost` and the accepted capability
  `modules`.
- `internal/plugins/host` speaks JSON-RPC through the port. It does not
  import the adapter. The acceptance test wires `internal/adapters/wasmhost`.
- The guest cannot choose its caller, its effects, or a module tool the
  user did not accept. Both directions still go through `Command`.
- Nothing in the application starts a plugin. A later ticket wires
  `cmd/assistant`.
