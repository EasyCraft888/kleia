package wasmhost

import (
	"context"
	"fmt"

	"github.com/tetratelabs/wazero"

	"github.com/easycraft/kleia/internal/ports"
)

// defaultMemoryLimitBytes is the ceiling Compile uses when memoryLimitBytes
// is zero. The guest cannot raise it, and the number is not configuration.
const defaultMemoryLimitBytes = 32 * 1024 * 1024

// Sandbox compiles and runs Wasm modules with no host access.
type Sandbox struct {
	runtime wazero.Runtime
}

// New returns a sandbox. Calls are aborted when their context ends; the
// port instance stays open (see instance.Call).
func New() *Sandbox {
	config := wazero.NewRuntimeConfig().WithCloseOnContextDone(true)
	return &Sandbox{runtime: wazero.NewRuntimeWithConfig(context.Background(), config)}
}

var _ ports.WasmSandbox = (*Sandbox)(nil)

// Compile implements ports.WasmSandbox.
func (sandbox *Sandbox) Compile(ctx context.Context, wasm []byte, memoryLimitBytes uint64) (ports.WasmModule, error) {
	if memoryLimitBytes == 0 {
		memoryLimitBytes = defaultMemoryLimitBytes
	}
	compiled, err := sandbox.runtime.CompileModule(ctx, wasm)
	if err != nil {
		return nil, fmt.Errorf("wasmhost: compile: %w", err)
	}
	return &module{runtime: sandbox.runtime, compiled: compiled, limit: memoryLimitBytes}, nil
}

type module struct {
	runtime  wazero.Runtime
	compiled wazero.CompiledModule
	limit    uint64
}

// Instantiate implements ports.WasmModule. No host module is registered, so
// any import — including wasi_snapshot_preview1 path_open and sock_accept —
// fails with ports.ErrWasmUnresolvedImport.
func (module *module) Instantiate(ctx context.Context) (ports.WasmInstance, error) {
	if module.compiled == nil {
		return nil, errModuleClosed
	}
	instance := &instance{runtime: module.runtime, compiled: module.compiled, limit: module.limit}
	if err := instance.open(ctx); err != nil {
		return nil, err
	}
	if instance.exceeded.Load() {
		_ = instance.Close(ctx)
		return nil, ports.ErrWasmMemoryLimit
	}
	return instance, nil
}

// Close implements ports.WasmModule.
func (module *module) Close(ctx context.Context) error {
	if module.compiled == nil {
		return nil
	}
	compiled := module.compiled
	module.compiled = nil
	if err := compiled.Close(ctx); err != nil {
		return fmt.Errorf("wasmhost: close module: %w", err)
	}
	return nil
}
