package ports

import "context"

// WasmHost compiles a guest and links kleia.mcp when the accepted capability
// set contains "modules" (ADR 0014). WasmSandbox is the port that links nothing.
type WasmHost interface {
	// Compile validates wasm. A memoryLimitBytes of zero selects the adapter's
	// default ceiling. The guest has no import that raises it.
	Compile(ctx context.Context, wasm []byte, memoryLimitBytes uint64) (WasmHostModule, error)
}

// WasmHostModule is a compiled guest that can be instantiated once with a
// host spec.
type WasmHostModule interface {
	// Instantiate stores spec.PluginID on the instance. kleia.mcp is linked
	// only when spec.Capabilities contains "modules". Any other import,
	// including kleia.mcp when that capability was not accepted, returns
	// ErrWasmUnresolvedImport.
	Instantiate(ctx context.Context, spec WasmGuestSpec) (WasmGuest, error)
	// Close releases the compiled module.
	Close(ctx context.Context) error
}

// WasmGuestSpec is fixed at instantiation. PluginID is the caller id the
// host function reports. The guest cannot replace it.
type WasmGuestSpec struct {
	PluginID string
	// Capabilities is the accepted set. "modules" links kleia.mcp.
	Capabilities []string
	// MCP handles one kleia.mcp request. pluginID is the id stored on the
	// instance. A nil MCP is valid when the guest never calls the import.
	MCP func(ctx context.Context, pluginID string, request []byte) ([]byte, error)
}

// WasmGuest is one execution of a compiled module.
// A trap or a cancelled call does not Close it. Guest memory does not
// survive a cancel.
type WasmGuest interface {
	// Exchange calls alloc, writes request at the returned offset, then calls
	// mcp. A zero pointer and zero length is an error. A cancelled call or a
	// deadline returns ctx.Err().
	Exchange(ctx context.Context, request []byte) ([]byte, error)
	// Close releases the instance.
	Close(ctx context.Context) error
}
