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
	runtime  wazero.Runtime
	compiled wazero.CompiledModule
	limit    uint64
	module   api.Module
	exceeded atomic.Bool
}

// Call implements ports.WasmInstance.
func (instance *instance) Call(ctx context.Context, export string, parameters []uint64) ([]uint64, error) {
	if instance.module == nil || instance.module.IsClosed() {
		return nil, errInstanceClosed
	}
	instance.exceeded.Store(false)
	function := instance.module.ExportedFunction(export)
	if function == nil {
		return nil, fmt.Errorf("wasmhost: unknown export %q", export)
	}
	results, err := function.Call(ctx, parameters...)
	if instance.module.IsClosed() {
		// wazero aborts a running guest by closing its module. Open another
		// from the same compiled module so this port instance stays callable.
		// Guest memory and globals from before the abort are not kept.
		if reopenErr := instance.open(context.WithoutCancel(ctx)); reopenErr != nil {
			return nil, fmt.Errorf("wasmhost: reopen: %w", reopenErr)
		}
		if closeErr := ctx.Err(); closeErr != nil {
			return nil, fmt.Errorf("wasmhost: %w", closeErr)
		}
	}
	if instance.exceeded.Load() {
		return nil, ports.ErrWasmMemoryLimit
	}
	if err != nil {
		return nil, fmt.Errorf("wasmhost: call %s: %w", export, err)
	}
	return results, nil
}

// Close implements ports.WasmInstance.
func (instance *instance) Close(ctx context.Context) error {
	if instance.module == nil {
		return nil
	}
	module := instance.module
	instance.module = nil
	if err := module.Close(ctx); err != nil {
		return fmt.Errorf("wasmhost: close instance: %w", err)
	}
	return nil
}

func (instance *instance) open(ctx context.Context) error {
	allocCtx := withMemoryLimit(ctx, instance.limit, &instance.exceeded)
	module, err := instance.runtime.InstantiateModule(allocCtx, instance.compiled, wazero.NewModuleConfig())
	if err != nil {
		if unresolvedImport(err) {
			return ports.ErrWasmUnresolvedImport
		}
		return fmt.Errorf("wasmhost: instantiate: %w", err)
	}
	instance.module = module
	return nil
}

func unresolvedImport(err error) bool {
	return strings.Contains(err.Error(), "not instantiated")
}
