package wasmhost_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wasmhost"
	"github.com/easycraft/kleia/internal/ports"
)

func TestCallExportedFunction(t *testing.T) {
	inst := instantiate(t, addWasm(), 0)

	got, err := inst.Call(context.Background(), "add", []uint64{2, 3})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if len(got) != 1 || got[0] != 5 {
		t.Fatalf("add(2, 3) = %v, want [5]", got)
	}
}

func TestInstantiateRejectsPathOpen(t *testing.T) {
	assertUnresolvedImport(t, importWasm("path_open"))
}

func TestInstantiateRejectsSockAccept(t *testing.T) {
	assertUnresolvedImport(t, importWasm("sock_accept"))
}

func TestCallAbortLeavesInstanceUsable(t *testing.T) {
	inst := instantiate(t, loopAndPingWasm(), 0)

	got, err := inst.Call(context.Background(), "ping", nil)
	if err != nil {
		t.Fatalf("ping before abort: %v", err)
	}
	if len(got) != 1 || got[0] != 7 {
		t.Fatalf("ping before abort = %v, want [7]", got)
	}

	cancelCtx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, callErr := inst.Call(cancelCtx, "loop", nil)
		done <- callErr
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	assertAborted(t, done, cancelCtx)

	deadlineCtx, stop := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer stop()
	done = make(chan error, 1)
	go func() {
		_, callErr := inst.Call(deadlineCtx, "loop", nil)
		done <- callErr
	}()
	assertAborted(t, done, deadlineCtx)

	got, err = inst.Call(context.Background(), "ping", nil)
	if err != nil {
		t.Fatalf("ping after abort: %v", err)
	}
	if len(got) != 1 || got[0] != 7 {
		t.Fatalf("ping after abort = %v, want [7]", got)
	}
}

func TestCallMemoryGrowPastLimit(t *testing.T) {
	const onePage = 64 * 1024
	inst := instantiate(t, growWasm(), onePage)

	_, err := inst.Call(context.Background(), "grow", nil)
	if !errors.Is(err, ports.ErrWasmMemoryLimit) {
		t.Fatalf("grow error = %v, want ErrWasmMemoryLimit", err)
	}

	_, err = inst.Call(context.Background(), "grow", nil)
	if !errors.Is(err, ports.ErrWasmMemoryLimit) {
		t.Fatalf("second grow error = %v, want the instance to stay open", err)
	}
}

func TestCompileRejectsInvalidWasm(t *testing.T) {
	var sb ports.WasmSandbox = wasmhost.New()
	_, err := sb.Compile(context.Background(), []byte("not wasm"), 0)
	if err == nil {
		t.Fatal("compile of invalid wasm succeeded")
	}
}

func assertUnresolvedImport(t *testing.T, wasm []byte) {
	t.Helper()
	var sb ports.WasmSandbox = wasmhost.New()
	mod, err := sb.Compile(context.Background(), wasm, 0)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	t.Cleanup(func() { _ = mod.Close(context.Background()) })

	_, err = mod.Instantiate(context.Background())
	if !errors.Is(err, ports.ErrWasmUnresolvedImport) {
		t.Fatalf("instantiate error = %v, want ErrWasmUnresolvedImport", err)
	}
}

