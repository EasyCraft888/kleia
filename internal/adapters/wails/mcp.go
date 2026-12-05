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
	return func(service *MCPService) { service.lookPath = lookPath }
}

// WithKleiaClients gives Kleia's own OAuth clients linked into the build
// (ADR 0049): a preset that needs one is offered only when it is there.
func WithKleiaClients(clients mcpclient.KleiaClients) MCPOption {
	return func(service *MCPService) { service.kleia = clients }
}

// NewMCPService creates the service.
func NewMCPService(store SettingsStore, secrets SecretStore, manager MCPManager, options ...MCPOption) *MCPService {
	service := &MCPService{store: store, secrets: secrets, manager: manager, lookPath: exec.LookPath}
	for _, option := range options {
		option(service)
	}
	return service
}

// List returns the servers of the settings with their status and tools.
func (service *MCPService) List(ctx context.Context) []MCPServerView {
	status := map[string]mcpclient.Status{}
	for _, serverStatus := range service.manager.Servers() {
		status[serverStatus.Config.ID] = serverStatus
	}
	servers := service.store.Current().MCPServers
	out := make([]MCPServerView, 0, len(servers))
	for _, server := range servers {
		view := MCPServerView{
			MCPServerDraft: MCPServerDraft{
				ID: server.ID, Name: server.Name, Transport: server.Transport, Command: server.Command, Args: append([]string{}, server.Args...),
				Env: service.variables(ctx, server.ID, ports.MCPEnvKind, server.Env), URL: server.URL,
				Headers: service.variables(ctx, server.ID, ports.MCPHeaderKind, server.Headers), Auth: server.Auth,
				OAuthClientID: server.OAuthClientID, Enabled: server.Enabled,
			},
			Remote: server.Remote(), State: string(mcpclient.StateDisabled), Tools: []MCPToolView{},
		}
		if server.OAuth() && service.secrets != nil {
			view.SignedIn = mcpclient.SignedIn(ctx, service.secrets, server.ID)
			secret, err := service.secrets.Get(ctx, ports.MCPOAuthRef(server.ID, ports.MCPOAuthClientSecret))
			view.OAuthClientSecretStored = err == nil && secret != ""
		}
		if serverStatus, ok := status[server.ID]; ok {
			view.State = string(serverStatus.State)
			if serverStatus.Error != nil {
				view.Error = payload(serverStatus.Error)
			}
			for _, listed := range serverStatus.Tools {
				tool := MCPToolView{Server: listed.Server, Name: listed.Name, Description: listed.Description}
				if listed.Error != nil {
					tool.Error = payload(listed.Error)
				}
				view.Tools = append(view.Tools, tool)
			}
		}
		out = append(out, view)
	}
	return out
}

