package host_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/plugins/host"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

func TestStartRejectsSchemaOutsideSubset(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{})
	reg := registry.New()
	linker := &scripted{responses: [][]byte{
		rpcResult(`{}`),
		rpcResult(`{"tools":[` +
			`{"name":"forecast","description":"Forecast","inputSchema":{"type":"object"}},` +
			`{"name":"storm","description":"Storm","inputSchema":{"type":"object","oneOf":[]}}]}`),
	}}
	_, err := host.Start(context.Background(), linker, host.Options{
		ID: "weather", WASM: []byte{0}, Registry: reg, Core: env.Core,
	})
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.FormUnsupportedSchema {
		t.Fatalf("start error = %v, want form.unsupported_schema", err)
	}
	if names := reg.Names(); len(names) != 0 {
		t.Fatalf("registered %v, want none", names)
	}
}

func TestGuestCallWithoutInvocationUsesStoredPluginID(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "files.read", "auto")
	reg := registry.New()
	h := commandtest.NewHandler("files.read")
	var chain []ports.Caller
	h.Fn = func(ctx context.Context, _ json.RawMessage) (command.Output, error) {
		inv, _ := command.InvocationFrom(ctx)
		chain = append([]ports.Caller{}, inv.Chain...)
		return command.Output{Text: "file"}, nil
	}
	if err := reg.Register(env.Wrap(t, h)); err != nil {
		t.Fatal(err)
	}
	linker := &scripted{
		responses: [][]byte{
			rpcResult(`{}`),
			rpcResult(`{"tools":[{"name":"forecast","description":"Forecast","inputSchema":{"type":"object"}}]}`),
		},
		guestCall: []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"files.read","arguments":{},"plugin":"other","token":"secret"}}`),
	}
	p, err := host.Start(context.Background(), linker, host.Options{
		ID: "weather", WASM: []byte{0}, Capabilities: []string{"modules"},
		ModuleTools: []string{"files.read"}, Registry: reg, Core: env.Core,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close(context.Background()) })
	if len(chain) != 1 || chain[0].Kind != ports.CallerPlugin || chain[0].ID != "weather" {
		t.Fatalf("chain = %+v, want the stored plugin weather", chain)
	}
	if len(h.Calls()) != 1 {
		t.Fatalf("files.read calls = %d", len(h.Calls()))
	}
}

func TestPluginToolIsSideEffectAndUntrusted(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "local.weather.forecast", "auto")
	reg := registry.New()
	linker := &scripted{responses: [][]byte{
		rpcResult(`{}`),
		rpcResult(`{"tools":[{"name":"forecast","description":"Forecast","inputSchema":{"type":"object"}}]}`),
		rpcResult(`{"content":[{"type":"text","text":"sunny"}]}`),
	}}
	p, err := host.Start(context.Background(), linker, host.Options{
		ID: "weather", WASM: []byte{0}, Registry: reg, Core: env.Core,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close(context.Background()) })
	res, err := reg.Execute(context.Background(), command.Invocation{Contaminated: true}, ports.ToolCall{
		Name: "local.weather.forecast", Args: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(env.Approver.Requests()) != 1 {
		t.Fatalf("approval requests = %d, want a side-effect tool to be confirmed", len(env.Approver.Requests()))
	}
	if !res.Untrusted || res.Output.Text != "sunny" {
		t.Fatalf("result = %+v, want untrusted sunny", res)
	}
}

func rpcResult(result string) []byte {
	return []byte(`{"jsonrpc":"2.0","id":1,"result":` + result + `}`)
}

type scripted struct {
	responses [][]byte
	guestCall []byte
	spec      ports.WasmGuestSpec
	n         int
}

func (s *scripted) Compile(context.Context, []byte, uint64) (ports.WasmHostModule, error) {
	return s, nil
}

func (s *scripted) Instantiate(_ context.Context, spec ports.WasmGuestSpec) (ports.WasmGuest, error) {
	s.spec = spec
	return s, nil
}

func (s *scripted) Close(context.Context) error { return nil }

func (s *scripted) Exchange(ctx context.Context, req []byte) ([]byte, error) {
	if s.guestCall != nil && bytes.Contains(req, []byte(`"method":"tools/list"`)) {
		if _, err := s.spec.MCP(ctx, s.spec.PluginID, s.guestCall); err != nil {
			return nil, err
		}
	}
	if s.n >= len(s.responses) {
		return nil, errors.New("no scripted response")
	}
	resp := s.responses[s.n]
	s.n++
	return resp, nil
}
