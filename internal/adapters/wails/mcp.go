package wails

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/easycraft/kleia/internal/adapters/mcpcatalog"
	"github.com/easycraft/kleia/internal/adapters/mcpclient"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// MCPChangedEvent tells the frontend that the status of an MCP server
// changed (started, crashed, tools listed…): the MCP settings reload.
const MCPChangedEvent = "mcp:changed"

// MCPManager runs the MCP servers (mcpclient.Manager).
type MCPManager interface {
	Servers() []mcpclient.Status
	Apply(servers []ports.MCPServerConfig)
	SignIn(ctx context.Context, id string) error
	CancelSignIn(id string)
	SignOut(ctx context.Context, id string) error
}

// MCPVariableView is an environment variable or a header of a server. A
// secret one never carries its value back: Stored tells whether the
// keychain holds one.
type MCPVariableView struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Secret bool   `json:"secret"`
	Stored bool   `json:"stored,omitempty"`
}

// MCPToolView is a tool of a server: registered, or skipped with its error.
type MCPToolView struct {
	Server      string        `json:"server"` // name on the server
	Name        string        `json:"name"`   // name offered to the assistant
	Description string        `json:"description,omitempty"`
	Error       *ErrorPayload `json:"error,omitempty"`
}

// MCPServerDraft is a server the user adds.
type MCPServerDraft struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Transport string            `json:"transport"` // stdio or http
	Command   string            `json:"command"`
	Args      []string          `json:"args"`
	Env       []MCPVariableView `json:"env"`
	URL       string            `json:"url"`
	Headers   []MCPVariableView `json:"headers"`
	// Auth: "" (headers) or "oauth": the server signs in (ADR 0044).
	Auth string `json:"auth"`
	// OAuthClientID: the user's own client; empty, Kleia registers itself.
	OAuthClientID string `json:"oauthClientId"`
	// OAuthClientSecret: the secret of the user's own client, written to
	// the keychain; never sent back.
	OAuthClientSecret string `json:"oauthClientSecret"`
	Enabled           bool   `json:"enabled"`
}

// MCPServerView is a server of the settings, with its status.
type MCPServerView struct {
	MCPServerDraft
	// Remote: data leaves the machine (the interface warns).
	Remote bool `json:"remote"`
	// State: disabled, starting, running, failed or crashed.
	State string        `json:"state"`
	Error *ErrorPayload `json:"error,omitempty"`
	Tools []MCPToolView `json:"tools"`
	// SignedIn: an OAuth server has a session in the keychain.
	SignedIn bool `json:"signedIn"`
	// OAuthClientSecretStored: the keychain holds the secret of the
	// user's own client.
	OAuthClientSecretStored bool `json:"oauthClientSecretStored,omitempty"`
}

// MCPService is the MCP servers section of the settings. A change is saved
// to the settings and applied at once to the affected server only.
type MCPService struct {
	store    SettingsStore
	secrets  SecretStore
	manager  MCPManager
	lookPath func(string) (string, error)
	kleia    mcpclient.KleiaClients
}

// MCPOption configures the MCP service.
type MCPOption func(*MCPService)

// WithLookPath replaces exec.LookPath, which tells whether the runtime of a
// preset (npx, uvx) is on the PATH Kleia starts its servers with.
func WithLookPath(lookPath func(string) (string, error)) MCPOption {
	return func(s *MCPService) { s.lookPath = lookPath }
}

// WithKleiaClients gives Kleia's own OAuth clients linked into the build
// (ADR 0049): a preset that needs one is offered only when it is there.
func WithKleiaClients(clients mcpclient.KleiaClients) MCPOption {
	return func(s *MCPService) { s.kleia = clients }
}

