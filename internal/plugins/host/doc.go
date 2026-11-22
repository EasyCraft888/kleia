// Package host loads a Wasm plugin through ports.WasmHost and registers its
// tools on the registry. Every plugin tool, and every module tool the guest
// calls, goes through Command (ADR 0034).
package host
