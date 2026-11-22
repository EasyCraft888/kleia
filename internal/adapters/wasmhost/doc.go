// Package wasmhost runs WebAssembly modules.
//
// Sandbox (ports.WasmSandbox) provides no host functions, no WASI and no
// sockets. Host (ports.WasmHost) links kleia.mcp when the accepted capability
// set contains "modules" (ADR 0034).
package wasmhost