func assertAborted(t *testing.T, done <-chan error, ctx context.Context) {
	t.Helper()
	select {
	case err := <-done:
		if !errors.Is(err, ctx.Err()) {
			t.Fatalf("loop error = %v, want %v", err, ctx.Err())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("loop was not aborted")
	}
}

func instantiate(t *testing.T, wasm []byte, limit uint64) ports.WasmInstance {
	t.Helper()
	var sb ports.WasmSandbox = wasmhost.New()
	mod, err := sb.Compile(context.Background(), wasm, limit)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	t.Cleanup(func() { _ = mod.Close(context.Background()) })
	inst, err := mod.Instantiate(context.Background())
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	t.Cleanup(func() { _ = inst.Close(context.Background()) })
	return inst
}

func addWasm() []byte {
	return module(
		typeSection(funcType([]byte{i64, i64}, []byte{i64})),
		functionSection(0),
		exportSection(export("add", 0)),
		codeSection(body([]byte{0x20, 0x00, 0x20, 0x01, 0x7c})),
	)
}

func loopAndPingWasm() []byte {
	return module(
		typeSection(
			funcType(nil, nil),
			funcType(nil, []byte{i64}),
		),
		functionSection(0, 1),
		exportSection(export("loop", 0), export("ping", 1)),
		codeSection(
			body(loop(br(0))),
			body(i64Const(7)),
		),
	)
}

func importWasm(field string) []byte {
	return module(
		typeSection(funcType(nil, nil)),
		importSection(importFunc("wasi_snapshot_preview1", field, 0)),
	)
}

func growWasm() []byte {
	return module(
		typeSection(funcType(nil, []byte{i32})),
		functionSection(0),
		memorySection(1),
		exportSection(export("grow", 0)),
		codeSection(body(i32Const(1), memoryGrow)),
	)
}

const (
	i32 byte = 0x7f
	i64 byte = 0x7e
)

func module(sections ...[]byte) []byte {
	out := []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}
	for _, section := range sections {
		out = append(out, section...)
	}
	return out
}

func section(id byte, payload []byte) []byte {
	out := []byte{id}
	out = append(out, uleb(uint32(len(payload)))...)
	return append(out, payload...)
}

func vec(items ...[]byte) []byte {
	out := uleb(uint32(len(items)))
	for _, item := range items {
		out = append(out, item...)
	}
	return out
}

func typeSection(types ...[]byte) []byte { return section(1, vec(types...)) }

func funcType(params, results []byte) []byte {
	out := []byte{0x60}
	out = append(out, uleb(uint32(len(params)))...)
	out = append(out, params...)
	out = append(out, uleb(uint32(len(results)))...)
	return append(out, results...)
}

func importSection(imports ...[]byte) []byte { return section(2, vec(imports...)) }

func importFunc(moduleName, name string, typeIdx uint32) []byte {
	out := nameBytes(moduleName)
	out = append(out, nameBytes(name)...)
	out = append(out, 0x00)
	return append(out, uleb(typeIdx)...)
}

func functionSection(typeIdx ...uint32) []byte {
	items := make([][]byte, len(typeIdx))
	for i, idx := range typeIdx {
		items[i] = uleb(idx)
	}
	return section(3, vec(items...))
}

func memorySection(minPages uint32) []byte {
	return section(5, append([]byte{0x01, 0x00}, uleb(minPages)...))
}

func exportSection(exports ...[]byte) []byte { return section(7, vec(exports...)) }

func export(name string, funcIdx uint32) []byte {
	out := nameBytes(name)
	out = append(out, 0x00)
	return append(out, uleb(funcIdx)...)
}

func codeSection(bodies ...[]byte) []byte { return section(10, vec(bodies...)) }

func body(parts ...[]byte) []byte {
	payload := []byte{0x00}
	for _, part := range parts {
		payload = append(payload, part...)
	}
	payload = append(payload, 0x0b)
	return append(uleb(uint32(len(payload))), payload...)
}

func nameBytes(name string) []byte {
	return append(uleb(uint32(len(name))), []byte(name)...)
}

func uleb(v uint32) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if v == 0 {
			return out
		}
	}
}

func i32Const(v byte) []byte { return []byte{0x41, v} }

func i64Const(v byte) []byte { return []byte{0x42, v} }

func loop(inner []byte) []byte {
	out := append([]byte{0x03, 0x40}, inner...)
	return append(out, 0x0b)
}

func br(label byte) []byte { return []byte{0x0c, label} }

var memoryGrow = []byte{0x40, 0x00}