func (service *MCPService) variables(ctx context.Context, id, kind string, variables []ports.MCPVariable) []MCPVariableView {
	out := make([]MCPVariableView, 0, len(variables))
	for _, variable := range variables {
		view := MCPVariableView{Name: variable.Name, Value: variable.Value, Secret: variable.Secret}
		if variable.Secret {
			view.Value = ""
			if service.secrets != nil {
				value, err := service.secrets.Get(ctx, ports.MCPSecretRef(id, kind, variable.Name))
				view.Stored = err == nil && value != ""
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
// mcp.invalid_server (field), mcp.reserved_id (a built-in module's id,
// ADR 0099), mcp.duplicate_server, mcp.missing_secret,
// settings.keychain_unavailable.
func (service *MCPService) Add(ctx context.Context, draft MCPServerDraft) error {
	config := ports.MCPServerConfig{
		ID: strings.TrimSpace(draft.ID), Name: strings.TrimSpace(draft.Name), Transport: draft.Transport,
		Command: strings.TrimSpace(draft.Command), Args: draft.Args, URL: strings.TrimSpace(draft.URL), Enabled: draft.Enabled,
		Auth: draft.Auth, OAuthClientID: strings.TrimSpace(draft.OAuthClientID),
	}
	secrets := map[ports.SecretRef]string{}
	if secret := strings.TrimSpace(draft.OAuthClientSecret); secret != "" {
		if config.Auth != ports.MCPAuthOAuth || config.OAuthClientID == "" {
			return fail(errcode.New(errcode.MCPInvalidServer, "field", "auth"))
		}
		secrets[ports.MCPOAuthRef(config.ID, ports.MCPOAuthClientSecret)] = secret
	}
	var err error
	if config.Env, err = draftVariables(config.ID, ports.MCPEnvKind, draft.Env, secrets); err != nil {
		return fail(err)
	}
	if config.Headers, err = draftVariables(config.ID, ports.MCPHeaderKind, draft.Headers, secrets); err != nil {
		return fail(err)
	}
	if field := config.Invalid(); field != "" {
		return fail(errcode.New(errcode.MCPInvalidServer, "field", field))
	}
	if ports.ReservedServerID(config.ID) {
		return fail(errcode.New(errcode.MCPReservedID, "id", config.ID))
	}
	settings := service.store.Current()
	if slices.ContainsFunc(settings.MCPServers, func(server ports.MCPServerConfig) bool { return server.ID == config.ID }) {
		return fail(errcode.New(errcode.MCPDuplicateServer, "id", config.ID))
	}
	for reference, value := range secrets {
		if service.secrets == nil {
			return fail(errcode.New(errcode.SettingsKeychainUnavailable))
		}
		if err := service.secrets.Set(ctx, reference, value); err != nil {
			return fail(errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
		}
	}
	settings.MCPServers = append(settings.MCPServers, config)
	return service.save(settings)
}

// draftVariables keeps the plain values and moves the secret ones out.
func draftVariables(id, kind string, views []MCPVariableView, secrets map[ports.SecretRef]string) ([]ports.MCPVariable, error) {
	var out []ports.MCPVariable
	for _, view := range views {
		name := strings.TrimSpace(view.Name)
		if name == "" && view.Value == "" {
			continue // an empty row of the form
		}
		if !view.Secret {
			out = append(out, ports.MCPVariable{Name: name, Value: view.Value})
			continue
		}
		if view.Value == "" {
			return nil, fmt.Errorf("mcp: %w", errcode.New(errcode.MCPMissingSecret, "name", name))
		}
		secrets[ports.MCPSecretRef(id, kind, name)] = view.Value
		out = append(out, ports.MCPVariable{Name: name, Secret: true})
	}
	return out, nil
}

// SetEnabled enables or disables a server.
func (service *MCPService) SetEnabled(id string, enabled bool) error {
	settings := service.store.Current()
	i := slices.IndexFunc(settings.MCPServers, func(server ports.MCPServerConfig) bool { return server.ID == id })
	if i < 0 {
		return fail(errcode.New(errcode.MCPUnknownServer, "id", id))
	}
	settings.MCPServers[i].Enabled = enabled
	return service.save(settings)
}

// Remove removes a server and its secrets from the keychain.
func (service *MCPService) Remove(ctx context.Context, id string) error {
	settings := service.store.Current()
	i := slices.IndexFunc(settings.MCPServers, func(server ports.MCPServerConfig) bool { return server.ID == id })
	if i < 0 {
		return fail(errcode.New(errcode.MCPUnknownServer, "id", id))
	}
	removed := settings.MCPServers[i]
	settings.MCPServers = slices.Delete(settings.MCPServers, i, i+1)
	if err := service.save(settings); err != nil {
		return err
	}
	if service.secrets != nil {
		for kind, variables := range map[string][]ports.MCPVariable{ports.MCPEnvKind: removed.Env, ports.MCPHeaderKind: removed.Headers} {
			for _, variable := range variables {
				if variable.Secret {
					// A secret left behind is never written anywhere; a
					// keychain that refuses the deletion does not undo it.
					_ = service.secrets.Delete(ctx, ports.MCPSecretRef(id, kind, variable.Name))
				}
			}
		}
		if removed.OAuth() {
			for _, name := range []string{ports.MCPOAuthToken, ports.MCPOAuthClient, ports.MCPOAuthClientSecret} {
				_ = service.secrets.Delete(ctx, ports.MCPOAuthRef(id, name))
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
func (service *MCPService) SignIn(ctx context.Context, id string) error {
	if !slices.ContainsFunc(service.store.Current().MCPServers, func(server ports.MCPServerConfig) bool { return server.ID == id }) {
		return fail(errcode.New(errcode.MCPUnknownServer, "id", id))
	}
	if err := service.manager.SignIn(ctx, id); err != nil {
		return fail(err)
	}
	return nil
}

// OAuthRedirect is the redirect URI the user registers for an OAuth client
// of their own (ADR 0044).
func (service *MCPService) OAuthRedirect() string {
	return "http://127.0.0.1:" + strconv.Itoa(mcpclient.OwnClientPort)
}

// CancelSignIn cancels the sign-in in progress for a server.
func (service *MCPService) CancelSignIn(id string) { service.manager.CancelSignIn(id) }

// SignOut removes the OAuth session of a server; it then waits for a
// sign-in. Refusals: mcp.unknown_server, settings.keychain_unavailable.
func (service *MCPService) SignOut(ctx context.Context, id string) error {
	if !slices.ContainsFunc(service.store.Current().MCPServers, func(server ports.MCPServerConfig) bool { return server.ID == id }) {
		return fail(errcode.New(errcode.MCPUnknownServer, "id", id))
	}
	if err := service.manager.SignOut(ctx, id); err != nil {
		return fail(errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
	}
	return nil
}

func (service *MCPService) save(settings ports.Settings) error {
	if err := service.store.Save(settings); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	service.manager.Apply(settings.MCPServers)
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
func (service *MCPService) Presets() []MCPPresetView {
	added := map[string]bool{}
	for _, server := range service.store.Current().MCPServers {
		added[server.ID] = true
	}
	all := mcpcatalog.All()
	out := make([]MCPPresetView, 0, len(all))
	for _, preset := range all {
		if !service.offered(preset) {
			continue
		}
		view := MCPPresetView{
			ID: preset.ID(), Runtime: preset.Runtime, Added: added[preset.ID()], Inputs: []MCPPresetInputView{},
			Draft: presetDraft(preset, nil), Remote: preset.Server.Remote(), OAuth: preset.OAuth(),
		}
		if preset.Runtime != "" {
			_, err := service.lookPath(preset.Runtime)
			view.RuntimeMissing = err != nil
		}
		for _, input := range preset.Inputs {
			view.Inputs = append(view.Inputs, MCPPresetInputView{Kind: input.Kind, Name: input.Name, Secret: input.Secret})
			if input.Kind == mcpcatalog.InputOAuthClient {
				view.NeedsClient, view.Redirect = true, service.OAuthRedirect()
			}
		}
		out = append(out, view)
	}
	return out
}

// AddPreset adds a server of the catalog with the values the user typed,
// by input name; a prefix ("Bearer ") is added when the value lacks it.
// The server then goes through Add: same validation, same keychain. An
// OAuth preset is added signed out: SignIn follows.
// Refusals: mcp.unknown_preset, and those of Add.
func (service *MCPService) AddPreset(ctx context.Context, id string, values map[string]string) error {
	preset, ok := mcpcatalog.Find(id)
	if !ok || !service.offered(preset) {
		return fail(errcode.New(errcode.MCPUnknownPreset, "id", id))
	}
	return service.Add(ctx, presetDraft(preset, values))
}

// offered tells whether the build offers a preset: one that signs in with
// Kleia's own client needs it linked in, as Gmail does (ADR 0042).
func (service *MCPService) offered(preset mcpcatalog.Preset) bool {
	if !preset.KleiaClient {
		return true
	}
	_, ok := service.kleia.For(preset.Server.URL)
	return ok
}

func presetDraft(preset mcpcatalog.Preset, values map[string]string) MCPServerDraft {
	server := preset.Server
	draft := MCPServerDraft{
		ID: server.ID, Name: server.Name, Transport: server.Transport, Command: server.Command, Args: append([]string{}, server.Args...),
		Env: []MCPVariableView{}, URL: server.URL, Headers: []MCPVariableView{}, Auth: server.Auth, Enabled: true,
	}
	for _, input := range preset.Inputs {
		value := strings.TrimSpace(values[input.Name])
		if input.Kind == mcpcatalog.InputOAuthClient {
			if input.Name == mcpcatalog.ClientID {
				draft.OAuthClientID = value
			} else {
				draft.OAuthClientSecret = value
			}
			continue
		}
		if input.Kind == mcpcatalog.InputURL {
			draft.URL = instanceURL(value, input.Suffix)
			continue
		}
		if value != "" && !strings.HasPrefix(strings.ToLower(value), strings.ToLower(input.Prefix)) {
			value = input.Prefix + value
		}
		view := MCPVariableView{Name: input.Name, Value: value, Secret: input.Secret}
		if input.Kind == ports.MCPHeaderKind {
			draft.Headers = append(draft.Headers, view)
		} else {
			draft.Env = append(draft.Env, view)
		}
	}
	return draft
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
