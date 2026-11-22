// Package sdk is the public library for plugin authors.
//
// An author registers tool handlers and calls generated module clients.
// This package does not import the Wasm runtime, internal adapters, or the
// plugin host. The WebAssembly entrypoint is out of scope; a later ticket
// loads a guest.
package sdk
