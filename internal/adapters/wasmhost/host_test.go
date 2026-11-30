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
	hostModule := compileHost(t, kleiaGuest())
	_, err := hostModule.Instantiate(context.Background(), ports.WasmGuestSpec{PluginID: "weather"})
	if !errors.Is(err, ports.ErrWasmUnresolvedImport) {
		t.Fatalf("instantiate error = %v, want ErrWasmUnresolvedImport", err)
	}
}

func TestHostLinksKleiaWhenModulesIsAccepted(t *testing.T) {
	hostModule := compileHost(t, kleiaGuest())
	guest, err := hostModule.Instantiate(context.Background(), ports.WasmGuestSpec{
		PluginID:     "weather",
		Capabilities: []string{"modules"},
		MCP: func(context.Context, string, []byte) ([]byte, error) {
			return []byte(`{}`), nil
		},
	})
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	t.Cleanup(func() { _ = guest.Close(context.Background()) })
}

func TestHostStillRejectsWASIWhenModulesIsAccepted(t *testing.T) {
	hostModule := compileHost(t, importWasm("path_open"))
	_, err := hostModule.Instantiate(context.Background(), ports.WasmGuestSpec{
		PluginID:     "weather",
		Capabilities: []string{"modules"},
	})
	if !errors.Is(err, ports.ErrWasmUnresolvedImport) {
		t.Fatalf("instantiate error = %v, want ErrWasmUnresolvedImport", err)
	}
}

func TestExchangeRejectsZeroResult(t *testing.T) {
	guest := instantiateHost(t, zeroGuest(), nil)
	_, err := guest.Exchange(context.Background(), []byte(`{"ping":1}`))
	if err == nil {
		t.Fatal("exchange of a zero result succeeded")
	}
}

func TestExchangeCancelReopensTheGuest(t *testing.T) {
	guest := instantiateHost(t, loopingGuest(), nil)
	request := []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	assertExchangeAborted(t, guest, request)
	assertExchangeAborted(t, guest, request)
}

func compileHost(t *testing.T, wasm []byte) ports.WasmHostModule {
	t.Helper()
	hostModule, err := wasmhost.NewHost().Compile(context.Background(), wasm, 0)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	t.Cleanup(func() { _ = hostModule.Close(context.Background()) })
	return hostModule
}

func instantiateHost(t *testing.T, wasm []byte, capabilities []string) ports.WasmGuest {
	t.Helper()
	hostModule := compileHost(t, wasm)
	guest, err := hostModule.Instantiate(context.Background(), ports.WasmGuestSpec{
		PluginID:     "weather",
		Capabilities: capabilities,
	})
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	t.Cleanup(func() { _ = guest.Close(context.Background()) })
	return guest
}

func assertExchangeAborted(t *testing.T, guest ports.WasmGuest, request []byte) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := guest.Exchange(ctx, request)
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
		typeSection(functionType([]byte{i32, i32}, []byte{i32, i32})),
		importSection(importFunction("kleia", "mcp", 0)),
	)
}

func zeroGuest() []byte {
	return module(
		typeSection(
			functionType([]byte{i32}, []byte{i32}),
			functionType([]byte{i32, i32}, []byte{i32, i32}),
		),
		functionSection(0, 1),
		memorySection(1),
		exportSection(export("alloc", 0), export("mcp", 1), exportMemory("memory", 0)),
		codeSection(body(i32Const(8)), body(i32Const(0), i32Const(0))),
	)
}

func loopingGuest() []byte {
	return module(
		typeSection(
			functionType([]byte{i32}, []byte{i32}),
			functionType([]byte{i32, i32}, []byte{i32, i32}),
		),
		functionSection(0, 1),
		memorySection(1),
		exportSection(export("alloc", 0), export("mcp", 1), exportMemory("memory", 0)),
		codeSection(body(i32Const(8)), body(append(loop(branch(0)), 0x00))),
	)
}

func exportMemory(name string, index uint32) []byte {
	out := nameBytes(name)
	out = append(out, 0x02)
	return append(out, unsignedLEB128(index)...)
}
