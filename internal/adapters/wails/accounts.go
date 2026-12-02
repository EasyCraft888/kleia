package wails

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// AccountKindView is an account kind of a module: the schema SchemaForm
// renders for one account (ADR 0019).
type AccountKindView struct {
	Schema   json.RawMessage `json:"schema"`
	UISchema json.RawMessage `json:"uiSchema,omitempty"`
	// Available tells whether the kind can be used on this computer: the
	// settings offer only those for a new account (ADR 0029). An account
	// of a kind not available is still listed.
	Available bool `json:"available"`
}

// AccountView is an account of a module, as the settings list it.
type AccountView struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Config is the account's configuration; secrets are never in it.
	Config json.RawMessage `json:"config"`
	// Secrets lists the kind's secret fields (JSON pointers) and whether a
	// value is stored in the keychain.
	Secrets map[string]bool `json:"secrets,omitempty"`
	// Error tells why the account is disabled.
	Error *ErrorPayload `json:"error,omitempty"`
}

// AccountCheckView is the result of the connection test on one side.
type AccountCheckView struct {
	Side  string        `json:"side"` // read, send
	OK    bool          `json:"ok"`
	Error *ErrorPayload `json:"error,omitempty"`
}

// AccountTestView is the result of a connection test: one line per side.
type AccountTestView struct {
	Checks []AccountCheckView `json:"checks"`
}

func (service *SettingsService) manifest(id string) (module.Manifest, error) {
	for _, manifest := range service.manifests() {
		if manifest.ID == id {
			return manifest, nil
		}
	}
	return module.Manifest{}, fail(errcode.New(errcode.SettingsUnknownModule, "id", id))
}

// accountViews lists a module's accounts, sorted by id.
func (service *SettingsService) accountViews(ctx context.Context, manifest module.Manifest, status module.Status, accounts map[string]ports.AccountConfig) []AccountView {
	statuses := map[string]module.AccountStatus{}
	for _, status := range status.Accounts {
		statuses[status.ID] = status
	}
	out := make([]AccountView, 0, len(accounts))
	for _, id := range slices.Sorted(maps.Keys(accounts)) {
		account := accounts[id]
		config := withoutSecrets(account.Config, module.AccountSecrets(manifest, account.Kind))
		view := AccountView{ID: id, Kind: account.Kind, Config: config}
		if coded := statuses[id].Error; coded != nil {
			view.Error = payload(coded)
		}
		for _, pointer := range module.AccountSecrets(manifest, account.Kind) {
			if view.Secrets == nil {
				view.Secrets = map[string]bool{}
			}
			_, view.Secrets[pointer] = service.storedSecret(ctx, module.AccountSecretRef(manifest.ID, id, field(pointer)))
		}
		out = append(out, view)
	}
	return out
}

// withoutSecrets is a configuration as the webview may see it: every secret
// field removed, even one written by hand in config.yaml. A configuration
// that is not a JSON object is shown empty.
func withoutSecrets(config json.RawMessage, pointers []string) json.RawMessage {
	empty := json.RawMessage(`{}`)
	if len(bytes.TrimSpace(config)) == 0 {
		return empty
	}
	if len(pointers) == 0 {
		return config
	}
	values := map[string]any{}
	if err := json.Unmarshal(config, &values); err != nil || values == nil {
		return empty
	}
	for _, pointer := range pointers {
		pointerDelete(values, pointer)
	}
	out, err := json.Marshal(values)
	if err != nil {
		return empty
	}
	return out
}

// accountKindViews are the module's kinds; available, when set, tells
// which can be used on this computer (all of them otherwise).
func accountKindViews(manifest module.Manifest, available func(kind string) bool) map[string]AccountKindView {
	if len(manifest.AccountKinds) == 0 {
		return nil
	}
	out := make(map[string]AccountKindView, len(manifest.AccountKinds))
	for kind, schema := range manifest.AccountKinds {
		out[kind] = AccountKindView{
			Schema: schema, UISchema: manifest.AccountUISchemas[kind],
			Available: available == nil || available(kind),
		}
	}
	return out
}

// field is the name of a top-level secret field from its pointer.
func field(pointer string) string { return split(pointer)[0] }

// storedSecret reads a secret of the keychain; false when none is stored.
func (service *SettingsService) storedSecret(ctx context.Context, reference ports.SecretRef) (string, bool) {
	if service.secrets == nil {
		return "", false
	}
	value, err := service.secrets.Get(ctx, reference)
	if err != nil || value == "" {
		return "", false
	}
	return value, true
}

