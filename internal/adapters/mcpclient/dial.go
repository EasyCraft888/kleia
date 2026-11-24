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
type Dialer func(ctx context.Context, e Endpoint) (mcp.Transport, error)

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
func Dial(_ context.Context, e Endpoint) (mcp.Transport, error) {
	switch e.Config.Transport {
	case ports.MCPStdio:
		// G204: the program is the one the user declared in the settings (ADR
		// 0013). noctx: the process lives as long as its session, whose Close
		// ends it gracefully (stdin closed, then SIGTERM, then kill); a
		// context would kill it at once.
		cmd := exec.Command(e.Config.Command, e.Config.Args...) //nolint:gosec,noctx // see above
		cmd.Env = environment(os.LookupEnv, e.Env)
		return startTransport{&mcp.CommandTransport{Command: cmd}}, nil
	case ports.MCPHTTP:
		client := &http.Client{Transport: headerTransport{base: http.DefaultTransport, headers: e.Headers}}
		return startTransport{&mcp.StreamableClientTransport{Endpoint: e.Config.URL, HTTPClient: client, OAuthHandler: e.OAuth}}, nil
	default:
		return nil, fmt.Errorf("mcp: unknown transport %q", e.Config.Transport)
	}
}

func environment(lookup func(string) (string, bool), own map[string]string) []string {
	var env []string
	for _, name := range inherited {
		if _, set := own[name]; set {
			continue
		}
		if v, ok := lookup(name); ok {
			env = append(env, name+"="+v)
		}
	}
	for name, v := range own {
		env = append(env, name+"="+v)
	}
	return env
}

// startTransport marks the failures of the transport's Connect (the
// process does not start) as start failures.
type startTransport struct{ mcp.Transport }

func (t startTransport) Connect(ctx context.Context) (mcp.Connection, error) {
	conn, err := t.Transport.Connect(ctx)
	if err != nil {
		return nil, errors.Join(errStart, err)
	}
	return conn, nil
}

// headerTransport adds the server's headers to every request.
type headerTransport struct {
	base    http.RoundTripper
	headers map[string]string
}

func (t headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if len(t.headers) > 0 {
		req = req.Clone(req.Context())
		for k, v := range t.headers {
			req.Header.Set(k, v)
		}
	}
	return t.base.RoundTrip(req) //nolint:wrapcheck // a RoundTripper returns the base's errors as they are
}
