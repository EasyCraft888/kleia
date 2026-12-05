package ports

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// MCP transports.
const (
	// MCPStdio is a local server, started as a subprocess.
	MCPStdio = "stdio"
	// MCPHTTP is a remote server, reached over Streamable HTTP.
	MCPHTTP = "http"
)

// Kinds of MCP variables, in their keychain reference.
const (
	MCPEnvKind    = "env"
	MCPHeaderKind = "header"
)

// MCPAuthOAuth is the authentication of a remote server that signs in with
// the MCP authorization flow (ADR 0044). The default, "", sends the
// server's headers only.
const MCPAuthOAuth = "oauth"

// Names of a server's OAuth entries in the keychain (MCPOAuthRef).
const (
	// MCPOAuthClient is the client the sign-in used (JSON: id, secret,
	// endpoints), registered on the fly or the user's own.
	MCPOAuthClient = "client"
	// MCPOAuthToken is the session (JSON: access token, refresh token,
	// expiry); a rotated refresh token replaces it.
	MCPOAuthToken = "token"
	// MCPOAuthClientSecret is the secret of the user's own client.
	MCPOAuthClientSecret = "clientsecret" //nolint:gosec // G101: a keychain entry name, not a credential
)

// reservedServerIDs are the prefixes of Kleia's own tools, whether their
// module is on or off, and the ids its programs take (ADR 0099, audit
// K-13): "core" (core.ask_user), "files", "email", "gh"… A server's id
// prefixes its tools, so a server with one of them would own a built-in
// tool's name. cmd/assistant's tests derive the prefixes of the built-in
// tools, modules and program profiles and check each is here.
var reservedServerIDs = []string{
	"artifact", "bash", "calendar", "code", "contacts", "core", "email", "files", "gh", "help",
	"knowledge", "local", "memory", "notes", "pandoc", "permissions", "scratchpad", "skills",
	"tasks", "websearch",
}

// ReservedServerIDs lists the ids no MCP server may take, sorted.
func ReservedServerIDs() []string { return slices.Clone(reservedServerIDs) }

// ReservedServerID tells whether an MCP server may not take this id: a
// built-in module's or a core tool's (errcode.MCPReservedID).
func ReservedServerID(id string) bool { return slices.Contains(reservedServerIDs, id) }

// ReservedServers lists the ids of the servers that took a reserved id, in
// their order. Only a file saved before the ids were reserved holds one
// (ADR 0099, K-13): the server is kept as written, never started, and the
// user is told to rename it.
func ReservedServers(servers []MCPServerConfig) []string {
	var ids []string
	for _, server := range servers {
		if ReservedServerID(server.ID) {
			ids = append(ids, server.ID)
		}
	}
	return ids
}

// MCPServerConfig is an MCP server declared by the user (E8-8). Its tools
// are offered as "<ID>.<tool>". A secret variable keeps no value here: the
// value is in the keychain, under MCPSecretRef.
type MCPServerConfig struct {
	ID        string // ^[a-z0-9_]+$, the prefix of its tools
	Name      string // shown in the settings; empty: the id
	Transport string // MCPStdio or MCPHTTP
	Command   string // stdio: the program
	Args      []string
	Env       []MCPVariable // stdio: environment of the subprocess
	URL       string        // http: the endpoint
	Headers   []MCPVariable // http: headers of every request
	// Auth is "" (headers only) or MCPAuthOAuth (http only).
	Auth string
	// OAuthClientID is the user's own OAuth client; empty: the client
	// registers itself with the server (dynamic client registration).
	OAuthClientID string
	Enabled       bool
}

// MCPVariable is an environment variable or an HTTP header of an MCP
// server. A secret one has no Value: it is read from the keychain.
type MCPVariable struct {
	Name   string
	Value  string
	Secret bool
}

// Remote tells whether the server is reached over the network: data leaves
// the machine.
func (c MCPServerConfig) Remote() bool { return c.Transport == MCPHTTP }

// Clone returns a deep copy.
func (c MCPServerConfig) Clone() MCPServerConfig {
	c.Args = append([]string(nil), c.Args...)
	c.Env = append([]MCPVariable(nil), c.Env...)
	c.Headers = append([]MCPVariable(nil), c.Headers...)
	return c
}

// OAuth tells whether the server signs in with OAuth.
func (c MCPServerConfig) OAuth() bool { return c.Auth == MCPAuthOAuth }

// MCPOAuthRef is the keychain reference of an OAuth entry of a server:
// mcp/<id>/oauth/<name>.
func MCPOAuthRef(server, name string) SecretRef {
	return SecretRef("mcp/" + server + "/oauth/" + name)
}

// MCPSecretRef is the keychain reference of a secret variable of a server:
// mcp/<id>/<env|header>/<name in lowercase>.
func MCPSecretRef(server, kind, name string) SecretRef {
	return SecretRef("mcp/" + server + "/" + kind + "/" + strings.ToLower(name))
}

var (
	mcpID     = regexp.MustCompile(`^[a-z0-9_]+$`)
	envName   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	headerKey = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
)

// Invalid returns the first invalid field of the server ("id", "transport",
// "command", "url", "env", "headers", "auth"), or "" when the configuration
// is valid. OAuth is for a remote server only, and replaces its
// Authorization header. A secret variable must not carry its value; two variables of the
// same kind may not share a name, whatever its case (one keychain entry).
func (c MCPServerConfig) Invalid() string {
	switch {
	case !mcpID.MatchString(c.ID):
		return "id"
	case c.Transport == MCPStdio:
		if strings.TrimSpace(c.Command) == "" || c.URL != "" || len(c.Headers) > 0 {
			return "command"
		}
		if !variablesValid(c.Env, envName) {
			return "env"
		}
	case c.Transport == MCPHTTP:
		if !httpURL(c.URL) || c.Command != "" || len(c.Args) > 0 || len(c.Env) > 0 {
			return "url"
		}
		if !variablesValid(c.Headers, headerKey) {
			return "headers"
		}
	default:
		return "transport"
	}
	return c.invalidAuth()
}

func (c MCPServerConfig) invalidAuth() string {
	switch c.Auth {
	case "":
		if c.OAuthClientID != "" {
			return "auth"
		}
	case MCPAuthOAuth:
		if c.Transport != MCPHTTP || strings.TrimSpace(c.OAuthClientID) != c.OAuthClientID {
			return "auth"
		}
		for _, h := range c.Headers {
			if strings.EqualFold(h.Name, "Authorization") {
				return "auth"
			}
		}
	default:
		return "auth"
	}
	return ""
}

func variablesValid(vars []MCPVariable, name *regexp.Regexp) bool {
	seen := map[string]bool{}
	for _, v := range vars {
		key := strings.ToLower(v.Name)
		if !name.MatchString(v.Name) || seen[key] || (v.Secret && v.Value != "") {
			return false
		}
		seen[key] = true
	}
	return true
}

// httpURL accepts an absolute http or https URL without credentials: they
// would be written into the configuration file.
func httpURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https") && u.User == nil
}