// checkAccountID refuses an id that is not a valid account name.
func checkAccountID(id string) error {
	if !module.ValidAccountID(id) {
		if len(id) > module.MaxAccountIDLength && module.ValidAccountID(id[:module.MaxAccountIDLength]) {
			return fail(errcode.New(errcode.SettingsAccountIDTooLong, "id", id, "max", strconv.Itoa(module.MaxAccountIDLength)))
		}
		return fail(errcode.New(errcode.SettingsAccountIDInvalid, "id", id))
	}
	return nil
}

// typedAccount is an account as the form sent it, its secrets apart.
type typedAccount struct {
	values  map[string]any             // the configuration, secrets included (for validation)
	secrets map[ports.SecretRef]string // the secrets to use: typed, or stored
	typed   map[ports.SecretRef]string // the secrets typed in the form
	fields  map[string]ports.SecretRef // secret pointer → keychain reference
}

// readAccount splits the form's configuration: a typed secret wins, an
// empty one keeps the stored one when keepStored. The fields in
// allowMissing may be absent though required: the connect step fills them
// in (ADR 0028).
func (service *SettingsService) readAccount(ctx context.Context, manifest module.Manifest, id, kind string, config json.RawMessage, keepStored bool, allowMissing ...string) (typedAccount, error) {
	account := typedAccount{
		values: map[string]any{}, secrets: map[ports.SecretRef]string{},
		typed: map[ports.SecretRef]string{}, fields: map[string]ports.SecretRef{},
	}
	if len(bytes.TrimSpace(config)) > 0 {
		if err := json.Unmarshal(config, &account.values); err != nil {
			return account, fail(errcode.Wrap(errcode.SettingsInvalidConfig, err))
		}
	}
	for _, pointer := range module.AccountSecrets(manifest, kind) {
		reference := module.AccountSecretRef(manifest.ID, id, field(pointer))
		account.fields[pointer] = reference
		if value, ok := pointerGet(account.values, pointer); ok {
			if secret, _ := value.(string); secret != "" {
				account.typed[reference], account.secrets[reference] = secret, secret
				continue
			}
		}
		if stored, ok := service.storedSecret(ctx, reference); keepStored && ok {
			account.secrets[reference] = stored
			pointerSet(account.values, pointer, stored)
			continue
		}
		pointerDelete(account.values, pointer)
	}
	full, err := json.Marshal(account.values)
	if err != nil {
		return account, fail(errcode.Wrap(errcode.SettingsInvalidConfig, err))
	}
	fields, err := module.ValidateAccount(manifest, kind, full)
	if err != nil {
		return account, fail(errcode.Wrap(errcode.SettingsInvalidConfig, err))
	}
	fields = withoutAllowed(fields, allowMissing)
	if len(fields) > 0 {
		return account, fail(errcode.New(errcode.SettingsInvalidConfig).WithFields(fields))
	}
	return account, nil
}

// clean is the configuration without its secrets, as config.yaml holds it.
func (account typedAccount) clean() (json.RawMessage, error) {
	for pointer := range account.fields {
		pointerDelete(account.values, pointer)
	}
	out, err := json.Marshal(account.values)
	if err != nil {
		return nil, fail(errcode.Wrap(errcode.SettingsInvalidConfig, err))
	}
	return out, nil
}

// missingSecrets are the secret fields neither typed nor stored: a
// connection cannot be tested without them, so none is attempted.
func (account typedAccount) missingSecrets() []errcode.FieldError {
	var out []errcode.FieldError
	for _, pointer := range slices.Sorted(maps.Keys(account.fields)) {
		if _, ok := account.secrets[account.fields[pointer]]; !ok {
			out = append(out, errcode.FieldError{
				InstancePath: pointer, Keyword: "required",
				Params: map[string]string{"missingProperty": field(pointer)},
			})
		}
	}
	return out
}

