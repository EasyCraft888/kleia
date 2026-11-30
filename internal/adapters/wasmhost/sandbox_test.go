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
	instance := instantiate(t, addWasm(), 0)

	got, err := instance.Call(context.Background(), "add", []uint64{2, 3})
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
	instance := instantiate(t, loopAndPingWasm(), 0)

	got, err := instance.Call(context.Background(), "ping", nil)
	if err != nil {
		t.Fatalf("ping before abort: %v", err)
	}
	if len(got) != 1 || got[0] != 7 {
		t.Fatalf("ping before abort = %v, want [7]", got)
	}

	cancelCtx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, callErr := instance.Call(cancelCtx, "loop", nil)
		done <- callErr
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	assertAborted(t, done, cancelCtx)

	deadlineCtx, stop := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer stop()
	done = make(chan error, 1)
	go func() {
		_, callErr := instance.Call(deadlineCtx, "loop", nil)
		done <- callErr
	}()
	assertAborted(t, done, deadlineCtx)

	got, err = instance.Call(context.Background(), "ping", nil)
	if err != nil {
		t.Fatalf("ping after abort: %v", err)
	}
	if len(got) != 1 || got[0] != 7 {
		t.Fatalf("ping after abort = %v, want [7]", got)
	}
}

func TestCallMemoryGrowPastLimit(t *testing.T) {
	const onePage = 64 * 1024
	instance := instantiate(t, growWasm(), onePage)

	_, err := instance.Call(context.Background(), "grow", nil)
	if !errors.Is(err, ports.ErrWasmMemoryLimit) {
		t.Fatalf("grow error = %v, want ErrWasmMemoryLimit", err)
	}

	_, err = instance.Call(context.Background(), "grow", nil)
	if !errors.Is(err, ports.ErrWasmMemoryLimit) {
		t.Fatalf("second grow error = %v, want the instance to stay open", err)
	}
}

func TestCompileRejectsInvalidWasm(t *testing.T) {
	var sandbox ports.WasmSandbox = wasmhost.New()
	_, err := sandbox.Compile(context.Background(), []byte("not wasm"), 0)
	if err == nil {
		t.Fatal("compile of invalid wasm succeeded")
	}
}

func assertUnresolvedImport(t *testing.T, wasm []byte) {
	t.Helper()
	var sandbox ports.WasmSandbox = wasmhost.New()
	module, err := sandbox.Compile(context.Background(), wasm, 0)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	t.Cleanup(func() { _ = module.Close(context.Background()) })

	_, err = module.Instantiate(context.Background())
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
	var sandbox ports.WasmSandbox = wasmhost.New()
	module, err := sandbox.Compile(context.Background(), wasm, limit)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	t.Cleanup(func() { _ = module.Close(context.Background()) })
	instance, err := module.Instantiate(context.Background())
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	t.Cleanup(func() { _ = instance.Close(context.Background()) })
	return instance
}

func addWasm() []byte {
	return module(
		typeSection(functionType([]byte{i64, i64}, []byte{i64})),
		functionSection(0),
		exportSection(export("add", 0)),
		codeSection(body([]byte{0x20, 0x00, 0x20, 0x01, 0x7c})),
	)
}

func loopAndPingWasm() []byte {
	return module(
		typeSection(
			functionType(nil, nil),
			functionType(nil, []byte{i64}),
		),
		functionSection(0, 1),
		exportSection(export("loop", 0), export("ping", 1)),
		codeSection(
			body(loop(branch(0))),
			body(i64Const(7)),
		),
	)
}

func importWasm(field string) []byte {
	return module(
		typeSection(functionType(nil, nil)),
		importSection(importFunction("wasi_snapshot_preview1", field, 0)),
	)
}

func growWasm() []byte {
	return module(
		typeSection(functionType(nil, []byte{i32})),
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
	out = append(out, unsignedLEB128(uint32(len(payload)))...)
	return append(out, payload...)
}

func vector(items ...[]byte) []byte {
	out := unsignedLEB128(uint32(len(items)))
	for _, item := range items {
		out = append(out, item...)
	}
	return out
}

func typeSection(types ...[]byte) []byte { return section(1, vector(types...)) }

func functionType(parameters, results []byte) []byte {
	out := []byte{0x60}
	out = append(out, unsignedLEB128(uint32(len(parameters)))...)
	out = append(out, parameters...)
	out = append(out, unsignedLEB128(uint32(len(results)))...)
	return append(out, results...)
}

func importSection(imports ...[]byte) []byte { return section(2, vector(imports...)) }

func importFunction(moduleName, name string, typeIndex uint32) []byte {
	out := nameBytes(moduleName)
	out = append(out, nameBytes(name)...)
	out = append(out, 0x00)
	return append(out, unsignedLEB128(typeIndex)...)
}

func functionSection(typeIndexes ...uint32) []byte {
	items := make([][]byte, len(typeIndexes))
	for i, index := range typeIndexes {
		items[i] = unsignedLEB128(index)
	}
	return section(3, vector(items...))
}

func memorySection(minPages uint32) []byte {
	return section(5, append([]byte{0x01, 0x00}, unsignedLEB128(minPages)...))
}

func exportSection(exports ...[]byte) []byte { return section(7, vector(exports...)) }

func export(name string, functionIndex uint32) []byte {
	out := nameBytes(name)
	out = append(out, 0x00)
	return append(out, unsignedLEB128(functionIndex)...)
}

func codeSection(bodies ...[]byte) []byte { return section(10, vector(bodies...)) }

func body(parts ...[]byte) []byte {
	payload := []byte{0x00}
	for _, part := range parts {
		payload = append(payload, part...)
	}
	payload = append(payload, 0x0b)
	return append(unsignedLEB128(uint32(len(payload))), payload...)
}

func nameBytes(name string) []byte {
	return append(unsignedLEB128(uint32(len(name))), []byte(name)...)
}

func unsignedLEB128(value uint32) []byte {
	var out []byte
	for {
		group := byte(value & 0x7f)
		value >>= 7
		if value != 0 {
			group |= 0x80
		}
		out = append(out, group)
		if value == 0 {
			return out
		}
	}
}

func i32Const(value byte) []byte { return []byte{0x41, value} }

func i64Const(value byte) []byte { return []byte{0x42, value} }

func loop(inner []byte) []byte {
	out := append([]byte{0x03, 0x40}, inner...)
	return append(out, 0x0b)
}

func branch(label byte) []byte { return []byte{0x0c, label} }

var memoryGrow = []byte{0x40, 0x00}
