package acceptance_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/plugins/installer"
	pluginmanifest "github.com/easycraft/kleia/internal/plugins/manifest"
	"github.com/easycraft/kleia/internal/plugins/signing"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// installWorld drives the installer with a fake Wasm host. The host answers
// tools/list with the tool the scenario names, so no wasm module is compiled.
type installWorld struct {
	root      string
	dirs      appdirs.Dirs
	keys      *memStore
	sign      *signing.Service
	svc       *installer.Service
	reg       *registry.Registry
	host      *scriptHost
	source    string
	zipBytes  []byte
	id        string
	version   string
	caps      []string
	modules   []string
	deps      []pluginDependency
	settings  ports.Settings
	shown     installer.Preview
	saved     ports.Settings
	savedOnce bool
}

func (iw *installWorld) ensure() error {
	if iw.svc != nil {
		return nil
	}
	root, err := os.MkdirTemp("", "kleia-install-")
	if err != nil {
		return err
	}
	iw.root = root
	iw.dirs = appdirs.In(root)
	iw.keys = &memStore{}
	iw.sign = signing.New(iw.dirs, iw.keys)
	pol, err := policy.New(nil)
	if err != nil {
		return err
	}
	log := &commandtest.Log{}
	core, err := command.NewCore(command.Deps{
		Policy:   pol,
		Approver: &commandtest.Approver{Log: log},
		Journal:  &commandtest.Journal{Log: log},
	})
	if err != nil {
		return err
	}
	iw.reg = registry.New()
	iw.host = &scriptHost{}
	svc, err := installer.New(installer.Deps{
		Dirs:     iw.dirs,
		Keys:     iw.keys,
		Host:     iw.host,
		Registry: iw.reg,
		Core:     core,
	})
	if err != nil {
		return err
	}
	iw.svc = svc
	return nil
}

func (iw *installWorld) writeArchive(id string, priv ed25519.PrivateKey) error {
	if err := iw.ensure(); err != nil {
		return err
	}
	var archive pluginWorld
	archive.baseline()
	archive.id = id
	if iw.version != "" {
		archive.version = iw.version
	}
	archive.capabilities = append([]string(nil), iw.caps...)
	archive.moduleTools = append([]string(nil), iw.modules...)
	archive.dependencies = append([]pluginDependency(nil), iw.deps...)
	reader, _, err := archive.reader()
	if err != nil {
		return err
	}
	zip, err := io.ReadAll(reader)
	if err != nil {
		return err
	}
	dir := filepath.Join(iw.root, "picked-"+id+"-"+archive.version)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, "plugin.zip")
	if err := os.WriteFile(path, zip, 0o600); err != nil {
		return err
	}
	iw.source = path
	iw.zipBytes = zip
	iw.id = id
	if priv != nil {
		sigPath := filepath.Join(dir, "plugin.sig")
		if err := os.WriteFile(sigPath, detached(zip, priv, false), 0o600); err != nil {
			return err
		}
		if err := os.Chmod(sigPath, 0o400); err != nil {
			return err
		}
	}
	return os.Chmod(path, 0o400)
}

func (iw *installWorld) remember(id string) {
	if iw.settings.Plugins == nil {
		iw.settings.Plugins = map[string]ports.PluginConfig{}
	}
	cfg := iw.settings.Plugins[id]
	cfg.Enabled = true
	cfg.Capabilities = append([]string(nil), iw.caps...)
	iw.settings.Plugins[id] = cfg
}

func (iw *installWorld) unsigned(id, tool string) error {
	iw.version = "0.1.0"
	iw.caps = nil
	iw.modules = nil
	if err := iw.writeArchive(id, nil); err != nil {
		return err
	}
	iw.host.tool = tool
	return nil
}

func (iw *installWorld) signedByAuthor(id, tool string) error {
	_, priv, err := freshKey()
	if err != nil {
		return err
	}
	iw.version = "0.1.0"
	iw.caps = nil
	iw.modules = nil
	if err := iw.writeArchive(id, priv); err != nil {
		return err
	}
	iw.host.tool = tool
	return nil
}

func (iw *installWorld) seed(id, moduleTool, capability string) error {
	iw.version = "0.1.0"
	iw.caps = nil
	if capability != "" {
		iw.caps = []string{capability}
	}
	iw.modules = []string{moduleTool}
	if err := iw.writeArchive(id, nil); err != nil {
		return err
	}
	if _, err := iw.sign.Install(context.Background(), iw.source, iw.settings); err != nil {
		return err
	}
	iw.remember(id)
	return nil
}

func (iw *installWorld) addModuleTool(id, tool, moduleTool string) error {
	if id != iw.id {
		return fmt.Errorf("update id %s, installed %s", id, iw.id)
	}
	iw.modules = append(append([]string{}, iw.modules...), moduleTool)
	iw.version = "0.2.0"
	if err := iw.writeArchive(id, nil); err != nil {
		return err
	}
	iw.host.tool = tool
	return nil
}

