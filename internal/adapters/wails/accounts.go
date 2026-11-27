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

func (s *SettingsService) manifest(id string) (module.Manifest, error) {
	for _, m := range s.manifests() {
		if m.ID == id {
			return m, nil
		}
	}
	return module.Manifest{}, fail(errcode.New(errcode.SettingsUnknownModule, "id", id))
}

// accountViews lists a module's accounts, sorted by id.
func (s *SettingsService) accountViews(ctx context.Context, man module.Manifest, st module.Status, accounts map[string]ports.AccountConfig) []AccountView {
	statuses := map[string]module.AccountStatus{}
	for _, a := range st.Accounts {
		statuses[a.ID] = a
	}
	out := make([]AccountView, 0, len(accounts))
	for _, id := range slices.Sorted(maps.Keys(accounts)) {
		acc := accounts[id]
		cfg := withoutSecrets(acc.Config, module.AccountSecrets(man, acc.Kind))
		v := AccountView{ID: id, Kind: acc.Kind, Config: cfg}
		if e := statuses[id].Error; e != nil {
			v.Error = payload(e)
		}
		for _, p := range module.AccountSecrets(man, acc.Kind) {
			if v.Secrets == nil {
				v.Secrets = map[string]bool{}
			}
			_, v.Secrets[p] = s.storedSecret(ctx, module.AccountSecretRef(man.ID, id, field(p)))
		}
		out = append(out, v)
	}
	return out
}

// withoutSecrets is a configuration as the webview may see it: every secret
// field removed, even one written by hand in config.yaml. A configuration
// that is not a JSON object is shown empty.
func withoutSecrets(cfg json.RawMessage, pointers []string) json.RawMessage {
	empty := json.RawMessage(`{}`)
	if len(bytes.TrimSpace(cfg)) == 0 {
		return empty
	}
	if len(pointers) == 0 {
		return cfg
	}
	values := map[string]any{}
	if err := json.Unmarshal(cfg, &values); err != nil || values == nil {
		return empty
	}
	for _, p := range pointers {
		pointerDelete(values, p)
	}
	out, err := json.Marshal(values)
	if err != nil {
		return empty
	}
	return out
}

// accountKindViews are the module's kinds; available, when set, tells
// which can be used on this computer (all of them otherwise).
func accountKindViews(man module.Manifest, available func(kind string) bool) map[string]AccountKindView {
	if len(man.AccountKinds) == 0 {
		return nil
	}
	out := make(map[string]AccountKindView, len(man.AccountKinds))
	for kind, schema := range man.AccountKinds {
		out[kind] = AccountKindView{
			Schema: schema, UISchema: man.AccountUISchemas[kind],
			Available: available == nil || available(kind),
		}
	}
	return out
}

// field is the name of a top-level secret field from its pointer.
func field(pointer string) string { return split(pointer)[0] }

