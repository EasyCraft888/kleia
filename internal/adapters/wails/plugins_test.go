package wails_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/plugins/installer"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

func TestPluginListIsOrdered(t *testing.T) {
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	settings := ports.Settings{Plugins: map[string]ports.PluginConfig{
		"zeta": {Enabled: false},
		"echo": {Enabled: true},
	}}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	service := wails.NewPluginService(store, nil, func() (string, error) { return "", nil }, nil)
	got := service.List()
	if len(got) != 2 || got[0].ID != "echo" || !got[0].Enabled || got[1].ID != "zeta" || got[1].Enabled {
		t.Fatalf("list %+v", got)
	}
}

func TestPluginPreviewDismissed(t *testing.T) {
	service, _, _ := newPlugins(t, func() (string, error) { return "", nil })
	got, err := service.Preview(context.Background())
	if err != nil || got.ID != "" {
		t.Fatalf("preview %+v %v", got, err)
	}
}

func TestPluginPreviewChooseError(t *testing.T) {
	service, _, _ := newPlugins(t, func() (string, error) { return "", errors.New("dialog") })
	_, err := service.Preview(context.Background())
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.Internal {
		t.Fatalf("error %v", err)
	}
}

func TestPluginPreviewAcceptAndCancel(t *testing.T) {
	var path string
	service, toolRegistry, root := newPlugins(t, func() (string, error) { return path, nil })
	path = writePluginZip(t, root, "echo")

	preview, err := service.Preview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if preview.ID != "echo" || preview.Class != "local" || !preview.Accepted || len(preview.Tools) != 1 || preview.Tools[0] != "local.echo.echo" {
		t.Fatalf("preview %+v", preview)
	}
	if err := service.Cancel(); err != nil {
		t.Fatal(err)
	}
	if len(toolRegistry.Names()) != 0 {
		t.Fatalf("cancel registered %v", toolRegistry.Names())
	}

	if _, err := service.Preview(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := service.Accept(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !registryHas(toolRegistry, "local.echo.echo") {
		t.Fatalf("registry %v", toolRegistry.Names())
	}
	saved := service.List()
	if len(saved) != 1 || saved[0].ID != "echo" || !saved[0].Enabled {
		t.Fatalf("saved %+v", saved)
	}
}

func TestPluginAcceptNotifies(t *testing.T) {
	var path string
	var applied int
	root := t.TempDir()
	store := yamlconfig.New(filepath.Join(root, "config.yaml"))
	toolRegistry := registry.New()
	pluginInstaller := newInstaller(t, root, toolRegistry)
	service := wails.NewPluginService(store, pluginInstaller, func() (string, error) { return path, nil }, func(ports.Settings) { applied++ })
	path = writePluginZip(t, root, "echo")
	if _, err := service.Preview(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := service.Accept(context.Background()); err != nil {
		t.Fatal(err)
	}
	if applied != 1 {
		t.Fatalf("applied %d", applied)
	}
	if err := service.Accept(context.Background()); err == nil {
		t.Fatal("second accept succeeded")
	}
}

func TestPluginPreviewBadArchive(t *testing.T) {
	var path string
	service, _, root := newPlugins(t, func() (string, error) { return path, nil })
	path = filepath.Join(root, "bad.zip")
	if err := os.WriteFile(path, []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := service.Preview(context.Background())
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.PluginInvalidArchive {
		t.Fatalf("error %v", err)
	}
}

func newPlugins(t *testing.T, choose func() (string, error)) (*wails.PluginService, *registry.Registry, string) {
	t.Helper()
	root := t.TempDir()
	store := yamlconfig.New(filepath.Join(root, "config.yaml"))
	toolRegistry := registry.New()
	return wails.NewPluginService(store, newInstaller(t, root, toolRegistry), choose, nil), toolRegistry, root
}

func newInstaller(t *testing.T, root string, toolRegistry *registry.Registry) *installer.Service {
	t.Helper()
	toolPolicy, err := policy.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	log := &commandtest.Log{}
	core, err := command.NewCore(command.Deps{
		Policy:   toolPolicy,
		Approver: &commandtest.Approver{Log: log},
		Journal:  &commandtest.Journal{Log: log},
	})
	if err != nil {
		t.Fatal(err)
	}
	pluginInstaller, err := installer.New(installer.Deps{
		Dirs:     appdirs.In(root),
		Keys:     make(memorySecrets),
		Host:     toolHost{tool: "echo"},
		Registry: toolRegistry,
		Core:     core,
	})
	if err != nil {
		t.Fatal(err)
	}
	return pluginInstaller
}

func registryHas(toolRegistry *registry.Registry, name string) bool {
	for _, got := range toolRegistry.Names() {
		if got == name {
			return true
		}
	}
	return false
}

func writePluginZip(t *testing.T, root, id string) string {
	t.Helper()
	body := "id: \"" + id + "\"\nversion: \"0.1.0\"\ndescription: \"Echo\"\nauthor: \"kleia\"\ntype: \"wasm\"\ncapabilities: []\ndomains: []\nmodule_tools: []\nconfig_schema: {\"type\": \"object\"}\n"
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	for name, payload := range map[string][]byte{
		"plugin.yaml":     []byte(body),
		"bin/plugin.wasm": []byte("wasm"),
	} {
		writer, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(payload); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join(root, "picked")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "plugin.zip")
	if err := os.WriteFile(path, buffer.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

type toolHost struct{ tool string }

func (host toolHost) Compile(context.Context, []byte, uint64) (ports.WasmHostModule, error) {
	return toolModule(host), nil
}

type toolModule struct{ tool string }

func (fake toolModule) Instantiate(context.Context, ports.WasmGuestSpec) (ports.WasmGuest, error) {
	return toolGuest(fake), nil
}

func (fake toolModule) Close(context.Context) error { return nil }

type toolGuest struct{ tool string }

func (guest toolGuest) Close(context.Context) error { return nil }

func (guest toolGuest) Exchange(_ context.Context, request []byte) ([]byte, error) {
	var message struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	if err := json.Unmarshal(request, &message); err != nil {
		return nil, err
	}
	var result any
	switch message.Method {
	case "initialize":
		result = map[string]any{"ok": true}
	case "tools/list":
		result = map[string]any{"tools": []any{map[string]any{
			"name": guest.tool, "description": guest.tool, "inputSchema": json.RawMessage(`{"type":"object"}`),
		}}}
	default:
		return nil, errors.New("method")
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  json.RawMessage `json:"result"`
	}{JSONRPC: "2.0", ID: message.ID, Result: raw})
}
