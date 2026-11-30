package wasmhost

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"sync/atomic"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"

	"github.com/easycraft/kleia/internal/ports"
)

const (
	importModule      = "kleia"
	importMCP         = "mcp"
	capabilityModules = "modules"
	exportAlloc       = "alloc"
	exportMCP         = "mcp"
)

var (
	errEmptyExchange = errors.New("wasmhost: empty exchange")
	errNoMemory      = errors.New("wasmhost: guest has no memory")
	errMemoryBounds  = errors.New("wasmhost: memory out of bounds")
	errMissingAlloc  = errors.New("wasmhost: alloc is not exported")
	errNoMCP         = errors.New("wasmhost: mcp callback is missing")
	errStack         = errors.New("wasmhost: host stack is short")
	errTooLarge      = errors.New("wasmhost: exchange is too large")
)

// Host links kleia.mcp for guests whose accepted capabilities include modules.
type Host struct{}

// NewHost returns a host. Each compiled module has its own runtime, so each
// guest can import the module name kleia.
func NewHost() *Host { return &Host{} }

var (
	_ ports.WasmHost       = (*Host)(nil)
	_ ports.WasmHostModule = (*hostModule)(nil)
	_ ports.WasmGuest      = (*guest)(nil)
)

// Compile implements ports.WasmHost.
func (host *Host) Compile(ctx context.Context, wasm []byte, memoryLimitBytes uint64) (ports.WasmHostModule, error) {
	if memoryLimitBytes == 0 {
		memoryLimitBytes = defaultMemoryLimitBytes
	}
	config := wazero.NewRuntimeConfig().WithCloseOnContextDone(true)
	runtime := wazero.NewRuntimeWithConfig(ctx, config)
	compiled, err := runtime.CompileModule(ctx, wasm)
	if err != nil {
		_ = runtime.Close(ctx)
		return nil, fmt.Errorf("wasmhost: compile: %w", err)
	}
	return &hostModule{runtime: runtime, compiled: compiled, limit: memoryLimitBytes}, nil
}

type hostModule struct {
	runtime  wazero.Runtime
	compiled wazero.CompiledModule
	limit    uint64
}

// Instantiate implements ports.WasmHostModule.
func (module *hostModule) Instantiate(ctx context.Context, spec ports.WasmGuestSpec) (ports.WasmGuest, error) {
	if module.compiled == nil {
		return nil, errModuleClosed
	}
	guest := &guest{
		runtime:  module.runtime,
		compiled: module.compiled,
		limit:    module.limit,
		pluginID: spec.PluginID,
		call:     spec.MCP,
	}
	if accepted(spec.Capabilities, capabilityModules) {
		if err := guest.link(ctx); err != nil {
			return nil, err
		}
	}
	if err := guest.open(ctx); err != nil {
		return nil, err
	}
	if guest.exceeded.Load() {
		_ = guest.Close(ctx)
		return nil, ports.ErrWasmMemoryLimit
	}
	return guest, nil
}

// Close implements ports.WasmHostModule. It closes the runtime that owns the
// compiled module and the kleia host module.
func (module *hostModule) Close(ctx context.Context) error {
	if module.runtime == nil {
		return nil
	}
	runtime := module.runtime
	module.runtime = nil
	module.compiled = nil
	if err := runtime.Close(ctx); err != nil {
		return fmt.Errorf("wasmhost: close module: %w", err)
	}
	return nil
}

type guest struct {
	runtime  wazero.Runtime
	compiled wazero.CompiledModule
	limit    uint64
	pluginID string
	call     func(context.Context, string, []byte) ([]byte, error)
	module   api.Module
	exceeded atomic.Bool
	mu       sync.Mutex
}

func (guest *guest) link(ctx context.Context) error {
	_, err := guest.runtime.NewHostModuleBuilder(importModule).
		NewFunctionBuilder().
		WithGoModuleFunction(
			api.GoModuleFunc(guest.onImport),
			[]api.ValueType{api.ValueTypeI32, api.ValueTypeI32},
			[]api.ValueType{api.ValueTypeI32, api.ValueTypeI32},
		).
		Export(importMCP).
		Instantiate(ctx)
	if err != nil {
		return fmt.Errorf("wasmhost: link: %w", err)
	}
	return nil
}