// NewMCPService creates the service.
func NewMCPService(store SettingsStore, secrets SecretStore, manager MCPManager, opts ...MCPOption) *MCPService {
	s := &MCPService{store: store, secrets: secrets, manager: manager, lookPath: exec.LookPath}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// List returns the servers of the settings with their status and tools.
func (s *MCPService) List(ctx context.Context) []MCPServerView {
	status := map[string]mcpclient.Status{}
	for _, st := range s.manager.Servers() {
		status[st.Config.ID] = st
	}
	servers := s.store.Current().MCPServers
	out := make([]MCPServerView, 0, len(servers))
	for _, c := range servers {
		v := MCPServerView{
			MCPServerDraft: MCPServerDraft{
				ID: c.ID, Name: c.Name, Transport: c.Transport, Command: c.Command, Args: append([]string{}, c.Args...),
				Env: s.variables(ctx, c.ID, ports.MCPEnvKind, c.Env), URL: c.URL,
				Headers: s.variables(ctx, c.ID, ports.MCPHeaderKind, c.Headers), Auth: c.Auth,
				OAuthClientID: c.OAuthClientID, Enabled: c.Enabled,
			},
			Remote: c.Remote(), State: string(mcpclient.StateDisabled), Tools: []MCPToolView{},
		}
		if c.OAuth() && s.secrets != nil {
			v.SignedIn = mcpclient.SignedIn(ctx, s.secrets, c.ID)
			secret, err := s.secrets.Get(ctx, ports.MCPOAuthRef(c.ID, ports.MCPOAuthClientSecret))
			v.OAuthClientSecretStored = err == nil && secret != ""
		}
		if st, ok := status[c.ID]; ok {
			v.State = string(st.State)
			if st.Error != nil {
				v.Error = payload(st.Error)
			}
			for _, t := range st.Tools {
				tool := MCPToolView{Server: t.Server, Name: t.Name, Description: t.Description}
				if t.Error != nil {
					tool.Error = payload(t.Error)
				}
				v.Tools = append(v.Tools, tool)
			}
		}
		out = append(out, v)
	}
	return out
}

func (s *MCPService) variables(ctx context.Context, id, kind string, vars []ports.MCPVariable) []MCPVariableView {
	out := make([]MCPVariableView, 0, len(vars))
	for _, v := range vars {
		view := MCPVariableView{Name: v.Name, Value: v.Value, Secret: v.Secret}
		if v.Secret {
			view.Value = ""
			if s.secrets != nil {
				val, err := s.secrets.Get(ctx, ports.MCPSecretRef(id, kind, v.Name))
				view.Stored = err == nil && val != ""
			}
		}
		out = append(out, view)
	}
	return out
}

// Add adds a server. Secret values go to the keychain under
// mcp/<id>/<env|header>/<name>, and the secret of the user's own OAuth
// client under mcp/<id>/oauth/clientsecret, never to the settings file. An
// OAuth server is added signed out: SignIn follows. Refusals:
// mcp.invalid_server (field), mcp.duplicate_server, mcp.missing_secret,
// settings.keychain_unavailable.
func (s *MCPService) Add(ctx context.Context, d MCPServerDraft) error {
	cfg := ports.MCPServerConfig{
		ID: strings.TrimSpace(d.ID), Name: strings.TrimSpace(d.Name), Transport: d.Transport,
		Command: strings.TrimSpace(d.Command), Args: d.Args, URL: strings.TrimSpace(d.URL), Enabled: d.Enabled,
		Auth: d.Auth, OAuthClientID: strings.TrimSpace(d.OAuthClientID),
	}
	secrets := map[ports.SecretRef]string{}
	if secret := strings.TrimSpace(d.OAuthClientSecret); secret != "" {
		if cfg.Auth != ports.MCPAuthOAuth || cfg.OAuthClientID == "" {
			return fail(errcode.New(errcode.MCPInvalidServer, "field", "auth"))
		}
		secrets[ports.MCPOAuthRef(cfg.ID, ports.MCPOAuthClientSecret)] = secret
	}
	var err error
	if cfg.Env, err = draftVariables(cfg.ID, ports.MCPEnvKind, d.Env, secrets); err != nil {
		return fail(err)
	}
	if cfg.Headers, err = draftVariables(cfg.ID, ports.MCPHeaderKind, d.Headers, secrets); err != nil {
		return fail(err)
	}
	if field := cfg.Invalid(); field != "" {
		return fail(errcode.New(errcode.MCPInvalidServer, "field", field))
	}
	settings := s.store.Current()
	if slices.ContainsFunc(settings.MCPServers, func(c ports.MCPServerConfig) bool { return c.ID == cfg.ID }) {
		return fail(errcode.New(errcode.MCPDuplicateServer, "id", cfg.ID))
	}
	for ref, value := range secrets {
		if s.secrets == nil {
			return fail(errcode.New(errcode.SettingsKeychainUnavailable))
		}
		if err := s.secrets.Set(ctx, ref, value); err != nil {
			return fail(errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
		}
	}
	settings.MCPServers = append(settings.MCPServers, cfg)
	return s.save(settings)
}

// draftVariables keeps the plain values and moves the secret ones out.
func draftVariables(id, kind string, in []MCPVariableView, secrets map[ports.SecretRef]string) ([]ports.MCPVariable, error) {
	var out []ports.MCPVariable
	for _, v := range in {
		name := strings.TrimSpace(v.Name)
		if name == "" && v.Value == "" {
			continue // an empty row of the form
		}
		if !v.Secret {
			out = append(out, ports.MCPVariable{Name: name, Value: v.Value})
			continue
		}
		if v.Value == "" {
			return nil, fmt.Errorf("mcp: %w", errcode.New(errcode.MCPMissingSecret, "name", name))
		}
		secrets[ports.MCPSecretRef(id, kind, name)] = v.Value
		out = append(out, ports.MCPVariable{Name: name, Secret: true})
	}
	return out, nil
}

// SetEnabled enables or disables a server.
func (s *MCPService) SetEnabled(id string, enabled bool) error {
	settings := s.store.Current()
	i := slices.IndexFunc(settings.MCPServers, func(c ports.MCPServerConfig) bool { return c.ID == id })
	if i < 0 {
		return fail(errcode.New(errcode.MCPUnknownServer, "id", id))
	}
	settings.MCPServers[i].Enabled = enabled
	return s.save(settings)
}

// Remove removes a server and its secrets from the keychain.
func (s *MCPService) Remove(ctx context.Context, id string) error {
	settings := s.store.Current()
	i := slices.IndexFunc(settings.MCPServers, func(c ports.MCPServerConfig) bool { return c.ID == id })
	if i < 0 {
		return fail(errcode.New(errcode.MCPUnknownServer, "id", id))
	}
	removed := settings.MCPServers[i]
	settings.MCPServers = slices.Delete(settings.MCPServers, i, i+1)
	if err := s.save(settings); err != nil {
		return err
	}
	if s.secrets != nil {
		for kind, vars := range map[string][]ports.MCPVariable{ports.MCPEnvKind: removed.Env, ports.MCPHeaderKind: removed.Headers} {
			for _, v := range vars {
				if v.Secret {
					// A secret left behind is never written anywhere; a
					// keychain that refuses the deletion does not undo it.
					_ = s.secrets.Delete(ctx, ports.MCPSecretRef(id, kind, v.Name))
				}
			}
		}
		if removed.OAuth() {
			for _, name := range []string{ports.MCPOAuthToken, ports.MCPOAuthClient, ports.MCPOAuthClientSecret} {
				_ = s.secrets.Delete(ctx, ports.MCPOAuthRef(id, name))
			}
		}
	}
	return nil
}

// SignIn signs an OAuth server in (ADR 0044): the consent page opens in
// the system browser; the call returns once the session is in the
// keychain and the server restarted with it. Refusals: mcp.unknown_server,
// mcp.invalid_server (not an OAuth server), mcp.sign_in_denied,
// mcp.sign_in_timeout, mcp.sign_in_cancelled, mcp.oauth_unsupported,
// mcp.sign_in_failed.
func (s *MCPService) SignIn(ctx context.Context, id string) error {
	if !slices.ContainsFunc(s.store.Current().MCPServers, func(c ports.MCPServerConfig) bool { return c.ID == id }) {
		return fail(errcode.New(errcode.MCPUnknownServer, "id", id))
	}
	if err := s.manager.SignIn(ctx, id); err != nil {
		return fail(err)
	}
	return nil
}

// OAuthRedirect is the redirect URI the user registers for an OAuth client
// of their own (ADR 0044).
func (s *MCPService) OAuthRedirect() string {
	return "http://127.0.0.1:" + strconv.Itoa(mcpclient.OwnClientPort)
}

// CancelSignIn cancels the sign-in in progress for a server.
func (s *MCPService) CancelSignIn(id string) { s.manager.CancelSignIn(id) }

// SignOut removes the OAuth session of a server; it then waits for a
// sign-in. Refusals: mcp.unknown_server, settings.keychain_unavailable.
func (s *MCPService) SignOut(ctx context.Context, id string) error {
	if !slices.ContainsFunc(s.store.Current().MCPServers, func(c ports.MCPServerConfig) bool { return c.ID == id }) {
		return fail(errcode.New(errcode.MCPUnknownServer, "id", id))
	}
	if err := s.manager.SignOut(ctx, id); err != nil {
		return fail(errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
	}
	return nil
}

func (s *MCPService) save(settings ports.Settings) error {
	if err := s.store.Save(settings); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	s.manager.Apply(settings.MCPServers)
	return nil
}

// MCPPresetInputView is a value the user types to add a preset.
type MCPPresetInputView struct {
	Kind   string `json:"kind"` // env, header, url or oauth_client
	Name   string `json:"name"`
	Secret bool   `json:"secret"`
}

// MCPPresetView is a server of the catalog (ADR 0043). Its description and
// the labels of its inputs are locale keys of its id.
type MCPPresetView struct {
	ID string `json:"id"`
	// Runtime: the program a local server needs on the PATH (npx, uvx).
	Runtime string `json:"runtime,omitempty"`
	// RuntimeMissing: the runtime is not on the PATH Kleia sees; the
	// server would fail to start.
	RuntimeMissing bool `json:"runtimeMissing"`
	// Added: a server of the settings already has this id.
	Added  bool                 `json:"added"`
	Inputs []MCPPresetInputView `json:"inputs"`
	// Draft is the server the preset adds, its inputs empty: the custom
	// form starts from it.
	Draft MCPServerDraft `json:"draft"`
	// Remote: data leaves the machine (the interface warns).
	Remote bool `json:"remote"`
	// OAuth: the server signs in with OAuth once added (ADR 0044).
	OAuth bool `json:"oauth"`
	// NeedsClient: the server lets no client register itself; the user
	// types the ID and secret of their own app, registered with Redirect.
	NeedsClient bool   `json:"needsClient"`
	Redirect    string `json:"redirect,omitempty"`
}

// Presets returns the catalog of MCP servers.
func (s *MCPService) Presets() []MCPPresetView {
	added := map[string]bool{}
	for _, c := range s.store.Current().MCPServers {
		added[c.ID] = true
	}
	all := mcpcatalog.All()
	out := make([]MCPPresetView, 0, len(all))
	for _, p := range all {
		if !s.offered(p) {
			continue
		}
		v := MCPPresetView{
			ID: p.ID(), Runtime: p.Runtime, Added: added[p.ID()], Inputs: []MCPPresetInputView{},
			Draft: presetDraft(p, nil), Remote: p.Server.Remote(), OAuth: p.OAuth(),
		}
		if p.Runtime != "" {
			_, err := s.lookPath(p.Runtime)
			v.RuntimeMissing = err != nil
		}
		for _, in := range p.Inputs {
			v.Inputs = append(v.Inputs, MCPPresetInputView{Kind: in.Kind, Name: in.Name, Secret: in.Secret})
			if in.Kind == mcpcatalog.InputOAuthClient {
				v.NeedsClient, v.Redirect = true, s.OAuthRedirect()
			}
		}
		out = append(out, v)
	}
	return out
}

// AddPreset adds a server of the catalog with the values the user typed,
// by input name; a prefix ("Bearer ") is added when the value lacks it.
// The server then goes through Add: same validation, same keychain. An
// OAuth preset is added signed out: SignIn follows.
// Refusals: mcp.unknown_preset, and those of Add.
func (s *MCPService) AddPreset(ctx context.Context, id string, values map[string]string) error {
	p, ok := mcpcatalog.Find(id)
	if !ok || !s.offered(p) {
		return fail(errcode.New(errcode.MCPUnknownPreset, "id", id))
	}
	return s.Add(ctx, presetDraft(p, values))
}

// offered tells whether the build offers a preset: one that signs in with
// Kleia's own client needs it linked in, as Gmail does (ADR 0042).
func (s *MCPService) offered(p mcpcatalog.Preset) bool {
	if !p.KleiaClient {
		return true
	}
	_, ok := s.kleia.For(p.Server.URL)
	return ok
}

func presetDraft(p mcpcatalog.Preset, values map[string]string) MCPServerDraft {
	c := p.Server
	d := MCPServerDraft{
		ID: c.ID, Name: c.Name, Transport: c.Transport, Command: c.Command, Args: append([]string{}, c.Args...),
		Env: []MCPVariableView{}, URL: c.URL, Headers: []MCPVariableView{}, Auth: c.Auth, Enabled: true,
	}
	for _, in := range p.Inputs {
		value := strings.TrimSpace(values[in.Name])
		if in.Kind == mcpcatalog.InputOAuthClient {
			if in.Name == mcpcatalog.ClientID {
				d.OAuthClientID = value
			} else {
				d.OAuthClientSecret = value
			}
			continue
		}
		if in.Kind == mcpcatalog.InputURL {
			d.URL = instanceURL(value, in.Suffix)
			continue
		}
		if value != "" && !strings.HasPrefix(strings.ToLower(value), strings.ToLower(in.Prefix)) {
			value = in.Prefix + value
		}
		v := MCPVariableView{Name: in.Name, Value: value, Secret: in.Secret}
		if in.Kind == ports.MCPHeaderKind {
			d.Headers = append(d.Headers, v)
		} else {
			d.Env = append(d.Env, v)
		}
	}
	return d
}

// instanceURL is the endpoint of a server at the address the user typed:
// the address of the instance, or the full endpoint pasted from it.
func instanceURL(address, suffix string) string {
	address = strings.TrimRight(address, "/")
	if address == "" || strings.HasSuffix(address, suffix) {
		return address
	}
	return address + suffix
}
