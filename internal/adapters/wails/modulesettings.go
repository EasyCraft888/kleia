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
	// (ADR 0053).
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
// its modules are installed (ADR 0053).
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

func (s *SettingsService) checker(moduleID string) module.AccountChecker {
	c, ok := s.modules.(CheckerCatalog)
	if !ok {
		return nil
	}
	return c.Checker(moduleID)
}

func (s *SettingsService) manifests() []module.Manifest {
	if s.modules == nil {
		return nil
	}
	return s.modules.Manifests()
}

func (s *SettingsService) kindAvailable(moduleID string) func(kind string) bool {
	c, ok := s.modules.(KindCatalog)
	if !ok {
		return nil
	}
	return c.KindAvailable(moduleID)
}

func (s *SettingsService) programViews(names []string) []ProgramView {
	c, ok := s.modules.(ProgramCatalog)
	if !ok || len(names) == 0 {
		return nil
	}
	out := make([]ProgramView, 0, len(names))
	for _, n := range names {
		out = append(out, ProgramView{Name: n, Installed: c.ProgramInstalled(n)})
	}
	return out
}

func (s *SettingsService) tester(moduleID string) module.AccountTester {
	c, ok := s.modules.(TesterCatalog)
	if !ok {
		return nil
	}
	return c.Tester(moduleID)
}

type mod struct{ m module.Manifest }

func (x mod) Manifest() module.Manifest { return x.m }

// Modules returns the settings pages of the built-in modules.
func (s *SettingsService) Modules(ctx context.Context) []ModuleView {
	settings := s.store.Current()
	var out []ModuleView
	for _, man := range s.manifests() {
		st := module.Resolve([]module.Module{mod{man}}, settings)[0]
		cfg := settings.Modules[man.ID].Config
		if len(bytes.TrimSpace(cfg)) == 0 {
			cfg = man.DefaultConfig
		}
		cfg = withoutSecrets(cfg, schemaform.Secrets(man.ConfigSchema))
		v := ModuleView{
			ID: man.ID, Version: man.Version, Description: man.Description, Schema: man.ConfigSchema,
			UISchema: man.UISchema, Config: cfg, Enabled: st.Enabled,
		}
		if user, set := settings.Modules[man.ID]; set {
			v.Enabled = user.Enabled
		} else {
			v.Enabled = man.EnabledByDefault
		}
		if st.Error != nil {
			v.Error = payload(st.Error)
		}
		v.Privileged = man.Privileged
		v.Programs = s.programViews(man.Programs)
		v.AccountKinds = accountKindViews(man, s.kindAvailable(man.ID))
		v.Accounts = s.accountViews(ctx, man, st, settings.Modules[man.ID].Accounts)
		for _, p := range schemaform.Secrets(man.ConfigSchema) {
			if v.Secrets == nil {
				v.Secrets = map[string]bool{}
			}
			stored := false
			if s.secrets != nil {
				if val, err := s.secrets.Get(ctx, module.SecretRef(man.ID, p)); err == nil && val != "" {
					stored = true
				}
			}
			v.Secrets[p] = stored
		}
		out = append(out, v)
	}
	return out
}

// pointerGet / pointerSet / pointerDelete work on one or two levels.
func split(pointer string) []string { return strings.Split(strings.Trim(pointer, "/"), "/") }

func pointerGet(m map[string]any, pointer string) (any, bool) {
	var node any = m
	for _, part := range split(pointer) {
		obj, ok := node.(map[string]any)
		if !ok {
			return nil, false
		}
		if node, ok = obj[part]; !ok {
			return nil, false
		}
	}
	return node, true
}

func pointerSet(m map[string]any, pointer string, value any) {
	parts := split(pointer)
	node := m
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

func pointerDelete(m map[string]any, pointer string) {
	parts := split(pointer)
	node := m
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
func (s *SettingsService) SaveModuleConfig(ctx context.Context, id string, config json.RawMessage, enabled bool) error {
	var man *module.Manifest
	for _, m := range s.manifests() {
		if m.ID == id {
			man = &m
		}
	}
	if man == nil {
		return fail(errcode.New(errcode.SettingsUnknownModule, "id", id))
	}
	values := map[string]any{}
	if len(bytes.TrimSpace(config)) > 0 {
		if err := json.Unmarshal(config, &values); err != nil {
			return fail(errcode.Wrap(errcode.SettingsInvalidConfig, err))
		}
	}
	secrets := schemaform.Secrets(man.ConfigSchema)
	// Validation sees the secrets: the new ones, or the stored ones.
	toWrite := map[string]string{}
	for _, p := range secrets {
		if v, ok := pointerGet(values, p); ok {
			if str, _ := v.(string); str != "" {
				toWrite[p] = str
				continue
			}
		}
		if s.secrets != nil {
			if stored, err := s.secrets.Get(ctx, module.SecretRef(id, p)); err == nil && stored != "" {
				pointerSet(values, p, stored)
				continue
			}
		}
		pointerDelete(values, p)
	}
	full, err := json.Marshal(values)
	if err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalidConfig, err))
	}
	fields, err := module.Validate(*man, full)
	if err != nil {
		return fail(err)
	}
	if fields != nil {
		return fail(errcode.New(errcode.SettingsInvalidConfig).WithFields(fields))
	}
	for p, v := range toWrite {
		if s.secrets == nil {
			return fail(errcode.New(errcode.SettingsKeychainUnavailable))
		}
		if err := s.secrets.Set(ctx, module.SecretRef(id, p), v); err != nil {
			return fail(errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
		}
	}
	for _, p := range secrets {
		pointerDelete(values, p)
	}
	clean, err := json.Marshal(values)
	if err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalidConfig, err))
	}
	settings := s.store.Current()
	if settings.Modules == nil {
		settings.Modules = map[string]ports.ModuleConfig{}
	}
	// The accounts have their own settings (ADR 0019): kept as they are.
	settings.Modules[id] = ports.ModuleConfig{Enabled: enabled, Config: clean, Accounts: settings.Modules[id].Accounts}
	return s.save(settings)
}