// saveAccount writes the typed secrets to the keychain first, then the
// account, secrets removed, to config.yaml: a keychain that refuses leaves
// the file as it was.
func (service *SettingsService) saveAccount(ctx context.Context, moduleID, id string, stored ports.AccountConfig, account typedAccount) error {
	for reference, value := range account.typed {
		if service.secrets == nil {
			return fail(errcode.New(errcode.SettingsKeychainUnavailable))
		}
		if err := service.secrets.Set(ctx, reference, value); err != nil {
			return fail(errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
		}
	}
	config, err := account.clean()
	if err != nil {
		return err
	}
	stored.Config = config
	settings := service.store.Current()
	if settings.Modules == nil {
		settings.Modules = map[string]ports.ModuleConfig{}
	}
	moduleConfig := settings.Modules[moduleID]
	if moduleConfig.Accounts == nil {
		moduleConfig.Accounts = map[string]ports.AccountConfig{}
	}
	moduleConfig.Accounts[id] = stored
	settings.Modules[moduleID] = moduleConfig
	return service.save(settings)
}

// checkAccount runs the module's check of an account about to be saved, on its
// configuration without its secrets.
func (service *SettingsService) checkAccount(ctx context.Context, moduleID, id, kind string, account typedAccount) error {
	checker := service.checker(moduleID)
	if checker == nil {
		return nil
	}
	config, err := account.clean()
	if err != nil {
		return err
	}
	return fail(checker.CheckAccount(ctx, id, kind, config))
}

// newStamp is a fresh account stamp: 8 random bytes, lowercase hex
// (ADR 0019).
func newStamp() (string, error) {
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("account stamp: %w", err)
	}
	return hex.EncodeToString(random), nil
}

// AddAccount adds an account to a module. The id is the name typed by the
// user: it never changes. The account gets a new stamp; it does not switch
// the module on.
func (service *SettingsService) AddAccount(ctx context.Context, moduleID, id, kind string, config json.RawMessage) error {
	manifest, err := service.manifest(moduleID)
	if err != nil {
		return err
	}
	if err := checkAccountID(id); err != nil {
		return err
	}
	if _, ok := manifest.AccountKinds[kind]; !ok {
		return fail(errcode.New(errcode.SettingsUnknownAccountKind, "kind", kind))
	}
	if _, exists := service.store.Current().Modules[moduleID].Accounts[id]; exists {
		return fail(errcode.New(errcode.SettingsAccountExists, "id", id))
	}
	account, err := service.readAccount(ctx, manifest, id, kind, config, false)
	if err != nil {
		return err
	}
	if err := service.checkAccount(ctx, moduleID, id, kind, account); err != nil {
		return err
	}
	if err := service.connected(ctx, manifest, id, kind, account, nil); err != nil {
		return err
	}
	stamp, err := newStamp()
	if err != nil {
		return fail(err)
	}
	if err := service.saveAccount(ctx, moduleID, id, ports.AccountConfig{Kind: kind, Stamp: stamp}, account); err != nil {
		return err
	}
	service.connections.drop(moduleID, id)
	return nil
}

// UpdateAccount replaces an account's configuration; its kind and its
// stamp are kept, and an empty secret keeps the stored one.
func (service *SettingsService) UpdateAccount(ctx context.Context, moduleID, id string, config json.RawMessage) error {
	manifest, err := service.manifest(moduleID)
	if err != nil {
		return err
	}
	stored, exists := service.store.Current().Modules[moduleID].Accounts[id]
	if !exists {
		return fail(errcode.New(errcode.SettingsUnknownAccount, "module", moduleID, "id", id))
	}
	account, err := service.readAccount(ctx, manifest, id, stored.Kind, config, true)
	if err != nil {
		return err
	}
	if err := service.checkAccount(ctx, moduleID, id, stored.Kind, account); err != nil {
		return err
	}
	if err := service.connected(ctx, manifest, id, stored.Kind, account, &stored); err != nil {
		return err
	}
	if err := service.saveAccount(ctx, moduleID, id, ports.AccountConfig{Kind: stored.Kind, Stamp: stored.Stamp}, account); err != nil {
		return err
	}
	service.connections.drop(moduleID, id)
	return nil
}

