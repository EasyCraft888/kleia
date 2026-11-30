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
func (mcp *mcpFile) servers(problems []string) ([]ports.MCPServerConfig, []string) {
	if mcp == nil {
		return nil, problems
	}
	var out []ports.MCPServerConfig
	ids := map[string]bool{}
	for i, mcpServer := range mcp.Servers {
		where := fmt.Sprintf("mcp.servers[%d] (%s)", i, mcpServer.ID)
		server := ports.MCPServerConfig{
			ID: mcpServer.ID, Name: mcpServer.Name, Transport: mcpServer.Transport, Command: mcpServer.Command, Args: mcpServer.Args,
			Env: variables(mcpServer.Env), URL: mcpServer.URL, Headers: variables(mcpServer.Headers), Auth: mcpServer.Auth, OAuthClientID: mcpServer.OAuthClientID, Enabled: mcpServer.Enabled == nil || *mcpServer.Enabled,
		}
		if field := server.Invalid(); field != "" {
			problems = append(problems, fmt.Sprintf("%s: invalid %s (a secret value is never written in the file)", where, field))
		}
		if ids[mcpServer.ID] {
			problems = append(problems, fmt.Sprintf("%s: duplicate id", where))
		}
		ids[mcpServer.ID] = true
		out = append(out, server)
	}
	return out, problems
}

func variables(files []mcpVariableFile) []ports.MCPVariable {
	var out []ports.MCPVariable
	for _, variable := range files {
		out = append(out, ports.MCPVariable{Name: variable.Name, Value: variable.Value, Secret: variable.Secret})
	}
	return out
}

func mcpToFile(servers []ports.MCPServerConfig) *mcpFile {
	if len(servers) == 0 {
		return nil
	}
	mcp := &mcpFile{}
	for _, server := range servers {
		enabled := server.Enabled
		mcp.Servers = append(mcp.Servers, mcpServerFile{
			ID: server.ID, Name: server.Name, Transport: server.Transport, Command: server.Command, Args: server.Args,
			Env: variablesToFile(server.Env), URL: server.URL, Headers: variablesToFile(server.Headers), Auth: server.Auth, OAuthClientID: server.OAuthClientID, Enabled: &enabled,
		})
	}
	return mcp
}

func variablesToFile(mcpVariables []ports.MCPVariable) []mcpVariableFile {
	var out []mcpVariableFile
	for _, variable := range mcpVariables {
		value := variable.Value
		if variable.Secret {
			value = "" // never the secret, whatever the caller left in it
		}
		out = append(out, mcpVariableFile{Name: variable.Name, Value: value, Secret: variable.Secret})
	}
	return out
}
