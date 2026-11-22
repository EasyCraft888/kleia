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
func (h *Host) Compile(ctx context.Context, wasm []byte, memoryLimitBytes uint64) (ports.WasmHostModule, error) {
	if memoryLimitBytes == 0 {
		memoryLimitBytes = defaultMemoryLimitBytes
	}
	cfg := wazero.NewRuntimeConfig().WithCloseOnContextDone(true)
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	compiled, err := rt.CompileModule(ctx, wasm)
	if err != nil {
		_ = rt.Close(ctx)
		return nil, fmt.Errorf("wasmhost: compile: %w", err)
	}
	return &hostModule{rt: rt, compiled: compiled, limit: memoryLimitBytes}, nil
}

type hostModule struct {
	rt       wazero.Runtime
	compiled wazero.CompiledModule
	limit    uint64
}

// Instantiate implements ports.WasmHostModule.
func (m *hostModule) Instantiate(ctx context.Context, spec ports.WasmGuestSpec) (ports.WasmGuest, error) {
	if m.compiled == nil {
		return nil, errModuleClosed
	}
	g := &guest{
		rt:       m.rt,
		compiled: m.compiled,
		limit:    m.limit,
		pluginID: spec.PluginID,
		call:     spec.MCP,
	}
	if accepted(spec.Capabilities, capabilityModules) {
		if err := g.link(ctx); err != nil {
			return nil, err
		}
	}
	if err := g.open(ctx); err != nil {
		return nil, err
	}
	if g.exceeded.Load() {
		_ = g.Close(ctx)
		return nil, ports.ErrWasmMemoryLimit
	}
	return g, nil
}

// Close implements ports.WasmHostModule. It closes the runtime that owns the
// compiled module and the kleia host module.
func (m *hostModule) Close(ctx context.Context) error {
	if m.rt == nil {
		return nil
	}
	rt := m.rt
	m.rt = nil
	m.compiled = nil
	if err := rt.Close(ctx); err != nil {
		return fmt.Errorf("wasmhost: close module: %w", err)
	}
	return nil
}

type guest struct {
	rt       wazero.Runtime
	compiled wazero.CompiledModule
	limit    uint64
	pluginID string
	call     func(context.Context, string, []byte) ([]byte, error)
	mod      api.Module
	exceeded atomic.Bool
	mu       sync.Mutex
}

