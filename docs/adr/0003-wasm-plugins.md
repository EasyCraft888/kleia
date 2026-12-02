# 0003 – WebAssembly as the default plugin format

- Status: superseded by [0086](0086-refocus.md)
- Date: 2026-11-21

## Context

Everything beyond the core is a module or a plugin. Plugins are added by the
user, from a remote registry or locally, and have access to sensitive data
(emails, files). A manifest declares their permissions; they still have to
be actually enforced, and not merely displayed.

Go cannot hot-load code reliably: the `plugin` package is fragile (same
version of the compiler and of the dependencies) and does not work on
Windows. Native binaries run as subprocesses work everywhere, but have
access to the whole system: the manifest's permissions are then only a
declaration.

## Decision

Backend plugins are by default WebAssembly modules executed by wazero, in
the application's process:

- no access to files or to the network by default;
- only the host functions declared in the manifest and accepted by the user
  are provided to the module;
- each tool call of a plugin, and each module call by a plugin, goes through
  a `Command` of the core (see 0005);
- memory and time limits per plugin;
- a single `.wasm` file for all systems and architectures.

Two exceptions, explicitly flagged to the user:

- **privileged plugins**: native binaries run as subprocesses for system
  needs (e.g. Docker), with reinforced review and one binary per system;
- **remote MCP servers**: unverifiable, always treated as having side
  effects and untrusted output.

## Consequences

- The manifest's capabilities become a technical guarantee: a read-only
  plugin receives only read-only host functions.
- wazero is written in pure Go: no native dependency, cross-compilation
  preserved.
- Simplified distribution: a single archive per plugin version.
- Trade-off: languages limited to those that compile well to Wasm (Go,
  Rust…); TypeScript will go through an interpreter (QuickJS) after V0.
- Performance cost of Wasm interpretation or compilation, negligible given
  the latency of the models.
- The Go SDK (`pkg/sdk`) must hide the plumbing of the host functions.
