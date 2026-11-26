package registry_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

func visibilityRegistry(t *testing.T) (*registry.Registry, map[string]*commandtest.Handler) {
	t.Helper()
	env := commandtest.NewEnv(t, command.Deps{}, "*", "auto")
	r := registry.New()
	handlers := map[string]*commandtest.Handler{}
	for name, v := range map[string]command.Visibility{
		"local.contacts.lookup": command.VisibilityPlugins,
		"local.contacts.share":  command.VisibilityBoth,
		"local.contacts.purge":  command.VisibilityAgent,
		"notes.read":            command.VisibilityAgent,
	} {
		h := commandtest.NewHandler(name)
		h.Visibility = v
		handlers[name] = h
		if err := r.Register(env.Wrap(t, h)); err != nil {
			t.Fatal(err)
		}
	}
	return r, handlers
}

func TestPluginsOnlyToolIsNotOffered(t *testing.T) {
	r, _ := visibilityRegistry(t)
	want := []string{"local.contacts.purge", "local.contacts.share", "notes.read"}
	if got := names(r.Tools(context.Background(), "")); !slices.Equal(got, want) {
		t.Errorf("tools %v, want %v", got, want)
	}
	if got := r.Offered(context.Background(), ""); !slices.Equal(got, want) {
		t.Errorf("offered %v, want %v", got, want)
	}
	if got := r.Names(); len(got) != 4 {
		t.Errorf("names %v, want the four tools", got)
	}
}

func TestPluginsOnlyToolIsUnknownToAnyOtherCaller(t *testing.T) {
	r, handlers := visibilityRegistry(t)
	agent := ports.Caller{Kind: ports.CallerAgent, ID: "assistant"}
	plugin := ports.Caller{Kind: ports.CallerPlugin, ID: "planner"}
	cases := []struct {
		name  string
		tool  string
		chain []ports.Caller
		want  command.Status
	}{
		{"model", "local.contacts.lookup", []ports.Caller{agent}, command.StatusUnknownTool},
		{"no chain", "local.contacts.lookup", nil, command.StatusUnknownTool},
		{"plugin then agent", "local.contacts.lookup", []ports.Caller{plugin, agent}, command.StatusUnknownTool},
		{"plugin", "local.contacts.lookup", []ports.Caller{agent, plugin}, command.StatusSuccess},
		{"both, model", "local.contacts.share", []ports.Caller{agent}, command.StatusSuccess},
		{"both, plugin", "local.contacts.share", []ports.Caller{agent, plugin}, command.StatusSuccess},
		{"agent only, model", "local.contacts.purge", []ports.Caller{agent}, command.StatusSuccess},
		{"agent only, plugin", "local.contacts.purge", []ports.Caller{agent, plugin}, command.StatusUnknownTool},
		{"module tool, plugin", "notes.read", []ports.Caller{agent, plugin}, command.StatusSuccess},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := len(handlers[c.tool].Calls())
			res, err := r.Execute(context.Background(), command.Invocation{Chain: c.chain},
				ports.ToolCall{Name: c.tool, Args: json.RawMessage(`{}`)})
			if err != nil {
				t.Fatal(err)
			}
			if res.Status != c.want {
				t.Fatalf("status %s, want %s", res.Status, c.want)
			}
			ran := len(handlers[c.tool].Calls()) > before
			if ran != (c.want == command.StatusSuccess) {
				t.Fatalf("handler ran = %v", ran)
			}
		})
	}
}