func (g *guest) link(ctx context.Context) error {
	_, err := g.rt.NewHostModuleBuilder(importModule).
		NewFunctionBuilder().
		WithGoModuleFunction(
			api.GoModuleFunc(g.onImport),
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
func (g *guest) onImport(ctx context.Context, mod api.Module, stack []uint64) {
	if len(stack) < 2 {
		panic(errStack)
	}
	ptr := api.DecodeU32(stack[0])
	length := api.DecodeU32(stack[1])
	if ptr == 0 && length == 0 {
		panic(errEmptyExchange)
	}
	if err := ctx.Err(); err != nil {
		panic(err)
	}
	mem := mod.Memory()
	if mem == nil {
		panic(errNoMemory)
	}
	buf, ok := mem.Read(ptr, length)
	if !ok {
		panic(errMemoryBounds)
	}
	req := append([]byte(nil), buf...)
	if g.call == nil {
		panic(errNoMCP)
	}
	resp, err := g.call(ctx, g.pluginID, req)
	if err != nil {
		panic(err)
	}
	if len(resp) == 0 {
		panic(errEmptyExchange)
	}
	if uint64(len(resp)) > math.MaxUint32 {
		panic(errTooLarge)
	}
	alloc := mod.ExportedFunction(exportAlloc)
	if alloc == nil {
		panic(errMissingAlloc)
	}
	out, err := alloc.Call(ctx, uint64(len(resp)))
	if err != nil {
		panic(err)
	}
	if len(out) != 1 {
		panic(errMissingAlloc)
	}
	outPtr := api.DecodeU32(out[0])
	if !mem.Write(outPtr, resp) {
		panic(errMemoryBounds)
	}
	stack[0] = api.EncodeU32(outPtr)
	// Length was rejected above when it does not fit in a Wasm i32.
	stack[1] = api.EncodeU32(uint32(len(resp))) //nolint:gosec // bounded by math.MaxUint32
}

// Exchange implements ports.WasmGuest.
func (g *guest) Exchange(ctx context.Context, request []byte) ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(request) == 0 {
		return nil, errEmptyExchange
	}
	if uint64(len(request)) > math.MaxUint32 {
		return nil, errTooLarge
	}
	allocRes, err := g.callExport(ctx, exportAlloc, uint64(len(request)))
	if err != nil {
		return nil, err
	}
	if len(allocRes) != 1 {
		return nil, errMissingAlloc
	}
	ptr := api.DecodeU32(allocRes[0])
	if g.mod == nil || g.mod.Memory() == nil || !g.mod.Memory().Write(ptr, request) {
		return nil, errMemoryBounds
	}
	out, err := g.callExport(ctx, exportMCP, uint64(ptr), uint64(len(request)))
	if err != nil {
		return nil, err
	}
	if len(out) != 2 {
		return nil, errEmptyExchange
	}
	resPtr := api.DecodeU32(out[0])
	resLen := api.DecodeU32(out[1])
	if resPtr == 0 && resLen == 0 {
		return nil, errEmptyExchange
	}
	if g.mod.Memory() == nil {
		return nil, errNoMemory
	}
	buf, ok := g.mod.Memory().Read(resPtr, resLen)
	if !ok {
		return nil, errMemoryBounds
	}
	return append([]byte(nil), buf...), nil
}

// Close implements ports.WasmGuest.
func (g *guest) Close(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.close(ctx)
}

func (g *guest) close(ctx context.Context) error {
	if g.mod == nil {
		return nil
	}
	mod := g.mod
	g.mod = nil
	if err := mod.Close(ctx); err != nil {
		return fmt.Errorf("wasmhost: close instance: %w", err)
	}
	return nil
}

func (g *guest) callExport(ctx context.Context, export string, params ...uint64) ([]uint64, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("wasmhost: %w", err)
	}
	if g.mod == nil || g.mod.IsClosed() {
		return nil, errInstanceClosed
	}
	g.exceeded.Store(false)
	fn := g.mod.ExportedFunction(export)
	if fn == nil {
		return nil, fmt.Errorf("wasmhost: unknown export %q", export)
	}
	results, err := fn.Call(ctx, params...)
	if g.mod.IsClosed() {
		// wazero aborts a running guest by closing its module. Open another
		// from the same compiled module so this guest stays callable.
		// Guest memory from before the abort is not kept.
		if reopenErr := g.open(context.WithoutCancel(ctx)); reopenErr != nil {
			return nil, fmt.Errorf("wasmhost: reopen: %w", reopenErr)
		}
		if cerr := ctx.Err(); cerr != nil {
			return nil, fmt.Errorf("wasmhost: %w", cerr)
		}
	}
	if g.exceeded.Load() {
		return nil, ports.ErrWasmMemoryLimit
	}
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return nil, fmt.Errorf("wasmhost: %w", cerr)
		}
		return nil, fmt.Errorf("wasmhost: call %s: %w", export, err)
	}
	return results, nil
}

func (g *guest) open(ctx context.Context) error {
	if g.compiled == nil {
		return errModuleClosed
	}
	allocCtx := withMemoryLimit(ctx, g.limit, &g.exceeded)
	mod, err := g.rt.InstantiateModule(allocCtx, g.compiled, wazero.NewModuleConfig())
	if err != nil {
		if unresolvedImport(err) {
			return ports.ErrWasmUnresolvedImport
		}
		return fmt.Errorf("wasmhost: instantiate: %w", err)
	}
	g.mod = mod
	return nil
}

func accepted(caps []string, name string) bool {
	for _, c := range caps {
		if c == name {
			return true
		}
	}
	return false
}
