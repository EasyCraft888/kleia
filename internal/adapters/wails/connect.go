package wails

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// ConnectionTTL is how long a sign-in not saved yet is kept (ADR 0028).
const ConnectionTTL = 10 * time.Minute

// ConnectView is what a sign-in returns to the account form: the
// identities the provider reports, with the fields they fill in. Their
// secrets never reach the interface.
type ConnectView struct {
	Identities []IdentityView `json:"identities"`
}

// IdentityView is one identity of a sign-in.
type IdentityView struct {
	Address string         `json:"address"`
	Config  map[string]any `json:"config"`
}

// connections are the sign-ins not saved yet, by module, account and kind:
// in memory only, replaced by a new sign-in, dropped on Save, on
// DiscardConnection and after ConnectionTTL.
type connections struct {
	mu      sync.Mutex
	now     func() time.Time
	pending map[connectionKey]pendingConnection
}

type connectionKey struct{ module, id, kind string }

type pendingConnection struct {
	identities []pendingIdentity
	expires    time.Time
}

// pendingIdentity is an identity as it is saved: its final configuration,
// secrets removed, canonical, and its secrets by keychain reference.
type pendingIdentity struct {
	config  string
	secrets map[ports.SecretRef]string
}

func newConnections(now func() time.Time) *connections {
	return &connections{now: now, pending: map[connectionKey]pendingConnection{}}
}

func (connections *connections) put(moduleID, id, kind string, ids []pendingIdentity) {
	connections.mu.Lock()
	defer connections.mu.Unlock()
	connections.sweep()
	for key := range connections.pending {
		if key.module == moduleID && key.id == id {
			delete(connections.pending, key)
		}
	}
	connections.pending[connectionKey{moduleID, id, kind}] = pendingConnection{identities: ids, expires: connections.now().Add(ConnectionTTL)}
}

func (connections *connections) get(moduleID, id, kind string) (pendingConnection, bool) {
	connections.mu.Lock()
	defer connections.mu.Unlock()
	connections.sweep()
	pending, ok := connections.pending[connectionKey{moduleID, id, kind}]
	return pending, ok
}

// sweep drops every expired sign-in, so that its secrets do not outlive
// ConnectionTTL in memory even when its form is never closed. connections.mu is held.
func (connections *connections) sweep() {
	now := connections.now()
	for key, pending := range connections.pending {
		if !now.Before(pending.expires) {
			delete(connections.pending, key)
		}
	}
}

func (connections *connections) drop(moduleID, id string) {
	connections.mu.Lock()
	defer connections.mu.Unlock()
	for key := range connections.pending {
		if key.module == moduleID && key.id == id {
			delete(connections.pending, key)
		}
	}
}

func (service *SettingsService) connector(moduleID string) module.AccountConnector {
	catalog, ok := service.modules.(ConnectorCatalog)
	if !ok {
		return nil
	}
	return catalog.Connector(moduleID)
}

// ConnectAccount signs an account in as typed in its form, before it is
// saved (ADR 0028): the module's connector reaches the provider, and the
// identities it reports are kept in memory until Save. Nothing is written.
// Closing the form cancels ctx, hence the sign-in.
func (service *SettingsService) ConnectAccount(ctx context.Context, moduleID, id, kind string, config json.RawMessage) (ConnectView, error) {
	manifest, err := service.manifest(moduleID)
	if err != nil {
		return ConnectView{}, err
	}
	if err := checkAccountID(id); err != nil {
		return ConnectView{}, err
	}
	if _, ok := manifest.AccountKinds[kind]; !ok {
		return ConnectView{}, fail(errcode.New(errcode.SettingsUnknownAccountKind, "kind", kind))
	}
	filled := module.AccountConnectFields(manifest, kind)
	connector := service.connector(moduleID)
	if filled == nil || connector == nil {
		return ConnectView{}, fail(fmt.Errorf("settings: the kind %s of %s has no connect step", kind, moduleID))
	}
	_, exists := service.store.Current().Modules[moduleID].Accounts[id]
	account, err := service.readAccount(ctx, manifest, id, kind, config, exists, filled...)
	if err != nil {
		return ConnectView{}, err
	}
	cleaned, err := account.clean()
	if err != nil {
		return ConnectView{}, err
	}
	found, err := connector.ConnectAccount(ctx, id, kind, cleaned, overlay{own: account.secrets, references: account.fields, base: service.secrets})
	if err != nil {
		return ConnectView{}, fail(err)
	}
	secretFields := module.AccountSecrets(manifest, kind)
	view := ConnectView{Identities: make([]IdentityView, 0, len(found))}
	pending := make([]pendingIdentity, 0, len(found))
	for _, identity := range found {
		final, patch, err := patched(cleaned, identity.Config)
		if err != nil {
			return ConnectView{}, fail(err)
		}
		entry := pendingIdentity{config: final, secrets: map[ports.SecretRef]string{}}
		for name, value := range identity.Secrets {
			if slices.Contains(secretFields, "/"+name) {
				entry.secrets[module.AccountSecretRef(moduleID, id, name)] = value
			}
		}
		pending = append(pending, entry)
		view.Identities = append(view.Identities, IdentityView{Address: identity.Address, Config: patch})
	}
	service.connections.put(moduleID, id, kind, pending)
	return view, nil
}

