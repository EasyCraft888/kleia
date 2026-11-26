package wasmhost

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sync/atomic"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/experimental/sysfs"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/tetratelabs/wazero/sys"

	"github.com/easycraft/kleia/internal/adapters/wasmhost/pythonrt"
	"github.com/easycraft/kleia/internal/ports"
)

// The layout the CPython build expects: its prefix is /usr/local, the
// standard library under lib/python3.<minor>.
const (
	pythonPrefix  = "/usr/local"
	pythonLibDir  = pythonPrefix + "/lib"
	pythonScratch = "/tmp"
	// pythonMemoryLimit is the guest's linear memory ceiling.
	pythonMemoryLimit = ports.PythonMemoryLimitMiB << 20
	// pythonScratchLimit caps what a script writes in its /tmp, on the
	// disk of the computer.
	pythonScratchLimit = ports.PythonMemoryLimitMiB << 20
	// pythonMaxRuns caps the scripts running at once, each up to
	// pythonMemoryLimit of memory, whatever the number of conversations.
	pythonMaxRuns = 2
)

// errPythonFolder refuses a run that names a folder: mounting one is
// E13-14b's.
var errPythonFolder = errors.New("wasmhost: python: a folder mount is not supported")

// Python is ports.PythonRuntime over CPython compiled to WASI (ADR 0077). It
// owns its wazero runtime — never the Sandbox's — with
// wasi_snapshot_preview1 alone: no socket, no host function of Kleia.
type Python struct {
	rt       wazero.Runtime
	compiled wazero.CompiledModule
	lib      fs.FS
	// runs holds a token per script running.
	runs chan struct{}
}

var _ ports.PythonRuntime = (*Python)(nil)

// NewPython checks the embedded archive against its pin, then compiles
// python.wasm in memory, once: every Run instantiates the compiled module
// afresh. Nothing is cached on disk, so no native code runs that was not
// compiled from the verified bytes.
func NewPython() (*Python, error) {
	archive, _, err := pythonrt.Archive()
	if err != nil {
		return nil, fmt.Errorf("wasmhost: python: %w", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, fmt.Errorf("wasmhost: python: archive: %w", err)
	}
	wasm, err := readZip(zr, "python.wasm")
	if err != nil {
		return nil, err
	}
	lib, err := fs.Sub(zr, "lib")
	if err != nil {
		return nil, fmt.Errorf("wasmhost: python: archive: %w", err)
	}
	ctx := context.Background()
	// No DWARF: wazero would otherwise parse the module's debug sections to
	// build the stack trace of every stopped call, seconds after the stop.
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
		WithCloseOnContextDone(true).WithDebugInfoEnabled(false))
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		_ = rt.Close(ctx)
		return nil, fmt.Errorf("wasmhost: python: wasi: %w", err)
	}
	compiled, err := rt.CompileModule(ctx, wasm)
	if err != nil {
		_ = rt.Close(ctx)
		return nil, fmt.Errorf("wasmhost: python: compile: %w", err)
	}
	return &Python{rt: rt, compiled: compiled, lib: lib, runs: make(chan struct{}, pythonMaxRuns)}, nil
}

// Close releases the runtime and its compiled module.
func (p *Python) Close(ctx context.Context) error {
	if err := p.rt.Close(ctx); err != nil {
		return fmt.Errorf("wasmhost: python: close: %w", err)
	}
	return nil
}

// Run implements ports.PythonRuntime. Past pythonMaxRuns scripts running,
// it waits for one to end, or for ctx.
func (p *Python) Run(ctx context.Context, run ports.PythonRun) (ports.PythonResult, error) {
	if run.Folder != "" {
		return ports.PythonResult{}, errPythonFolder
	}
	select {
	case p.runs <- struct{}{}:
		defer func() { <-p.runs }()
	case <-ctx.Done():
		return ports.PythonResult{}, fmt.Errorf("wasmhost: python: %w", ctx.Err())
	}
	limit := run.MaxOutput
	if limit <= 0 {
		limit = ports.DefaultMaxOutput
	}
	stdout, stderr := &cappedWriter{limit: limit}, &cappedWriter{limit: limit}
	fsCfg := wazero.NewFSConfig().(sysfs.FSConfig).
		WithSysFSMount(&sysfs.ReadFS{FS: &sysfs.AdaptFS{FS: p.lib}}, pythonLibDir)
	var scratch string
	if run.Scratch {
		dir, err := os.MkdirTemp("", "kleia-python-")
		if err != nil {
			return ports.PythonResult{}, fmt.Errorf("wasmhost: python: scratch: %w", err)
		}
		defer func() { _ = os.RemoveAll(dir) }()
		scratchFS, err := newScratchFS(dir, pythonScratchLimit)
		if err != nil {
			return ports.PythonResult{}, err
		}
		// Closed before the folder is removed: Windows keeps an open
		// folder.
		defer func() { _ = scratchFS.Close() }()
		scratch = dir
		fsCfg = fsCfg.(sysfs.FSConfig).WithSysFSMount(scratchFS, pythonScratch)
	}
	cfg := wazero.NewModuleConfig().
		WithName("").
		// No variable: -I ignores every PYTHON* one, and the build finds
		// its standard library from its prefix.
		WithArgs("python", "-I", "-c", run.Script).
		WithStdout(stdout).WithStderr(stderr).
		WithFSConfig(fsCfg).
		WithSysWalltime().WithSysNanotime().
		WithRandSource(rand.Reader)
	var exceeded atomic.Bool
	mod, err := p.rt.InstantiateModule(withMemoryLimit(ctx, pythonMemoryLimit, &exceeded), p.compiled, cfg)
	if mod != nil {
		_ = mod.Close(context.WithoutCancel(ctx))
	}
	code, err := exitCode(err)
	if cerr := ctx.Err(); cerr != nil {
		return ports.PythonResult{}, fmt.Errorf("wasmhost: python: %w", cerr)
	}
	if exceeded.Load() && (err != nil || code != 0) {
		return ports.PythonResult{}, ports.ErrPythonMemoryLimit
	}
	if err != nil {
		return ports.PythonResult{}, fmt.Errorf("wasmhost: python: %w", err)
	}
	return ports.PythonResult{
		ExitCode: code, Stdout: stdout.buf.Bytes(), Stderr: stderr.buf.Bytes(),
		Truncated:      stdout.cut || stderr.cut,
		ScratchWritten: scratch != "" && written(scratch),
	}, nil
}

// exitCode reads the exit status of _start: a proc_exit is an ExitError.
func exitCode(err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	var exit *sys.ExitError
	if errors.As(err, &exit) {
		return int(exit.ExitCode()), nil
	}
	return 0, err
}

func written(dir string) bool {
	entries, err := os.ReadDir(dir)
	return err == nil && len(entries) > 0
}

func readZip(zr *zip.Reader, name string) ([]byte, error) {
	f, err := zr.Open(name)
	if err != nil {
		return nil, fmt.Errorf("wasmhost: python: archive: %w", err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, fmt.Errorf("wasmhost: python: archive: %w", err)
	}
	return data, nil
}

// cappedWriter keeps the first limit bytes written and drops the rest.
type cappedWriter struct {
	buf   bytes.Buffer
	limit int
	cut   bool
}

// Write implements io.Writer.
func (w *cappedWriter) Write(p []byte) (int, error) {
	room := w.limit - w.buf.Len()
	if len(p) > room {
		w.cut = true
		w.buf.Write(p[:max(room, 0)])
		return len(p), nil
	}
	w.buf.Write(p)
	return len(p), nil
}
