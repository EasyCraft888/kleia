package main

import (
	"context"
	"fmt"
	"sync"

	"github.com/easycraft/kleia/internal/adapters/wasmhost"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/builtin"
	"github.com/easycraft/kleia/internal/modules/python"
	"github.com/easycraft/kleia/internal/ports"
)

// pythonModule is python.run (E13-14, ADR 0077), disabled until the user
// enables it, on the CPython-WASI embedded in the binary.
func pythonModule(core *command.Core) (builtin.Module, error) {
	run, err := core.Wrap(python.New(python.Deps{Runtime: &lazyPython{}}))
	if err != nil {
		return builtin.Module{}, fmt.Errorf("%s: %w", python.RunName, err)
	}
	return builtin.Module{Manifest: python.Manifest(), Commands: []*command.Command{run}}, nil
}

// lazyPython compiles the runtime at the first script of the process, not
// at startup: the module is off by default, and the compile takes seconds.
// It is compiled once; a failure (the archive not fetched into the build,
// or not matching its pin) is kept, and every call fails with it.
type lazyPython struct {
	once sync.Once
	rt   *wasmhost.Python
	err  error
}

// Run implements ports.PythonRuntime.
func (l *lazyPython) Run(ctx context.Context, run ports.PythonRun) (ports.PythonResult, error) {
	l.once.Do(func() { l.rt, l.err = wasmhost.NewPython() })
	if l.err != nil {
		return ports.PythonResult{}, fmt.Errorf("python runtime: %w", l.err)
	}
	res, err := l.rt.Run(ctx, run)
	if err != nil {
		return ports.PythonResult{}, fmt.Errorf("python runtime: %w", err)
	}
	return res, nil
}