func (iw *installWorld) keepSets(id, tool string) error {
	if id != iw.id {
		return fmt.Errorf("update id %s, installed %s", id, iw.id)
	}
	iw.version = "0.2.0"
	if err := iw.writeArchive(id, nil); err != nil {
		return err
	}
	iw.host.tool = tool
	return nil
}

func (iw *installWorld) preview() error {
	got, err := iw.svc.Preview(context.Background(), iw.source, iw.settings)
	iw.shown = got
	return err
}

func (iw *installWorld) unchanged() error {
	got, err := os.ReadFile(iw.source)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, iw.zipBytes) {
		return errors.New("picked archive changed")
	}
	return nil
}

func (iw *installWorld) accept() error {
	next, err := iw.svc.Accept(context.Background(), iw.settings)
	if err != nil {
		return err
	}
	iw.settings = next
	return iw.unchanged()
}

func (iw *installWorld) cancel() error {
	if err := iw.svc.Cancel(); err != nil {
		return err
	}
	name := "local." + iw.id + "." + iw.host.tool
	if slices.Contains(iw.reg.Names(), name) {
		return fmt.Errorf("cancel registered %s", name)
	}
	return nil
}

func (iw *installWorld) saveOnce() error {
	if iw.savedOnce {
		return errors.New("settings saved twice")
	}
	store := yamlconfig.New(iw.dirs.ConfigFile())
	if err := store.Save(iw.settings); err != nil {
		return err
	}
	loaded, err := store.Load(context.Background())
	if err != nil {
		return err
	}
	iw.saved = loaded
	iw.savedOnce = true
	return nil
}

func (iw *installWorld) contains(name string) error {
	if !slices.Contains(iw.reg.Names(), name) {
		return fmt.Errorf("registry has %v", iw.reg.Names())
	}
	return nil
}

func (iw *installWorld) missing(name string) error {
	if slices.Contains(iw.reg.Names(), name) {
		return fmt.Errorf("registry contains %s", name)
	}
	return nil
}

func (iw *installWorld) enabled(id string) error {
	plugin, ok := iw.saved.Plugins[id]
	if !ok || !plugin.Enabled {
		return fmt.Errorf("saved plugin %+v", iw.saved.Plugins[id])
	}
	if plugin.AcceptedKey != "" {
		return errors.New("unsigned plugin stored an accepted key")
	}
	return nil
}

func (iw *installWorld) noRule() error {
	if len(iw.saved.Permissions) != 0 {
		return fmt.Errorf("permissions %+v", iw.saved.Permissions)
	}
	raw, err := os.ReadFile(iw.dirs.ConfigFile())
	if err != nil {
		return err
	}
	if bytes.Contains(raw, []byte("permissions:")) {
		return errors.New("settings file has permission rules")
	}
	if bytes.Contains(raw, []byte("local."+iw.id+".")) {
		return errors.New("settings file names a plugin tool")
	}
	return nil
}

func (iw *installWorld) absent(id string) error {
	_, err := os.Stat(filepath.Join(iw.dirs.Plugins, id))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("plugin directory %s exists", id)
}

func (iw *installWorld) settingsAbsent() error {
	_, err := os.Stat(iw.dirs.ConfigFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.New("settings file was written")
}

func (iw *installWorld) readInstalled(id string) (pluginmanifest.Manifest, error) {
	raw, err := os.ReadFile(filepath.Join(iw.dirs.Plugins, id, "plugin.zip"))
	if err != nil {
		return pluginmanifest.Manifest{}, err
	}
	return pluginmanifest.Open(bytes.NewReader(raw), int64(len(raw)), pluginmanifest.Host{Capabilities: []string{"modules"}})
}

func (iw *installWorld) installedTools(id, list string) error {
	got, err := iw.readInstalled(id)
	if err != nil {
		return err
	}
	if strings.Join(got.ModuleTools, ", ") != list {
		return fmt.Errorf("module tools %v", got.ModuleTools)
	}
	return nil
}

func (iw *installWorld) agreement(want bool) error {
	if iw.shown.Agreement != want {
		return fmt.Errorf("agreement %v", iw.shown.Agreement)
	}
	return nil
}

func (iw *installWorld) classIs(class string) error {
	if iw.shown.Class != class {
		return fmt.Errorf("class %s", iw.shown.Class)
	}
	switch class {
	case installer.ClassLocal:
		if !iw.shown.Accepted {
			return errors.New("local archive is not accepted")
		}
	case installer.ClassUnknown:
		if iw.shown.Accepted {
			return errors.New("unknown author is already accepted")
		}
	}
	return nil
}

func (iw *installWorld) isNew(id string) error {
	zip, err := os.ReadFile(filepath.Join(iw.dirs.Plugins, id, "plugin.zip"))
	if err != nil {
		return err
	}
	if !bytes.Equal(zip, iw.zipBytes) {
		return errors.New("installed archive is not the new one")
	}
	plugin := iw.settings.Plugins[id]
	if !plugin.Enabled || plugin.AcceptedKey != "" || len(iw.settings.Permissions) != 0 {
		return fmt.Errorf("settings %+v permissions %v", plugin, iw.settings.Permissions)
	}
	return nil
}

type scriptHost struct {
	tool string
}

func (h *scriptHost) Compile(context.Context, []byte, uint64) (ports.WasmHostModule, error) {
	return scriptModule{tool: h.tool}, nil
}

type scriptModule struct{ tool string }

func (m scriptModule) Instantiate(context.Context, ports.WasmGuestSpec) (ports.WasmGuest, error) {
	return scriptGuest(m), nil
}

func (m scriptModule) Close(context.Context) error { return nil }

type scriptGuest struct{ tool string }

func (g scriptGuest) Close(context.Context) error { return nil }

func (g scriptGuest) Exchange(_ context.Context, request []byte) ([]byte, error) {
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	if err := json.Unmarshal(request, &req); err != nil {
		return nil, err
	}
	switch req.Method {
	case "initialize":
		return scriptResult(req.ID, map[string]any{"ok": true})
	case "tools/list":
		tools := []any{}
		if g.tool != "" {
			tools = append(tools, map[string]any{
				"name":        g.tool,
				"description": g.tool,
				"inputSchema": json.RawMessage(`{"type":"object"}`),
			})
		}
		return scriptResult(req.ID, map[string]any{"tools": tools})
	default:
		return nil, fmt.Errorf("method %s", req.Method)
	}
}

func scriptResult(id json.RawMessage, result any) ([]byte, error) {
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  json.RawMessage `json:"result"`
	}{JSONRPC: "2.0", ID: id, Result: raw})
}

