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

func (c *connections) put(moduleID, id, kind string, ids []pendingIdentity) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweep()
	for k := range c.pending {
		if k.module == moduleID && k.id == id {
			delete(c.pending, k)
		}
	}
	c.pending[connectionKey{moduleID, id, kind}] = pendingConnection{identities: ids, expires: c.now().Add(ConnectionTTL)}
}

func (c *connections) get(moduleID, id, kind string) (pendingConnection, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweep()
	p, ok := c.pending[connectionKey{moduleID, id, kind}]
	return p, ok
}

// sweep drops every expired sign-in, so that its secrets do not outlive
// ConnectionTTL in memory even when its form is never closed. c.mu is held.
func (c *connections) sweep() {
	now := c.now()
	for k, p := range c.pending {
		if !now.Before(p.expires) {
			delete(c.pending, k)
		}
	}
}

func (c *connections) drop(moduleID, id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.pending {
		if k.module == moduleID && k.id == id {
			delete(c.pending, k)
		}
	}
}

func (s *SettingsService) connector(moduleID string) module.AccountConnector {
	c, ok := s.modules.(ConnectorCatalog)
	if !ok {
		return nil
	}
	return c.Connector(moduleID)
}

// ConnectAccount signs an account in as typed in its form, before it is
// saved (ADR 0028): the module's connector reaches the provider, and the
// identities it reports are kept in memory until Save. Nothing is written.
// Closing the form cancels ctx, hence the sign-in.
func (s *SettingsService) ConnectAccount(ctx context.Context, moduleID, id, kind string, config json.RawMessage) (ConnectView, error) {
	if err := s.closed(); err != nil {
		return ConnectView{}, err
	}
	man, err := s.manifest(moduleID)
	if err != nil {
		return ConnectView{}, err
	}
	if err := checkAccountID(id); err != nil {
		return ConnectView{}, err
	}
	if _, ok := man.AccountKinds[kind]; !ok {
		return ConnectView{}, fail(errcode.New(errcode.SettingsUnknownAccountKind, "kind", kind))
	}
	filled := module.AccountConnectFields(man, kind)
	connector := s.connector(moduleID)
	if filled == nil || connector == nil {
		return ConnectView{}, fail(fmt.Errorf("settings: the kind %s of %s has no connect step", kind, moduleID))
	}
	_, exists := s.store.Current().Modules[moduleID].Accounts[id]
	a, err := s.readAccount(ctx, man, id, kind, config, exists, filled...)
	if err != nil {
		return ConnectView{}, err
	}
	cfg, err := a.clean()
	if err != nil {
		return ConnectView{}, err
	}
	found, err := connector.ConnectAccount(ctx, id, kind, cfg, overlay{own: a.secrets, refs: a.fields, base: s.secrets})
	if err != nil {
		return ConnectView{}, fail(err)
	}
	secretFields := module.AccountSecrets(man, kind)
	view := ConnectView{Identities: make([]IdentityView, 0, len(found))}
	pending := make([]pendingIdentity, 0, len(found))
	for _, ident := range found {
		final, patch, err := patched(cfg, ident.Config)
		if err != nil {
			return ConnectView{}, fail(err)
		}
		p := pendingIdentity{config: final, secrets: map[ports.SecretRef]string{}}
		for name, v := range ident.Secrets {
			if slices.Contains(secretFields, "/"+name) {
				p.secrets[module.AccountSecretRef(moduleID, id, name)] = v
			}
		}
		pending = append(pending, p)
		view.Identities = append(view.Identities, IdentityView{Address: ident.Address, Config: patch})
	}
	s.connections.put(moduleID, id, kind, pending)
	return view, nil
}

// DiscardConnection drops the sign-ins of an account not saved yet: the
// form was closed, or its client changed.
func (s *SettingsService) DiscardConnection(moduleID, id string) error {
	if err := s.closed(); err != nil {
		return err
	}
	s.connections.drop(moduleID, id)
	return nil
}

// connected checks that an account of a connectable kind is saved from a
// sign-in of its own: its configuration, secrets removed, is the one of an
// identity of the pending sign-in, whose secrets are then saved as typed.
// Without one, an existing account is saved only unchanged, with the
// secrets its sign-in stored. Anything else is settings.sign_in_required.
func (s *SettingsService) connected(ctx context.Context, man module.Manifest, id, kind string, a typedAccount, stored *ports.AccountConfig) error {
	filled := module.AccountConnectFields(man, kind)
	if filled == nil {
		return nil
	}
	cfg, err := a.clean()
	if err != nil {
		return err
	}
	saved, err := canonical(cfg)
	if err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalidConfig, err))
	}
	if p, ok := s.connections.get(man.ID, id, kind); ok {
		for _, ident := range p.identities {
			if ident.config == saved {
				maps.Copy(a.typed, ident.secrets)
				return nil
			}
		}
	}
	if stored != nil && s.signedIn(ctx, man, id, kind, stored.Config, saved, filled) {
		return nil
	}
	return fail(errcode.New(errcode.SettingsSignInRequired, "id", id))
}

// signedIn tells whether a stored account is unchanged and holds the
// secrets its sign-in filled in.
func (s *SettingsService) signedIn(ctx context.Context, man module.Manifest, id, kind string, config json.RawMessage, saved string, filled []string) bool {
	before, err := canonical(withoutSecrets(config, module.AccountSecrets(man, kind)))
	if err != nil || before != saved {
		return false
	}
	for _, p := range module.AccountSecrets(man, kind) {
		if !slices.Contains(filled, field(p)) {
			continue
		}
		if _, ok := s.storedSecret(ctx, module.AccountSecretRef(man.ID, id, field(p))); !ok {
			return false
		}
	}
	return true
}

// patched applies an identity's fields to the configuration: the final
// configuration, canonical, and the patch as the interface reads it.
func patched(cfg json.RawMessage, fields map[string]json.RawMessage) (string, map[string]any, error) {
	values := map[string]any{}
	if len(bytes.TrimSpace(cfg)) > 0 {
		if err := json.Unmarshal(cfg, &values); err != nil {
			return "", nil, fmt.Errorf("settings: connection: %w", err)
		}
	}
	patch := make(map[string]any, len(fields))
	for k, raw := range fields {
		if strings.HasPrefix(k, "/") || k == "" {
			continue
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return "", nil, fmt.Errorf("settings: connection field %s: %w", k, err)
		}
		values[k], patch[k] = v, v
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
func canonical(cfg json.RawMessage) (string, error) {
	var v any = map[string]any{}
	if len(bytes.TrimSpace(cfg)) > 0 {
		if err := json.Unmarshal(cfg, &v); err != nil {
			return "", fmt.Errorf("settings: %w", err)
		}
	}
	out, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("settings: %w", err)
	}
	return string(out), nil
}