// DiscardConnection drops the sign-ins of an account not saved yet: the
// form was closed, or its client changed.
func (service *SettingsService) DiscardConnection(moduleID, id string) {
	service.connections.drop(moduleID, id)
}

// connected checks that an account of a connectable kind is saved from a
// sign-in of its own: its configuration, secrets removed, is the one of an
// identity of the pending sign-in, whose secrets are then saved as typed.
// Without one, an existing account is saved only unchanged, with the
// secrets its sign-in stored. Anything else is settings.sign_in_required.
func (service *SettingsService) connected(ctx context.Context, manifest module.Manifest, id, kind string, account typedAccount, stored *ports.AccountConfig) error {
	filled := module.AccountConnectFields(manifest, kind)
	if filled == nil {
		return nil
	}
	config, err := account.clean()
	if err != nil {
		return err
	}
	saved, err := canonical(config)
	if err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalidConfig, err))
	}
	if pending, ok := service.connections.get(manifest.ID, id, kind); ok {
		for _, identity := range pending.identities {
			if identity.config == saved {
				maps.Copy(account.typed, identity.secrets)
				return nil
			}
		}
	}
	if stored != nil && service.signedIn(ctx, manifest, id, kind, stored.Config, saved, filled) {
		return nil
	}
	return fail(errcode.New(errcode.SettingsSignInRequired, "id", id))
}

// signedIn tells whether a stored account is unchanged and holds the
// secrets its sign-in filled in.
func (service *SettingsService) signedIn(ctx context.Context, manifest module.Manifest, id, kind string, config json.RawMessage, saved string, filled []string) bool {
	before, err := canonical(withoutSecrets(config, module.AccountSecrets(manifest, kind)))
	if err != nil || before != saved {
		return false
	}
	for _, value := range module.AccountSecrets(manifest, kind) {
		if !slices.Contains(filled, field(value)) {
			continue
		}
		if _, ok := service.storedSecret(ctx, module.AccountSecretRef(manifest.ID, id, field(value))); !ok {
			return false
		}
	}
	return true
}

// patched applies an identity's fields to the configuration: the final
// configuration, canonical, and the patch as the interface reads it.
func patched(config json.RawMessage, fields map[string]json.RawMessage) (string, map[string]any, error) {
	values := map[string]any{}
	if len(bytes.TrimSpace(config)) > 0 {
		if err := json.Unmarshal(config, &values); err != nil {
			return "", nil, fmt.Errorf("settings: connection: %w", err)
		}
	}
	patch := make(map[string]any, len(fields))
	for key, raw := range fields {
		if strings.HasPrefix(key, "/") || key == "" {
			continue
		}
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			return "", nil, fmt.Errorf("settings: connection field %s: %w", key, err)
		}
		values[key], patch[key] = value, value
	}
	out, err := json.Marshal(values)
	if err != nil {
		return "", nil, fmt.Errorf("settings: connection: %w", err)
	}
	final, err := canonical(out)
	return final, patch, err
}

// canonical is a configuration as compact JSON with sorted keys, so that two
// configurations equal in value compare equal.
func canonical(config json.RawMessage) (string, error) {
	var value any = map[string]any{}
	if len(bytes.TrimSpace(config)) > 0 {
		if err := json.Unmarshal(config, &value); err != nil {
			return "", fmt.Errorf("settings: %w", err)
		}
	}
	out, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("settings: %w", err)
	}
	return string(out), nil
}
