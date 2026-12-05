package ports_test

import (
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

func TestMCPServerInvalid(t *testing.T) {
	stdio := ports.MCPServerConfig{ID: "gh_1", Transport: ports.MCPStdio, Command: "gh"}
	http := ports.MCPServerConfig{ID: "remote", Transport: ports.MCPHTTP, URL: "https://x.example/mcp"}
	with := func(c ports.MCPServerConfig, change func(*ports.MCPServerConfig)) ports.MCPServerConfig {
		c = c.Clone()
		change(&c)
		return c
	}
	cases := []struct {
		cfg  ports.MCPServerConfig
		want string
	}{
		{stdio, ""},
		{http, ""},
		{with(stdio, func(c *ports.MCPServerConfig) { c.ID = "GH" }), "id"},
		{with(stdio, func(c *ports.MCPServerConfig) { c.Transport = "sse" }), "transport"},
		{with(stdio, func(c *ports.MCPServerConfig) { c.Command = " " }), "command"},
		{with(stdio, func(c *ports.MCPServerConfig) { c.URL = "https://x" }), "command"},
		{with(stdio, func(c *ports.MCPServerConfig) { c.Env = []ports.MCPVariable{{Name: "1A"}} }), "env"},
		{with(stdio, func(c *ports.MCPServerConfig) { c.Env = []ports.MCPVariable{{Name: "T"}, {Name: "t"}} }), "env"},
		{with(stdio, func(c *ports.MCPServerConfig) { c.Env = []ports.MCPVariable{{Name: "T", Value: "v", Secret: true}} }), "env"},
		{with(http, func(c *ports.MCPServerConfig) { c.URL = "https://user:pw@x" }), "url"},
		{with(http, func(c *ports.MCPServerConfig) { c.Command = "x" }), "url"},
		{with(http, func(c *ports.MCPServerConfig) { c.Headers = []ports.MCPVariable{{Name: "Bad Header"}} }), "headers"},
		{with(http, func(c *ports.MCPServerConfig) { c.Auth = ports.MCPAuthOAuth }), ""},
		{with(http, func(c *ports.MCPServerConfig) { c.Auth = ports.MCPAuthOAuth; c.OAuthClientID = "abc" }), ""},
		{with(http, func(c *ports.MCPServerConfig) {
			c.Auth = ports.MCPAuthOAuth
			c.Headers = []ports.MCPVariable{{Name: "X-Org", Value: "1"}}
		}), ""},
		{with(http, func(c *ports.MCPServerConfig) {
			c.Auth = ports.MCPAuthOAuth
			c.Headers = []ports.MCPVariable{{Name: "authorization", Secret: true}}
		}), "auth"},
		{with(http, func(c *ports.MCPServerConfig) { c.Auth = ports.MCPAuthOAuth; c.OAuthClientID = " abc" }), "auth"},
		{with(http, func(c *ports.MCPServerConfig) { c.OAuthClientID = "abc" }), "auth"},
		{with(http, func(c *ports.MCPServerConfig) { c.Auth = "basic" }), "auth"},
		{with(stdio, func(c *ports.MCPServerConfig) { c.Auth = ports.MCPAuthOAuth }), "auth"},
	}
	for i, c := range cases {
		if got := c.cfg.Invalid(); got != c.want {
			t.Errorf("case %d: Invalid() = %q, want %q", i, got, c.want)
		}
	}
	if !http.Remote() || stdio.Remote() {
		t.Error("only an http server is remote")
	}
	if !with(http, func(c *ports.MCPServerConfig) { c.Auth = ports.MCPAuthOAuth }).OAuth() || http.OAuth() {
		t.Error("OAuth follows Auth")
	}
	if ref := ports.MCPOAuthRef("linear", ports.MCPOAuthToken); ref != "mcp/linear/oauth/token" || !ref.Valid() {
		t.Errorf("oauth ref %q", ref)
	}
	if ref := ports.MCPSecretRef("gh", ports.MCPHeaderKind, "X-Api-Key"); ref != "mcp/gh/header/x-api-key" || !ref.Valid() {
		t.Errorf("ref %q", ref)
	}
}

func TestSettingsCloneCopiesMCPServers(t *testing.T) {
	s := ports.Settings{MCPServers: []ports.MCPServerConfig{{ID: "a", Args: []string{"x"}}}}
	c := s.Clone()
	c.MCPServers[0].Args[0] = "y"
	if s.MCPServers[0].Args[0] != "x" {
		t.Error("the clone shares the arguments")
	}
}

// The servers under a reserved id are listed in their order, the others
// left out.
func TestReservedServers(t *testing.T) {
	servers := []ports.MCPServerConfig{{ID: "weather"}, {ID: "gh"}, {ID: "github"}, {ID: "core"}}
	if got := ports.ReservedServers(servers); !slices.Equal(got, []string{"gh", "core"}) {
		t.Errorf("ReservedServers = %v, want gh, core", got)
	}
	if got := ports.ReservedServers([]ports.MCPServerConfig{{ID: "weather"}}); got != nil {
		t.Errorf("ReservedServers = %v, want none", got)
	}
}
