package ports

import (
	"context"
	"errors"
)

// ErrWasmUnresolvedImport is returned when a module imports a host module.
// The sandbox provides none: no wasi_snapshot_preview1, no sockets, no host
// functions.
var ErrWasmUnresolvedImport = errors.New("wasm import is not provided")

// ErrWasmMemoryLimit is returned when a call grows guest memory past the
// ceiling passed to WasmSandbox.Compile.
var ErrWasmMemoryLimit = errors.New("wasm memory limit exceeded")

// WasmSandbox compiles WebAssembly that cannot call the host.
// Plugin host functions and directory mounts are not part of this port.
type WasmSandbox interface {
	// Compile validates wasm. A memoryLimitBytes of zero selects the adapter's
	// default ceiling. The guest has no import that raises it.
	Compile(ctx context.Context, wasm []byte, memoryLimitBytes uint64) (WasmModule, error)
}

// WasmModule is a compiled module with no host imports supplied.
type WasmModule interface {
	// Instantiate returns ErrWasmUnresolvedImport when the module imports anything.
	Instantiate(ctx context.Context) (WasmInstance, error)
	// Close releases the compiled module.
	Close(ctx context.Context) error
}

// WasmInstance is one execution of a compiled module.
// A trap or a cancelled call does not Close it.
type WasmInstance interface {
	// Call invokes an exported function. Parameters and results are Wasm values
	// widened to uint64.
	// It returns ErrWasmMemoryLimit when the guest exceeds the memory ceiling,
	// and ctx.Err() when the context is cancelled or its deadline passes.
	Call(ctx context.Context, export string, params []uint64) ([]uint64, error)
	// Close releases the instance.
	Close(ctx context.Context) error
}