func registerInstall(sc *godog.ScenarioContext, current func() *installWorld) {
	sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
		if iw := current(); iw != nil && iw.root != "" {
			if rerr := os.RemoveAll(iw.root); err == nil {
				err = rerr
			}
		}
		return ctx, err
	})
	step(sc, `^an unsigned install of "([^"]*)" exporting "([^"]*)"$`, func(id, tool string) error {
		return current().unsigned(id, tool)
	})
	step(sc, `^an install of "([^"]*)" signed by another author exporting "([^"]*)"$`, func(id, tool string) error {
		return current().signedByAuthor(id, tool)
	})
	step(sc, `^the plugin "([^"]*)" is installed with the module tool "([^"]*)"$`, func(id, tool string) error {
		return current().seed(id, tool, "")
	})
	step(sc, `^the plugin "([^"]*)" is installed with the module tool "([^"]*)" and the capability "([^"]*)"$`, func(id, tool, capability string) error {
		return current().seed(id, tool, capability)
	})
	step(sc, `^an unsigned update of "([^"]*)" exporting "([^"]*)" adds the module tool "([^"]*)"$`, func(id, tool, moduleTool string) error {
		return current().addModuleTool(id, tool, moduleTool)
	})
	step(sc, `^an unsigned update of "([^"]*)" exporting "([^"]*)" keeps those sets$`, func(id, tool string) error {
		return current().keepSets(id, tool)
	})
	step(sc, `^the user previews that archive$`, func() error {
		return current().preview()
	})
	step(sc, `^the picked archive is unchanged$`, func() error {
		return current().unchanged()
	})
	step(sc, `^the user accepts the install$`, func() error {
		return current().accept()
	})
	step(sc, `^the user cancels the install$`, func() error {
		return current().cancel()
	})
	step(sc, `^the user declines the update$`, func() error {
		return current().cancel()
	})
	step(sc, `^the plugin settings are saved once$`, func() error {
		return current().saveOnce()
	})
	step(sc, `^the registry contains "([^"]*)"$`, func(name string) error {
		return current().contains(name)
	})
	step(sc, `^the registry does not contain "([^"]*)"$`, func(name string) error {
		return current().missing(name)
	})
	step(sc, `^the saved plugin "([^"]*)" is enabled$`, func(id string) error {
		return current().enabled(id)
	})
	step(sc, `^the saved settings have no permission rule$`, func() error {
		return current().noRule()
	})
	step(sc, `^the plugins directory has no "([^"]*)"$`, func(id string) error {
		return current().absent(id)
	})
	step(sc, `^the settings file was not written$`, func() error {
		return current().settingsAbsent()
	})
	step(sc, `^the preview requires a new agreement$`, func() error {
		return current().agreement(true)
	})
	step(sc, `^the preview does not require a new agreement$`, func() error {
		return current().agreement(false)
	})
	step(sc, `^the installed module tools of "([^"]*)" are "([^"]*)"$`, func(id, list string) error {
		return current().installedTools(id, list)
	})
	step(sc, `^the installed plugin "([^"]*)" is the new archive$`, func(id string) error {
		return current().isNew(id)
	})
	step(sc, `^the preview class is "([^"]*)"$`, func(class string) error {
		return current().classIs(class)
	})
}
