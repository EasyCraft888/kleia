package wails_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/mcpclient"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

type fakeMCPManager struct {
	status  []mcpclient.Status
	applied [][]ports.MCPServerConfig
}

func (f *fakeMCPManager) Servers() []mcpclient.Status { return f.status }

func (f *fakeMCPManager) Apply(s []ports.MCPServerConfig) { f.applied = append(f.applied, s) }

func newMCP(t *testing.T) (*wails.MCPService, *yamlconfig.Store, memSecrets, *fakeMCPManager) {
	t.Helper()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	secrets, manager := memSecrets{}, &fakeMCPManager{}
	return wails.NewMCPService(store, secrets, manager), store, secrets, manager
}

func TestMCPAddKeepsSecretsInTheKeychain(t *testing.T) {
	svc, store, secrets, manager := newMCP(t)
	ctx := context.Background()
	err := svc.Add(ctx, wails.MCPServerDraft{
		ID: "github", Name: "GitHub", Transport: ports.MCPStdio, Command: "github-mcp", Args: []string{"serve"}, Enabled: true,
		Env: []wails.MCPVariableView{{Name: "GITHUB_TOKEN", Value: "ghp_secret", Secret: true}, {Name: "LOG", Value: "debug"}, {}},
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "ghp_secret") {
		t.Errorf("the secret is in the file:\n%s", data)
	}
	if secrets["mcp/github/env/github_token"] != "ghp_secret" {
		t.Errorf("keychain %v", secrets)
	}
	if len(manager.applied) != 1 || len(manager.applied[0]) != 1 {
		t.Errorf("applied %v", manager.applied)
	}
	manager.status = []mcpclient.Status{{
		Config: store.Current().MCPServers[0], State: mcpclient.StateFailed, Error: errcode.New(errcode.MCPCrashed, "id", "github"),
		Tools: []mcpclient.Tool{{Server: "x", Name: "github.x", Error: errcode.New(errcode.MCPInvalidSchema, "tool", "x")}, {Server: "y", Name: "github.y"}},
	}}
	list := noErr(svc.List(ctx))
	if len(list) != 1 {
		t.Fatalf("list %+v", list)
	}
	v := list[0]
	if v.State != "failed" || v.Error.Code != errcode.MCPCrashed || v.Remote || len(v.Tools) != 2 || v.Tools[0].Error.Code != errcode.MCPInvalidSchema || v.Tools[1].Error != nil {
		t.Errorf("view %+v", v)
	}
	if v.Env[0].Value != "" || !v.Env[0].Stored || v.Env[1].Value != "debug" {
		t.Errorf("env %+v", v.Env)
	}

	if err := svc.SetEnabled("github", false); err != nil || store.Current().MCPServers[0].Enabled {
		t.Errorf("disable: %v", err)
	}
	if err := svc.Remove(ctx, "github"); err != nil {
		t.Fatal(err)
	}
	if len(store.Current().MCPServers) != 0 || len(secrets) != 0 {
		t.Errorf("after removal: %v, %v", store.Current().MCPServers, secrets)
	}
}

func TestMCPRefusals(t *testing.T) {
	svc, _, _, _ := newMCP(t)
	ctx := context.Background()
	remote := wails.MCPServerDraft{ID: "linear", Transport: ports.MCPHTTP, URL: "https://mcp.linear.app/mcp", Enabled: true}
	if err := svc.Add(ctx, remote); err != nil {
		t.Fatal(err)
	}
	if list := noErr(svc.List(ctx)); !list[0].Remote || list[0].State != "disabled" {
		t.Errorf("a server without status is shown disabled, remote: %+v", list[0])
	}
	cases := map[string]struct {
		draft wails.MCPServerDraft
		code  errcode.Code
		field string
	}{
		"bad id":         {wails.MCPServerDraft{ID: "Git Hub", Transport: ports.MCPStdio, Command: "x"}, errcode.MCPInvalidServer, "id"},
		"no command":     {wails.MCPServerDraft{ID: "a", Transport: ports.MCPStdio}, errcode.MCPInvalidServer, "command"},
		"bad url":        {wails.MCPServerDraft{ID: "a", Transport: ports.MCPHTTP, URL: "ftp://x"}, errcode.MCPInvalidServer, "url"},
		"no transport":   {wails.MCPServerDraft{ID: "a"}, errcode.MCPInvalidServer, "transport"},
		"duplicate":      {remote, errcode.MCPDuplicateServer, ""},
		"missing secret": {wails.MCPServerDraft{ID: "a", Transport: ports.MCPHTTP, URL: "https://x", Headers: []wails.MCPVariableView{{Name: "Authorization", Secret: true}}}, errcode.MCPMissingSecret, ""},
		"missing env":    {wails.MCPServerDraft{ID: "a", Transport: ports.MCPStdio, Command: "x", Env: []wails.MCPVariableView{{Name: "T", Secret: true}}}, errcode.MCPMissingSecret, ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := svc.Add(ctx, c.draft)
			coded, ok := errcode.As(err)
			if !ok || coded.Code != c.code || (c.field != "" && coded.Params["field"] != c.field) {
				t.Errorf("error %v, want %s %s", err, c.code, c.field)
			}
		})
	}
	if code(svc.SetEnabled("nope", true)) != errcode.MCPUnknownServer || code(svc.Remove(ctx, "nope")) != errcode.MCPUnknownServer {
		t.Error("an unknown server is refused")
	}
}

func TestMCPWithoutKeychain(t *testing.T) {
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	svc := wails.NewMCPService(store, nil, &fakeMCPManager{})
	err := svc.Add(context.Background(), wails.MCPServerDraft{
		ID: "a", Transport: ports.MCPHTTP, URL: "https://x", Headers: []wails.MCPVariableView{{Name: "Authorization", Value: "t", Secret: true}},
	})
	if code(err) != errcode.SettingsKeychainUnavailable {
		t.Errorf("error %v", err)
	}
}
