package host_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/plugins/host"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

const threeTools = `{"tools":[` +
	`{"name":"lookup","description":"Lookup","inputSchema":{"type":"object"}},` +
	`{"name":"share","description":"Share","inputSchema":{"type":"object"}},` +
	`{"name":"purge","description":"Purge","inputSchema":{"type":"object"}}]}`

func TestStartRefusesAnExportTheGuestDoesNotList(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{})
	reg := registry.New()
	linker := &scripted{responses: [][]byte{rpcResult(`{}`), rpcResult(threeTools)}}
	_, err := host.Start(context.Background(), linker, host.Options{
		ID: "contacts", WASM: []byte{0}, Registry: reg, Core: env.Core,
		Exports: map[string]string{"lookup": "plugins", "missing": "both"},
	})
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.PluginInvalidArchive {
		t.Fatalf("start error = %v, want plugin.invalid_archive", err)
	}
	if names := reg.Names(); len(names) != 0 {
		t.Fatalf("registered %v, want none", names)
	}
}

func TestExportsSetTheVisibilityOfEachTool(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "local.contacts.*", "auto")
	reg := registry.New()
	linker := &scripted{responses: [][]byte{rpcResult(`{}`), rpcResult(threeTools)}}
	p, err := host.Start(context.Background(), linker, host.Options{
		ID: "contacts", WASM: []byte{0}, Registry: reg, Core: env.Core,
		Exports: map[string]string{"lookup": "plugins", "share": "both"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close(context.Background()) })
	want := []string{"local.contacts.purge", "local.contacts.share"}
	if got := reg.Offered(context.Background(), ""); !slices.Equal(got, want) {
		t.Fatalf("offered %v, want %v", got, want)
	}
	res, err := reg.Execute(context.Background(), command.Invocation{
		Chain: []ports.Caller{{Kind: ports.CallerAgent, ID: "assistant"}},
	}, ports.ToolCall{Name: "local.contacts.lookup", Args: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != command.StatusUnknownTool {
		t.Fatalf("model call status %s, want unknown_tool", res.Status)
	}
}

func TestGuestMayCallItsDependencyTools(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "local.contacts.lookup", "auto")
	reg := registry.New()
	h := commandtest.NewHandler("local.contacts.lookup")
	h.Visibility = command.VisibilityPlugins
	if err := reg.Register(env.Wrap(t, h)); err != nil {
		t.Fatal(err)
	}
	linker := &scripted{
		responses: [][]byte{
			rpcResult(`{}`),
			rpcResult(`{"tools":[{"name":"plan","description":"Plan","inputSchema":{"type":"object"}}]}`),
		},
		guestCall: []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"local.contacts.lookup","arguments":{}}}`),
	}
	p, err := host.Start(context.Background(), linker, host.Options{
		ID: "planner", WASM: []byte{0}, Capabilities: []string{"modules"},
		DependencyTools: []string{"local.contacts.lookup"}, Registry: reg, Core: env.Core,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close(context.Background()) })
	if len(h.Calls()) != 1 {
		t.Fatalf("local.contacts.lookup calls = %d, want 1", len(h.Calls()))
	}
}
