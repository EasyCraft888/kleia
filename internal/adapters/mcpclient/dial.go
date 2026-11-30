package mcpclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/easycraft/kleia/internal/ports"
)

// Endpoint is a server ready to be dialled: its settings, and the values of
// its variables, secrets read from the keychain.
type Endpoint struct {
	Config  ports.MCPServerConfig
	Env     map[string]string // stdio: environment added to the subprocess
	Headers map[string]string // http: headers of every request
	// OAuth signs the requests of an OAuth server in (ADR 0044); nil: none.
	OAuth auth.OAuthHandler
}

// Dialer opens the transport of a server. An error, or an error of the
// transport's Connect, means the server could not be started.
type Dialer func(ctx context.Context, endpoint Endpoint) (mcp.Transport, error)

// errStart marks a failure to start the server (program not found…), as
// opposed to a failure of the MCP handshake.
var errStart = errors.New("mcp: start")

// inherited are the variables of Kleia's environment a local server gets,
// on top of its own: what a program needs to run, never the rest (the
// environment may hold KLEIA_SECRET_… or ANTHROPIC_API_KEY fallbacks).
var inherited = []string{
	"PATH", "HOME", "USER", "LOGNAME", "SHELL", "LANG", "LC_ALL", "LC_CTYPE", "TMPDIR", "TZ",
	"TEMP", "TMP", "SystemRoot", "SystemDrive", "ComSpec", "PATHEXT", "USERPROFILE", "APPDATA", "LOCALAPPDATA",
	"ProgramFiles", "ProgramData", "WINDIR",
}

// Dial is the default Dialer: a subprocess over stdio, or Streamable HTTP.
func Dial(_ context.Context, endpoint Endpoint) (mcp.Transport, error) {
	switch endpoint.Config.Transport {
	case ports.MCPStdio:
		// G204: the program is the one the user declared in the settings (ADR
		// 0013). noctx: the process lives as long as its session, whose Close
		// ends it gracefully (stdin closed, then SIGTERM, then kill); a
		// context would kill it at once.
		command := exec.Command(endpoint.Config.Command, endpoint.Config.Args...) //nolint:gosec,noctx // see above
		command.Env = environment(os.LookupEnv, endpoint.Env)
		return startTransport{&mcp.CommandTransport{Command: command}}, nil
	case ports.MCPHTTP:
		client := &http.Client{Transport: headerTransport{base: http.DefaultTransport, headers: endpoint.Headers}}
		return startTransport{&mcp.StreamableClientTransport{Endpoint: endpoint.Config.URL, HTTPClient: client, OAuthHandler: endpoint.OAuth}}, nil
	default:
		return nil, fmt.Errorf("mcp: unknown transport %q", endpoint.Config.Transport)
	}
}

func environment(lookup func(string) (string, bool), own map[string]string) []string {
	var environment []string
	for _, name := range inherited {
		if _, set := own[name]; set {
			continue
		}
		if value, ok := lookup(name); ok {
			environment = append(environment, name+"="+value)
		}
	}
	for name, value := range own {
		environment = append(environment, name+"="+value)
	}
	return environment
}

// startTransport marks the failures of the transport's Connect (the
// process does not start) as start failures.
type startTransport struct{ mcp.Transport }

func (transport startTransport) Connect(ctx context.Context) (mcp.Connection, error) {
	connection, err := transport.Transport.Connect(ctx)
	if err != nil {
		return nil, errors.Join(errStart, err)
	}
	return connection, nil
}

// headerTransport adds the server's headers to every request.
type headerTransport struct {
	base    http.RoundTripper
	headers map[string]string
}

func (transport headerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if len(transport.headers) > 0 {
		request = request.Clone(request.Context())
		for key, value := range transport.headers {
			request.Header.Set(key, value)
		}
	}
	return transport.base.RoundTrip(request) //nolint:wrapcheck // a RoundTripper returns the base's errors as they are
}