// onImport is kleia.mcp. wazero has no error result on a host function:
// a failure panics and the guest call returns that error.
func (guest *guest) onImport(ctx context.Context, module api.Module, stack []uint64) {
	if len(stack) < 2 {
		panic(errStack)
	}
	pointer := api.DecodeU32(stack[0])
	length := api.DecodeU32(stack[1])
	if pointer == 0 && length == 0 {
		panic(errEmptyExchange)
	}
	if err := ctx.Err(); err != nil {
		panic(err)
	}
	memory := module.Memory()
	if memory == nil {
		panic(errNoMemory)
	}
	buffer, ok := memory.Read(pointer, length)
	if !ok {
		panic(errMemoryBounds)
	}
	request := append([]byte(nil), buffer...)
	if guest.call == nil {
		panic(errNoMCP)
	}
	response, err := guest.call(ctx, guest.pluginID, request)
	if err != nil {
		panic(err)
	}
	if len(response) == 0 {
		panic(errEmptyExchange)
	}
	if uint64(len(response)) > math.MaxUint32 {
		panic(errTooLarge)
	}
	alloc := module.ExportedFunction(exportAlloc)
	if alloc == nil {
		panic(errMissingAlloc)
	}
	out, err := alloc.Call(ctx, uint64(len(response)))
	if err != nil {
		panic(err)
	}
	if len(out) != 1 {
		panic(errMissingAlloc)
	}
	outputPointer := api.DecodeU32(out[0])
	if !memory.Write(outputPointer, response) {
		panic(errMemoryBounds)
	}
	stack[0] = api.EncodeU32(outputPointer)
	// Length was rejected above when it does not fit in a Wasm i32.
	stack[1] = api.EncodeU32(uint32(len(response))) //nolint:gosec // bounded by math.MaxUint32
}

// Exchange implements ports.WasmGuest.
func (guest *guest) Exchange(ctx context.Context, request []byte) ([]byte, error) {
	guest.mu.Lock()
	defer guest.mu.Unlock()
	if len(request) == 0 {
		return nil, errEmptyExchange
	}
	if uint64(len(request)) > math.MaxUint32 {
		return nil, errTooLarge
	}
	allocated, err := guest.callExport(ctx, exportAlloc, uint64(len(request)))
	if err != nil {
		return nil, err
	}
	if len(allocated) != 1 {
		return nil, errMissingAlloc
	}
	pointer := api.DecodeU32(allocated[0])
	if guest.module == nil || guest.module.Memory() == nil || !guest.module.Memory().Write(pointer, request) {
		return nil, errMemoryBounds
	}
	out, err := guest.callExport(ctx, exportMCP, uint64(pointer), uint64(len(request)))
	if err != nil {
		return nil, err
	}
	if len(out) != 2 {
		return nil, errEmptyExchange
	}
	resultPointer := api.DecodeU32(out[0])
	resultLength := api.DecodeU32(out[1])
	if resultPointer == 0 && resultLength == 0 {
		return nil, errEmptyExchange
	}
	if guest.module.Memory() == nil {
		return nil, errNoMemory
	}
	buffer, ok := guest.module.Memory().Read(resultPointer, resultLength)
	if !ok {
		return nil, errMemoryBounds
	}
	return append([]byte(nil), buffer...), nil
}

// Close implements ports.WasmGuest.
func (guest *guest) Close(ctx context.Context) error {
	guest.mu.Lock()
	defer guest.mu.Unlock()
	return guest.close(ctx)
}

func (guest *guest) close(ctx context.Context) error {
	if guest.module == nil {
		return nil
	}
	module := guest.module
	guest.module = nil
	if err := module.Close(ctx); err != nil {
		return fmt.Errorf("wasmhost: close instance: %w", err)
	}
	return nil
}

func (guest *guest) callExport(ctx context.Context, export string, parameters ...uint64) ([]uint64, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("wasmhost: %w", err)
	}
	if guest.module == nil || guest.module.IsClosed() {
		return nil, errInstanceClosed
	}
	guest.exceeded.Store(false)
	function := guest.module.ExportedFunction(export)
	if function == nil {
		return nil, fmt.Errorf("wasmhost: unknown export %q", export)
	}
	results, err := function.Call(ctx, parameters...)
	if guest.module.IsClosed() {
		// wazero aborts a running guest by closing its module. Open another
		// from the same compiled module so this guest stays callable.
		// Guest memory from before the abort is not kept.
		if reopenErr := guest.open(context.WithoutCancel(ctx)); reopenErr != nil {
			return nil, fmt.Errorf("wasmhost: reopen: %w", reopenErr)
		}
		if closeErr := ctx.Err(); closeErr != nil {
			return nil, fmt.Errorf("wasmhost: %w", closeErr)
		}
	}
	if guest.exceeded.Load() {
		return nil, ports.ErrWasmMemoryLimit
	}
	if err != nil {
		if closeErr := ctx.Err(); closeErr != nil {
			return nil, fmt.Errorf("wasmhost: %w", closeErr)
		}
		return nil, fmt.Errorf("wasmhost: call %s: %w", export, err)
	}
	return results, nil
}

func (guest *guest) open(ctx context.Context) error {
	if guest.compiled == nil {
		return errModuleClosed
	}
	allocCtx := withMemoryLimit(ctx, guest.limit, &guest.exceeded)
	module, err := guest.runtime.InstantiateModule(allocCtx, guest.compiled, wazero.NewModuleConfig())
	if err != nil {
		if unresolvedImport(err) {
			return ports.ErrWasmUnresolvedImport
		}
		return fmt.Errorf("wasmhost: instantiate: %w", err)
	}
	guest.module = module
	return nil
}

func accepted(capabilities []string, name string) bool {
	for _, capability := range capabilities {
		if capability == name {
			return true
		}
	}
	return false
}
