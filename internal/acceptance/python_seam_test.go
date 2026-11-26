package acceptance_test

import (
	"fmt"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wasmhost"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/python"
	"github.com/easycraft/kleia/internal/ports"
)

// E13-14 seam: the only place the steps reach what E13-14 creates — the
// module internal/modules/python and its runtime, wasmhost.NewPython over
// the CPython-WASI embedded in internal/adapters/wasmhost/pythonrt. Until
// E13-14 lands, the body marked "E13-14:" registers nothing, so the model's
// call to python.run is an unknown tool and the scenarios of
// features/python fail on their assertions; the implementation wires it:
//
//	pythonTool: the runtime built once per process (sync.Once over
//	  wasmhost.NewPython(), which checks the pinned SHA-256 and compiles
//	  the module in memory: the first scenario pays the compile, the others
//	  reuse it, as cmd/assistant does), then
//	  return []command.Handler{python.New(python.Deps{Runtime: rt, Timeout: rig.timeout})},
//	    python.Defaults(), nil
//	  python.Deps.Timeout overrides the 60 s of python.run when non-zero
//	  (Spec().Timeout), so that the time limit scenario lasts seconds.
//
// Nothing else in the steps names the python module or wasmhost.

// pythonRig is what the scenarios set of python.run.
type pythonRig struct {
	// timeout is the time limit of a call; 0 is the module's 60 s.
	timeout time.Duration
}

// pythonTool returns python.run as cmd/assistant builds it, on the real
// embedded runtime, with the module's default levels.
func pythonTool(rig pythonRig) ([]command.Handler, []ports.PermissionRule, error) {
	rt, err := sharedPythonRuntime()
	if err != nil {
		return nil, nil, err
	}
	return []command.Handler{python.New(python.Deps{Runtime: rt, Timeout: rig.timeout})}, python.Defaults(), nil
}

var (
	pythonOnce    sync.Once
	pythonRuntime *wasmhost.Python
	pythonErr     error
)

// sharedPythonRuntime is the runtime of the process, compiled by the first
// scenario that needs it.
func sharedPythonRuntime() (*wasmhost.Python, error) {
	pythonOnce.Do(func() {
		start := time.Now()
		pythonRuntime, pythonErr = wasmhost.NewPython()
		if pythonErr == nil {
			fmt.Printf("python.run: CPython-WASI compiled in %s\n", time.Since(start).Round(time.Millisecond))
		}
	})
	return pythonRuntime, pythonErr
}
