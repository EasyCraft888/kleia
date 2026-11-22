package wasmhost

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"

	"github.com/easycraft/kleia/internal/ports"
)

var errModuleClosed = errors.New("wasmhost: module closed")

var errInstanceClosed = errors.New("wasmhost: instance closed")

// instance is one execution of a compiled module.
// The port never Closes it because a call failed: a trap leaves it in place,
// and a cancelled call is reopened below.
type instance struct {
	rt       wazero.Runtime
	compiled wazero.CompiledModule
	limit    uint64
	mod      api.Module
	exceeded atomic.Bool
}

// Call implements ports.WasmInstance.
func (inst *instance) Call(ctx context.Context, export string, params []uint64) ([]uint64, error) {
	if inst.mod == nil || inst.mod.IsClosed() {
		return nil, errInstanceClosed
	}
	inst.exceeded.Store(false)
	fn := inst.mod.ExportedFunction(export)
	if fn == nil {
		return nil, fmt.Errorf("wasmhost: unknown export %q", export)
	}
	results, err := fn.Call(ctx, params...)
	if inst.mod.IsClosed() {
		// wazero aborts a running guest by closing its module. Open another
		// from the same compiled module so this port instance stays callable.
		// Guest memory and globals from before the abort are not kept.
		if reopenErr := inst.open(context.WithoutCancel(ctx)); reopenErr != nil {
			return nil, fmt.Errorf("wasmhost: reopen: %w", reopenErr)
		}
		if cerr := ctx.Err(); cerr != nil {
			return nil, fmt.Errorf("wasmhost: %w", cerr)
		}
	}
	if inst.exceeded.Load() {
		return nil, ports.ErrWasmMemoryLimit
	}
	if err != nil {
		return nil, fmt.Errorf("wasmhost: call %s: %w", export, err)
	}
	return results, nil
}

// Close implements ports.WasmInstance.
func (inst *instance) Close(ctx context.Context) error {
	if inst.mod == nil {
		return nil
	}
	mod := inst.mod
	inst.mod = nil
	if err := mod.Close(ctx); err != nil {
		return fmt.Errorf("wasmhost: close instance: %w", err)
	}
	return nil
}

func (inst *instance) open(ctx context.Context) error {
	allocCtx := withMemoryLimit(ctx, inst.limit, &inst.exceeded)
	mod, err := inst.rt.InstantiateModule(allocCtx, inst.compiled, wazero.NewModuleConfig())
	if err != nil {
		if unresolvedImport(err) {
			return ports.ErrWasmUnresolvedImport
		}
		return fmt.Errorf("wasmhost: instantiate: %w", err)
	}
	inst.mod = mod
	return nil
}

func unresolvedImport(err error) bool {
	return strings.Contains(err.Error(), "not instantiated")
}
