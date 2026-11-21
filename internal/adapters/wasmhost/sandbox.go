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
	rt wazero.Runtime
}

// New returns a sandbox. Calls are aborted when their context ends; the
// port instance stays open (see instance.Call).
func New() *Sandbox {
	cfg := wazero.NewRuntimeConfig().WithCloseOnContextDone(true)
	return &Sandbox{rt: wazero.NewRuntimeWithConfig(context.Background(), cfg)}
}

var _ ports.WasmSandbox = (*Sandbox)(nil)

// Compile implements ports.WasmSandbox.
func (s *Sandbox) Compile(ctx context.Context, wasm []byte, memoryLimitBytes uint64) (ports.WasmModule, error) {
	if memoryLimitBytes == 0 {
		memoryLimitBytes = defaultMemoryLimitBytes
	}
	compiled, err := s.rt.CompileModule(ctx, wasm)
	if err != nil {
		return nil, fmt.Errorf("wasmhost: compile: %w", err)
	}
	return &module{rt: s.rt, compiled: compiled, limit: memoryLimitBytes}, nil
}

type module struct {
	rt       wazero.Runtime
	compiled wazero.CompiledModule
	limit    uint64
}

// Instantiate implements ports.WasmModule. No host module is registered, so
// any import — including wasi_snapshot_preview1 path_open and sock_accept —
// fails with ports.ErrWasmUnresolvedImport.
func (m *module) Instantiate(ctx context.Context) (ports.WasmInstance, error) {
	if m.compiled == nil {
		return nil, errModuleClosed
	}
	inst := &instance{rt: m.rt, compiled: m.compiled, limit: m.limit}
	if err := inst.open(ctx); err != nil {
		return nil, err
	}
	if inst.exceeded.Load() {
		_ = inst.Close(ctx)
		return nil, ports.ErrWasmMemoryLimit
	}
	return inst, nil
}

// Close implements ports.WasmModule.
func (m *module) Close(ctx context.Context) error {
	if m.compiled == nil {
		return nil
	}
	compiled := m.compiled
	m.compiled = nil
	if err := compiled.Close(ctx); err != nil {
		return fmt.Errorf("wasmhost: close module: %w", err)
	}
	return nil
}
