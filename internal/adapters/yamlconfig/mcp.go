package yamlconfig

import (
	"fmt"

	"github.com/easycraft/kleia/internal/ports"
)

// mcpFile holds the MCP servers (E8-8). A secret variable is written
// "secret: true" without its value: the value is in the keychain, under a
// reference derived from the server, the kind and the name
// (ports.MCPSecretRef), so nothing else is stored.
type mcpFile struct {
	Servers []mcpServerFile `yaml:"servers,omitempty"`
}

type mcpServerFile struct {
	ID        string            `yaml:"id"`
	Name      string            `yaml:"name,omitempty"`
	Transport string            `yaml:"transport"`
	Command   string            `yaml:"command,omitempty"`
	Args      []string          `yaml:"args,omitempty"`
	Env       []mcpVariableFile `yaml:"env,omitempty"`
	URL       string            `yaml:"url,omitempty"`
	Headers   []mcpVariableFile `yaml:"headers,omitempty"`
	Auth      string            `yaml:"auth,omitempty"`
	// OAuthClientID: the user's own OAuth client; its secret, the
	// session and the registered client are in the keychain (ADR 0044).
	OAuthClientID string `yaml:"oauthClientId,omitempty"`
	Enabled       *bool  `yaml:"enabled,omitempty"`
}

type mcpVariableFile struct {
	Name   string `yaml:"name"`
	Value  string `yaml:"value,omitempty"`
	Secret bool   `yaml:"secret,omitempty"`
}

// servers validates the MCP servers: each one is valid
// (ports.MCPServerConfig.Invalid) and its id is unique. A server without
// "enabled" is enabled.
func (m *mcpFile) servers(problems []string) ([]ports.MCPServerConfig, []string) {
	if m == nil {
		return nil, problems
	}
	var out []ports.MCPServerConfig
	ids := map[string]bool{}
	for i, f := range m.Servers {
		where := fmt.Sprintf("mcp.servers[%d] (%s)", i, f.ID)
		c := ports.MCPServerConfig{
			ID: f.ID, Name: f.Name, Transport: f.Transport, Command: f.Command, Args: f.Args,
			Env: variables(f.Env), URL: f.URL, Headers: variables(f.Headers), Auth: f.Auth, OAuthClientID: f.OAuthClientID, Enabled: f.Enabled == nil || *f.Enabled,
		}
		if field := c.Invalid(); field != "" {
			problems = append(problems, fmt.Sprintf("%s: invalid %s (a secret value is never written in the file)", where, field))
		}
		if ids[f.ID] {
			problems = append(problems, fmt.Sprintf("%s: duplicate id", where))
		}
		ids[f.ID] = true
		out = append(out, c)
	}
	return out, problems
}

func variables(in []mcpVariableFile) []ports.MCPVariable {
	var out []ports.MCPVariable
	for _, v := range in {
		out = append(out, ports.MCPVariable{Name: v.Name, Value: v.Value, Secret: v.Secret})
	}
	return out
}

func mcpToFile(servers []ports.MCPServerConfig) *mcpFile {
	if len(servers) == 0 {
		return nil
	}
	f := &mcpFile{}
	for _, c := range servers {
		enabled := c.Enabled
		f.Servers = append(f.Servers, mcpServerFile{
			ID: c.ID, Name: c.Name, Transport: c.Transport, Command: c.Command, Args: c.Args,
			Env: variablesToFile(c.Env), URL: c.URL, Headers: variablesToFile(c.Headers), Auth: c.Auth, OAuthClientID: c.OAuthClientID, Enabled: &enabled,
		})
	}
	return f
}

func variablesToFile(in []ports.MCPVariable) []mcpVariableFile {
	var out []mcpVariableFile
	for _, v := range in {
		value := v.Value
		if v.Secret {
			value = "" // never the secret, whatever the caller left in it
		}
		out = append(out, mcpVariableFile{Name: v.Name, Value: value, Secret: v.Secret})
	}
	return out
}
