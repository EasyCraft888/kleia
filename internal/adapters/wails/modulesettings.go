package wails

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/schemaform"
)

// ModuleView is a module page of the settings, rendered by SchemaForm.
type ModuleView struct {
	ID          string          `json:"id"`
	Version     string          `json:"version,omitempty"`
	Description string          `json:"description,omitempty"`
	Schema      json.RawMessage `json:"schema"`
	UISchema    json.RawMessage `json:"uiSchema,omitempty"`
	// Config is the current configuration, secret fields removed.
	Config  json.RawMessage `json:"config"`
	Enabled bool            `json:"enabled"`
	// Secrets lists the secret fields (JSON pointers) and whether a value is
	// stored in the keychain.
	Secrets map[string]bool `json:"secrets,omitempty"`
	// Error tells why the module is disabled (schema or configuration).
	Error *ErrorPayload `json:"error,omitempty"`
	// AccountKinds are the module's account kinds, by name (ADR 0019).
	AccountKinds map[string]AccountKindView `json:"accountKinds,omitempty"`
	// Accounts are the module's accounts, sorted by id.
	Accounts []AccountView `json:"accounts,omitempty"`
	// Privileged: the module runs programs installed on the computer
	// (ADR 0099).
	Privileged bool `json:"privileged,omitempty"`
	// Programs are the programs it runs, and whether each is installed.
	Programs []ProgramView `json:"programs,omitempty"`
}

// ProgramView is a program a module runs.
type ProgramView struct {
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
}

// ProgramCatalog is a ModuleCatalog that can tell whether the programs of
// its modules are installed (ADR 0099).
type ProgramCatalog interface {
	ProgramInstalled(name string) bool
}

// ModuleCatalog lists the built-in modules.
type ModuleCatalog interface {
	Manifests() []module.Manifest
}

// TesterCatalog is a ModuleCatalog whose modules may have a connection test
// for their accounts.
type TesterCatalog interface {
	// Tester is the connection test of the module's accounts; nil when they
	// have none.
	Tester(moduleID string) module.AccountTester
}

// KindCatalog is a ModuleCatalog whose modules may have account kinds not
// available on this computer (ADR 0029).
type KindCatalog interface {
	// KindAvailable tells whether a kind of the module can be used here;
	// nil when they all can. It never reaches an app.
	KindAvailable(moduleID string) func(kind string) bool
}

// ConnectorCatalog is a ModuleCatalog whose modules may have a connect
// step for their accounts (ADR 0028).
type ConnectorCatalog interface {
	// Connector is the connect step of the module's accounts; nil when
	// they have none.
	Connector(moduleID string) module.AccountConnector
}

// CheckerCatalog is a ModuleCatalog whose modules may check their
// accounts when they are saved.
type CheckerCatalog interface {
	// Checker checks the module's accounts at save; nil when they have no
	// check.
	Checker(moduleID string) module.AccountChecker
}

func (service *SettingsService) checker(moduleID string) module.AccountChecker {
	catalog, ok := service.modules.(CheckerCatalog)
	if !ok {
		return nil
	}
	return catalog.Checker(moduleID)
}

func (service *SettingsService) manifests() []module.Manifest {
	if service.modules == nil {
		return nil
	}
	return service.modules.Manifests()
}

func (service *SettingsService) kindAvailable(moduleID string) func(kind string) bool {
	catalog, ok := service.modules.(KindCatalog)
	if !ok {
		return nil
	}
	return catalog.KindAvailable(moduleID)
}

func (service *SettingsService) programViews(names []string) []ProgramView {
	catalog, ok := service.modules.(ProgramCatalog)
	if !ok || len(names) == 0 {
		return nil
	}
	out := make([]ProgramView, 0, len(names))
	for _, name := range names {
		out = append(out, ProgramView{Name: name, Installed: catalog.ProgramInstalled(name)})
	}
	return out
}

func (service *SettingsService) tester(moduleID string) module.AccountTester {
	catalog, ok := service.modules.(TesterCatalog)
	if !ok {
		return nil
	}
	return catalog.Tester(moduleID)
}

type manifestModule struct{ manifest module.Manifest }

func (entry manifestModule) Manifest() module.Manifest { return entry.manifest }

