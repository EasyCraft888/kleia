// Package wasmhost runs WebAssembly modules.
//
// Sandbox (ports.WasmSandbox) provides no host functions, no WASI and no
// sockets. Host (ports.WasmHost) links kleia.mcp when the accepted capability
// set contains "modules" (ADR 0034). Python (ports.PythonRuntime) runs
// CPython compiled to WASI on a wazero runtime of its own, with
// wasi_snapshot_preview1 alone, the standard library read-only and a
// private /tmp (ADR 0077).
package wasmhost
