package wails

import (
	"context"
	"fmt"
	"slices"
	"strings"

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
	Enabled   bool              `json:"enabled"`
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
}

// MCPService is the MCP servers section of the settings. A change is saved
// to the settings and applied at once to the affected server only.
type MCPService struct {
	gated
	store   SettingsStore
	secrets SecretStore
	manager MCPManager
}

// NewMCPService creates the service.
func NewMCPService(store SettingsStore, secrets SecretStore, manager MCPManager) *MCPService {
	return &MCPService{store: store, secrets: secrets, manager: manager}
}

// List returns the servers of the settings with their status and tools.
func (s *MCPService) List(ctx context.Context) ([]MCPServerView, error) {
	if err := s.closed(); err != nil {
		return nil, err
	}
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
				Headers: s.variables(ctx, c.ID, ports.MCPHeaderKind, c.Headers), Enabled: c.Enabled,
			},
			Remote: c.Remote(), State: string(mcpclient.StateDisabled), Tools: []MCPToolView{},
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
	return out, nil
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
// mcp/<id>/<env|header>/<name>, never to the settings file. Refusals:
// mcp.invalid_server (field), mcp.duplicate_server, mcp.missing_secret,
// settings.keychain_unavailable.
func (s *MCPService) Add(ctx context.Context, d MCPServerDraft) error {
	if err := s.closed(); err != nil {
		return err
	}
	cfg := ports.MCPServerConfig{
		ID: strings.TrimSpace(d.ID), Name: strings.TrimSpace(d.Name), Transport: d.Transport,
		Command: strings.TrimSpace(d.Command), Args: d.Args, URL: strings.TrimSpace(d.URL), Enabled: d.Enabled,
	}
	secrets := map[ports.SecretRef]string{}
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
	if err := s.closed(); err != nil {
		return err
	}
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
	if err := s.closed(); err != nil {
		return err
	}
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