// Modules returns the settings pages of the built-in modules.
func (service *SettingsService) Modules(ctx context.Context) []ModuleView {
	settings := service.store.Current()
	var out []ModuleView
	for _, manifest := range service.manifests() {
		status := module.Resolve([]module.Module{manifestModule{manifest}}, settings)[0]
		config := settings.Modules[manifest.ID].Config
		if len(bytes.TrimSpace(config)) == 0 {
			config = manifest.DefaultConfig
		}
		config = withoutSecrets(config, schemaform.Secrets(manifest.ConfigSchema))
		view := ModuleView{
			ID: manifest.ID, Version: manifest.Version, Description: manifest.Description, Schema: manifest.ConfigSchema,
			UISchema: manifest.UISchema, Config: config, Enabled: status.Enabled,
		}
		if user, set := settings.Modules[manifest.ID]; set {
			view.Enabled = user.Enabled
		} else {
			view.Enabled = manifest.EnabledByDefault
		}
		if status.Error != nil {
			view.Error = payload(status.Error)
		}
		view.Privileged = manifest.Privileged
		view.Programs = service.programViews(manifest.Programs)
		view.AccountKinds = accountKindViews(manifest, service.kindAvailable(manifest.ID))
		view.Accounts = service.accountViews(ctx, manifest, status, settings.Modules[manifest.ID].Accounts)
		for _, pointer := range schemaform.Secrets(manifest.ConfigSchema) {
			if view.Secrets == nil {
				view.Secrets = map[string]bool{}
			}
			stored := false
			if service.secrets != nil {
				if value, err := service.secrets.Get(ctx, module.SecretRef(manifest.ID, pointer)); err == nil && value != "" {
					stored = true
				}
			}
			view.Secrets[pointer] = stored
		}
		out = append(out, view)
	}
	return out
}

// pointerGet / pointerSet / pointerDelete work on one or two levels.
func split(pointer string) []string { return strings.Split(strings.Trim(pointer, "/"), "/") }

func pointerGet(document map[string]any, pointer string) (any, bool) {
	var node any = document
	for _, part := range split(pointer) {
		object, ok := node.(map[string]any)
		if !ok {
			return nil, false
		}
		if node, ok = object[part]; !ok {
			return nil, false
		}
	}
	return node, true
}

func pointerSet(document map[string]any, pointer string, value any) {
	parts := split(pointer)
	node := document
	for _, part := range parts[:len(parts)-1] {
		next, ok := node[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			node[part] = next
		}
		node = next
	}
	node[parts[len(parts)-1]] = value
}

func pointerDelete(document map[string]any, pointer string) {
	parts := split(pointer)
	node := document
	for _, part := range parts[:len(parts)-1] {
		next, ok := node[part].(map[string]any)
		if !ok {
			return
		}
		node = next
	}
	delete(node, parts[len(parts)-1])
}

// SaveModuleConfig validates and saves a module's configuration. Secret
// fields go to the system keychain and never to the configuration file; an
// empty secret keeps the stored one. Errors are per field
// (settings.invalid_config).
func (service *SettingsService) SaveModuleConfig(ctx context.Context, id string, config json.RawMessage, enabled bool) error {
	var found *module.Manifest
	for _, manifest := range service.manifests() {
		if manifest.ID == id {
			found = &manifest
		}
	}
	if found == nil {
		return fail(errcode.New(errcode.SettingsUnknownModule, "id", id))
	}
	values := map[string]any{}
	if len(bytes.TrimSpace(config)) > 0 {
		if err := json.Unmarshal(config, &values); err != nil {
			return fail(errcode.Wrap(errcode.SettingsInvalidConfig, err))
		}
	}
	secrets := schemaform.Secrets(found.ConfigSchema)
	// Validation sees the secrets: the new ones, or the stored ones.
	toWrite := map[string]string{}
	for _, pointer := range secrets {
		if value, ok := pointerGet(values, pointer); ok {
			if secret, _ := value.(string); secret != "" {
				toWrite[pointer] = secret
				continue
			}
		}
		if service.secrets != nil {
			if stored, err := service.secrets.Get(ctx, module.SecretRef(id, pointer)); err == nil && stored != "" {
				pointerSet(values, pointer, stored)
				continue
			}
		}
		pointerDelete(values, pointer)
	}
	full, err := json.Marshal(values)
	if err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalidConfig, err))
	}
	fields, err := module.Validate(*found, full)
	if err != nil {
		return fail(err)
	}
	if fields != nil {
		return fail(errcode.New(errcode.SettingsInvalidConfig).WithFields(fields))
	}
	for pointer, value := range toWrite {
		if service.secrets == nil {
			return fail(errcode.New(errcode.SettingsKeychainUnavailable))
		}
		if err := service.secrets.Set(ctx, module.SecretRef(id, pointer), value); err != nil {
			return fail(errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
		}
	}
	for _, pointer := range secrets {
		pointerDelete(values, pointer)
	}
	clean, err := json.Marshal(values)
	if err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalidConfig, err))
	}
	settings := service.store.Current()
	if settings.Modules == nil {
		settings.Modules = map[string]ports.ModuleConfig{}
	}
	// The accounts have their own settings (ADR 0019): kept as they are.
	settings.Modules[id] = ports.ModuleConfig{Enabled: enabled, Config: clean, Accounts: settings.Modules[id].Accounts}
	return service.save(settings)
}