// DeleteAccount removes an account: its secrets, of every kind, from the
// keychain first, then the account from config.yaml. A keychain that
// refuses keeps the account; an absent account is already removed.
func (service *SettingsService) DeleteAccount(ctx context.Context, moduleID, id string) error {
	manifest, err := service.manifest(moduleID)
	if err != nil {
		return err
	}
	settings := service.store.Current()
	moduleConfig := settings.Modules[moduleID]
	if _, exists := moduleConfig.Accounts[id]; !exists {
		return nil
	}
	for _, kind := range slices.Sorted(maps.Keys(manifest.AccountKinds)) {
		for _, pointer := range module.AccountSecrets(manifest, kind) {
			if service.secrets == nil {
				return fail(errcode.New(errcode.SettingsKeychainUnavailable))
			}
			if err := service.secrets.Delete(ctx, module.AccountSecretRef(moduleID, id, field(pointer))); err != nil {
				return fail(errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
			}
		}
	}
	delete(moduleConfig.Accounts, id)
	settings.Modules[moduleID] = moduleConfig
	return service.save(settings)
}

// TestAccount tests an account as typed, before it is saved: the reading
// and the sending side, each with its result. Nothing is stored; an empty
// secret uses the stored one of an existing account.
func (service *SettingsService) TestAccount(ctx context.Context, moduleID, id, kind string, config json.RawMessage) (AccountTestView, error) {
	manifest, err := service.manifest(moduleID)
	if err != nil {
		return AccountTestView{}, err
	}
	tester := service.tester(moduleID)
	if tester == nil {
		return AccountTestView{}, fail(errcode.New(errcode.SettingsAccountTestUnsupported, "module", moduleID))
	}
	if err := checkAccountID(id); err != nil {
		return AccountTestView{}, err
	}
	if _, ok := manifest.AccountKinds[kind]; !ok {
		return AccountTestView{}, fail(errcode.New(errcode.SettingsUnknownAccountKind, "kind", kind))
	}
	_, exists := service.store.Current().Modules[moduleID].Accounts[id]
	account, err := service.readAccount(ctx, manifest, id, kind, config, exists)
	if err != nil {
		return AccountTestView{}, err
	}
	// The secrets of a sign-in not saved yet are tested as typed.
	if pending, ok := service.connections.get(moduleID, id, kind); ok {
		for _, identity := range pending.identities {
			for reference, value := range identity.secrets {
				if _, typed := account.secrets[reference]; !typed {
					account.secrets[reference] = value
				}
			}
		}
	}
	if fields := account.missingSecrets(); fields != nil {
		return AccountTestView{}, fail(errcode.New(errcode.SettingsInvalidConfig).WithFields(fields))
	}
	cleaned, err := account.clean()
	if err != nil {
		return AccountTestView{}, err
	}
	checks, err := tester.TestAccount(ctx, id, kind, cleaned, overlay{own: account.secrets, references: account.fields, base: service.secrets})
	if err != nil {
		return AccountTestView{}, fail(err)
	}
	out := AccountTestView{Checks: make([]AccountCheckView, 0, len(checks))}
	for _, check := range checks {
		view := AccountCheckView{Side: check.Side, OK: check.Err == nil}
		if check.Err != nil {
			view.Error = payload(check.Err)
		}
		out.Checks = append(out.Checks, view)
	}
	return out, nil
}

var errSecretAbsent = fmt.Errorf("settings: no secret for this account: %w", ports.ErrSecretNotFound)

// overlay is the keychain as the connection test sees it: the account's
// secrets as typed (or stored), the rest delegated. It never writes.
type overlay struct {
	own        map[ports.SecretRef]string
	references map[string]ports.SecretRef
	base       SecretStore
}

func (layered overlay) Get(ctx context.Context, reference ports.SecretRef) (string, error) {
	if value, ok := layered.own[reference]; ok {
		return value, nil
	}
	if slices.Contains(slices.Collect(maps.Values(layered.references)), reference) || layered.base == nil {
		return "", fmt.Errorf("%w: %s", errSecretAbsent, reference)
	}
	value, err := layered.base.Get(ctx, reference)
	if err != nil {
		return "", fmt.Errorf("settings: %w", err)
	}
	return value, nil
}

// withoutAllowed removes from the "required" errors the properties allowed
// to be missing (those a connect step fills in): an error that names
// several missing properties keeps only the others, and goes when none is
// left.
func withoutAllowed(fields []errcode.FieldError, allowed []string) []errcode.FieldError {
	if len(allowed) == 0 {
		return fields
	}
	out := fields[:0]
	for _, field := range fields {
		if field.Keyword != "required" {
			out = append(out, field)
			continue
		}
		missing := slices.DeleteFunc(strings.Split(field.Params["missingProperty"], ", "), func(property string) bool {
			return slices.Contains(allowed, property)
		})
		if len(missing) == 0 {
			continue
		}
		field.Params = maps.Clone(field.Params)
		field.Params["missingProperty"] = strings.Join(missing, ", ")
		out = append(out, field)
	}
	return out
}
