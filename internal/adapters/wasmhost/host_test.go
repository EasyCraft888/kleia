package wasmhost_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wasmhost"
	"github.com/easycraft/kleia/internal/ports"
)

func TestHostRejectsKleiaImportWithoutModules(t *testing.T) {
	mod := compileHost(t, kleiaGuest())
	_, err := mod.Instantiate(context.Background(), ports.WasmGuestSpec{PluginID: "weather"})
	if !errors.Is(err, ports.ErrWasmUnresolvedImport) {
		t.Fatalf("instantiate error = %v, want ErrWasmUnresolvedImport", err)
	}
}

func TestHostLinksKleiaWhenModulesIsAccepted(t *testing.T) {
	mod := compileHost(t, kleiaGuest())
	g, err := mod.Instantiate(context.Background(), ports.WasmGuestSpec{
		PluginID:     "weather",
		Capabilities: []string{"modules"},
		MCP: func(context.Context, string, []byte) ([]byte, error) {
			return []byte(`{}`), nil
		},
	})
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	t.Cleanup(func() { _ = g.Close(context.Background()) })
}

func TestHostStillRejectsWASIWhenModulesIsAccepted(t *testing.T) {
	mod := compileHost(t, importWasm("path_open"))
	_, err := mod.Instantiate(context.Background(), ports.WasmGuestSpec{
		PluginID:     "weather",
		Capabilities: []string{"modules"},
	})
	if !errors.Is(err, ports.ErrWasmUnresolvedImport) {
		t.Fatalf("instantiate error = %v, want ErrWasmUnresolvedImport", err)
	}
}

func TestExchangeRejectsZeroResult(t *testing.T) {
	g := instantiateHost(t, zeroGuest(), nil)
	_, err := g.Exchange(context.Background(), []byte(`{"ping":1}`))
	if err == nil {
		t.Fatal("exchange of a zero result succeeded")
	}
}

func TestExchangeCancelReopensTheGuest(t *testing.T) {
	g := instantiateHost(t, loopingGuest(), nil)
	req := []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	assertExchangeAborted(t, g, req)
	assertExchangeAborted(t, g, req)
}

func compileHost(t *testing.T, wasm []byte) ports.WasmHostModule {
	t.Helper()
	mod, err := wasmhost.NewHost().Compile(context.Background(), wasm, 0)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	t.Cleanup(func() { _ = mod.Close(context.Background()) })
	return mod
}

func instantiateHost(t *testing.T, wasm []byte, caps []string) ports.WasmGuest {
	t.Helper()
	mod := compileHost(t, wasm)
	g, err := mod.Instantiate(context.Background(), ports.WasmGuestSpec{
		PluginID:     "weather",
		Capabilities: caps,
	})
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	t.Cleanup(func() { _ = g.Close(context.Background()) })
	return g
}

func assertExchangeAborted(t *testing.T, g ports.WasmGuest, req []byte) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := g.Exchange(ctx, req)
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("exchange error = %v, want context canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("exchange was not aborted")
	}
}

func kleiaGuest() []byte {
	return module(
		typeSection(funcType([]byte{i32, i32}, []byte{i32, i32})),
		importSection(importFunc("kleia", "mcp", 0)),
	)
}

func zeroGuest() []byte {
	return module(
		typeSection(
			funcType([]byte{i32}, []byte{i32}),
			funcType([]byte{i32, i32}, []byte{i32, i32}),
		),
		functionSection(0, 1),
		memorySection(1),
		exportSection(export("alloc", 0), export("mcp", 1), exportMem("memory", 0)),
		codeSection(body(i32Const(8)), body(i32Const(0), i32Const(0))),
	)
}

func loopingGuest() []byte {
	return module(
		typeSection(
			funcType([]byte{i32}, []byte{i32}),
			funcType([]byte{i32, i32}, []byte{i32, i32}),
		),
		functionSection(0, 1),
		memorySection(1),
		exportSection(export("alloc", 0), export("mcp", 1), exportMem("memory", 0)),
		codeSection(body(i32Const(8)), body(append(loop(br(0)), 0x00))),
	)
}

func exportMem(name string, idx uint32) []byte {
	out := nameBytes(name)
	out = append(out, 0x02)
	return append(out, uleb(idx)...)
}