// storedSecret reads a secret of the keychain; false when none is stored.
func (s *SettingsService) storedSecret(ctx context.Context, ref ports.SecretRef) (string, bool) {
	if s.secrets == nil {
		return "", false
	}
	v, err := s.secrets.Get(ctx, ref)
	if err != nil || v == "" {
		return "", false
	}
	return v, true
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
func (s *SettingsService) readAccount(ctx context.Context, man module.Manifest, id, kind string, config json.RawMessage, keepStored bool, allowMissing ...string) (typedAccount, error) {
	a := typedAccount{
		values: map[string]any{}, secrets: map[ports.SecretRef]string{},
		typed: map[ports.SecretRef]string{}, fields: map[string]ports.SecretRef{},
	}
	if len(bytes.TrimSpace(config)) > 0 {
		if err := json.Unmarshal(config, &a.values); err != nil {
			return a, fail(errcode.Wrap(errcode.SettingsInvalidConfig, err))
		}
	}
	for _, p := range module.AccountSecrets(man, kind) {
		ref := module.AccountSecretRef(man.ID, id, field(p))
		a.fields[p] = ref
		if v, ok := pointerGet(a.values, p); ok {
			if str, _ := v.(string); str != "" {
				a.typed[ref], a.secrets[ref] = str, str
				continue
			}
		}
		if stored, ok := s.storedSecret(ctx, ref); keepStored && ok {
			a.secrets[ref] = stored
			pointerSet(a.values, p, stored)
			continue
		}
		pointerDelete(a.values, p)
	}
	full, err := json.Marshal(a.values)
	if err != nil {
		return a, fail(errcode.Wrap(errcode.SettingsInvalidConfig, err))
	}
	fields, err := module.ValidateAccount(man, kind, full)
	if err != nil {
		return a, fail(errcode.Wrap(errcode.SettingsInvalidConfig, err))
	}
	fields = withoutAllowed(fields, allowMissing)
	if len(fields) > 0 {
		return a, fail(errcode.New(errcode.SettingsInvalidConfig).WithFields(fields))
	}
	return a, nil
}

// clean is the configuration without its secrets, as config.yaml holds it.
func (a typedAccount) clean() (json.RawMessage, error) {
	for p := range a.fields {
		pointerDelete(a.values, p)
	}
	out, err := json.Marshal(a.values)
	if err != nil {
		return nil, fail(errcode.Wrap(errcode.SettingsInvalidConfig, err))
	}
	return out, nil
}

// missingSecrets are the secret fields neither typed nor stored: a
// connection cannot be tested without them, so none is attempted.
func (a typedAccount) missingSecrets() []errcode.FieldError {
	var out []errcode.FieldError
	for _, p := range slices.Sorted(maps.Keys(a.fields)) {
		if _, ok := a.secrets[a.fields[p]]; !ok {
			out = append(out, errcode.FieldError{
				InstancePath: p, Keyword: "required",
				Params: map[string]string{"missingProperty": field(p)},
			})
		}
	}
	return out
}

// saveAccount writes the typed secrets to the keychain first, then the
// account, secrets removed, to config.yaml: a keychain that refuses leaves
// the file as it was.
func (s *SettingsService) saveAccount(ctx context.Context, moduleID, id string, acc ports.AccountConfig, a typedAccount) error {
	for ref, v := range a.typed {
		if s.secrets == nil {
			return fail(errcode.New(errcode.SettingsKeychainUnavailable))
		}
		if err := s.secrets.Set(ctx, ref, v); err != nil {
			return fail(errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
		}
	}
	cfg, err := a.clean()
	if err != nil {
		return err
	}
	acc.Config = cfg
	settings := s.store.Current()
	if settings.Modules == nil {
		settings.Modules = map[string]ports.ModuleConfig{}
	}
	m := settings.Modules[moduleID]
	if m.Accounts == nil {
		m.Accounts = map[string]ports.AccountConfig{}
	}
	m.Accounts[id] = acc
	settings.Modules[moduleID] = m
	return s.save(settings)
}

// checkAccount runs the module's check of an account about to be saved, on its
// configuration without its secrets.
func (s *SettingsService) checkAccount(ctx context.Context, moduleID, id, kind string, a typedAccount) error {
	checker := s.checker(moduleID)
	if checker == nil {
		return nil
	}
	cfg, err := a.clean()
	if err != nil {
		return err
	}
	return fail(checker.CheckAccount(ctx, id, kind, cfg))
}

// newStamp is a fresh account stamp: 8 random bytes, lowercase hex
// (ADR 0019).
func newStamp() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("account stamp: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// AddAccount adds an account to a module. The id is the name typed by the
// user: it never changes. The account gets a new stamp; it does not switch
// the module on.
func (s *SettingsService) AddAccount(ctx context.Context, moduleID, id, kind string, config json.RawMessage) error {
	man, err := s.manifest(moduleID)
	if err != nil {
		return err
	}
	if err := checkAccountID(id); err != nil {
		return err
	}
	if _, ok := man.AccountKinds[kind]; !ok {
		return fail(errcode.New(errcode.SettingsUnknownAccountKind, "kind", kind))
	}
	if _, exists := s.store.Current().Modules[moduleID].Accounts[id]; exists {
		return fail(errcode.New(errcode.SettingsAccountExists, "id", id))
	}
	a, err := s.readAccount(ctx, man, id, kind, config, false)
	if err != nil {
		return err
	}
	if err := s.checkAccount(ctx, moduleID, id, kind, a); err != nil {
		return err
	}
	if err := s.connected(ctx, man, id, kind, a, nil); err != nil {
		return err
	}
	stamp, err := newStamp()
	if err != nil {
		return fail(err)
	}
	if err := s.saveAccount(ctx, moduleID, id, ports.AccountConfig{Kind: kind, Stamp: stamp}, a); err != nil {
		return err
	}
	s.connections.drop(moduleID, id)
	return nil
}

// UpdateAccount replaces an account's configuration; its kind and its
// stamp are kept, and an empty secret keeps the stored one.
func (s *SettingsService) UpdateAccount(ctx context.Context, moduleID, id string, config json.RawMessage) error {
	man, err := s.manifest(moduleID)
	if err != nil {
		return err
	}
	acc, exists := s.store.Current().Modules[moduleID].Accounts[id]
	if !exists {
		return fail(errcode.New(errcode.SettingsUnknownAccount, "module", moduleID, "id", id))
	}
	a, err := s.readAccount(ctx, man, id, acc.Kind, config, true)
	if err != nil {
		return err
	}
	if err := s.checkAccount(ctx, moduleID, id, acc.Kind, a); err != nil {
		return err
	}
	if err := s.connected(ctx, man, id, acc.Kind, a, &acc); err != nil {
		return err
	}
	if err := s.saveAccount(ctx, moduleID, id, ports.AccountConfig{Kind: acc.Kind, Stamp: acc.Stamp}, a); err != nil {
		return err
	}
	s.connections.drop(moduleID, id)
	return nil
}

// DeleteAccount removes an account: its secrets, of every kind, from the
// keychain first, then the account from config.yaml. A keychain that
// refuses keeps the account; an absent account is already removed.
func (s *SettingsService) DeleteAccount(ctx context.Context, moduleID, id string) error {
	man, err := s.manifest(moduleID)
	if err != nil {
		return err
	}
	settings := s.store.Current()
	m := settings.Modules[moduleID]
	if _, exists := m.Accounts[id]; !exists {
		return nil
	}
	for _, kind := range slices.Sorted(maps.Keys(man.AccountKinds)) {
		for _, p := range module.AccountSecrets(man, kind) {
			if s.secrets == nil {
				return fail(errcode.New(errcode.SettingsKeychainUnavailable))
			}
			if err := s.secrets.Delete(ctx, module.AccountSecretRef(moduleID, id, field(p))); err != nil {
				return fail(errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
			}
		}
	}
	delete(m.Accounts, id)
	settings.Modules[moduleID] = m
	return s.save(settings)
}

// TestAccount tests an account as typed, before it is saved: the reading
// and the sending side, each with its result. Nothing is stored; an empty
// secret uses the stored one of an existing account.
func (s *SettingsService) TestAccount(ctx context.Context, moduleID, id, kind string, config json.RawMessage) (AccountTestView, error) {
	man, err := s.manifest(moduleID)
	if err != nil {
		return AccountTestView{}, err
	}
	tester := s.tester(moduleID)
	if tester == nil {
		return AccountTestView{}, fail(errcode.New(errcode.SettingsAccountTestUnsupported, "module", moduleID))
	}
	if err := checkAccountID(id); err != nil {
		return AccountTestView{}, err
	}
	if _, ok := man.AccountKinds[kind]; !ok {
		return AccountTestView{}, fail(errcode.New(errcode.SettingsUnknownAccountKind, "kind", kind))
	}
	_, exists := s.store.Current().Modules[moduleID].Accounts[id]
	a, err := s.readAccount(ctx, man, id, kind, config, exists)
	if err != nil {
		return AccountTestView{}, err
	}
	// The secrets of a sign-in not saved yet are tested as typed.
	if p, ok := s.connections.get(moduleID, id, kind); ok {
		for _, ident := range p.identities {
			for ref, v := range ident.secrets {
				if _, typed := a.secrets[ref]; !typed {
					a.secrets[ref] = v
				}
			}
		}
	}
	if fields := a.missingSecrets(); fields != nil {
		return AccountTestView{}, fail(errcode.New(errcode.SettingsInvalidConfig).WithFields(fields))
	}
	cfg, err := a.clean()
	if err != nil {
		return AccountTestView{}, err
	}
	checks, err := tester.TestAccount(ctx, id, kind, cfg, overlay{own: a.secrets, refs: a.fields, base: s.secrets})
	if err != nil {
		return AccountTestView{}, fail(err)
	}
	out := AccountTestView{Checks: make([]AccountCheckView, 0, len(checks))}
	for _, c := range checks {
		v := AccountCheckView{Side: c.Side, OK: c.Err == nil}
		if c.Err != nil {
			v.Error = payload(c.Err)
		}
		out.Checks = append(out.Checks, v)
	}
	return out, nil
}

var errSecretAbsent = fmt.Errorf("settings: no secret for this account: %w", ports.ErrSecretNotFound)

// overlay is the keychain as the connection test sees it: the account's
// secrets as typed (or stored), the rest delegated. It never writes.
type overlay struct {
	own  map[ports.SecretRef]string
	refs map[string]ports.SecretRef
	base SecretStore
}

func (o overlay) Get(ctx context.Context, ref ports.SecretRef) (string, error) {
	if v, ok := o.own[ref]; ok {
		return v, nil
	}
	if slices.Contains(slices.Collect(maps.Values(o.refs)), ref) || o.base == nil {
		return "", fmt.Errorf("%w: %s", errSecretAbsent, ref)
	}
	v, err := o.base.Get(ctx, ref)
	if err != nil {
		return "", fmt.Errorf("settings: %w", err)
	}
	return v, nil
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
	for _, f := range fields {
		if f.Keyword != "required" {
			out = append(out, f)
			continue
		}
		missing := slices.DeleteFunc(strings.Split(f.Params["missingProperty"], ", "), func(p string) bool {
			return slices.Contains(allowed, p)
		})
		if len(missing) == 0 {
			continue
		}
		f.Params = maps.Clone(f.Params)
		f.Params["missingProperty"] = strings.Join(missing, ", ")
		out = append(out, f)
	}
	return out
}
