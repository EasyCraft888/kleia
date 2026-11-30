package yamlconfig_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

func TestMCPServersRoundTrip(t *testing.T) {
	servers := []ports.MCPServerConfig{
		{ID: "github", Name: "GitHub", Transport: ports.MCPStdio, Command: "github-mcp", Args: []string{"serve"}, Enabled: true,
			Env: []ports.MCPVariable{{Name: "GITHUB_TOKEN", Value: "leaked", Secret: true}, {Name: "LOG", Value: "debug"}}},
		{ID: "linear", Transport: ports.MCPHTTP, URL: "https://mcp.linear.app/mcp",
			Headers: []ports.MCPVariable{{Name: "Authorization", Secret: true}}},
		{ID: "notion", Transport: ports.MCPHTTP, URL: "https://mcp.notion.com/mcp", Auth: ports.MCPAuthOAuth, Enabled: true},
		{ID: "slack", Transport: ports.MCPHTTP, URL: "https://mcp.slack.com/mcp", Auth: ports.MCPAuthOAuth, OAuthClientID: "123.456"},
	}
	settings := yamlconfig.Defaults()
	settings.MCPServers = servers
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "leaked") {
		t.Errorf("a secret value is written:\n%s", data)
	}
	parsed, problems := yamlconfig.Parse(data)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	servers[0].Env[0].Value = ""
	if !reflect.DeepEqual(parsed.MCPServers, servers) {
		t.Errorf("parsed %+v\nwant %+v", parsed.MCPServers, servers)
	}
}

func TestMCPServersValidation(t *testing.T) {
	cases := map[string]string{
		"enabled by default": "mcp:\n  servers:\n    - id: a\n      transport: stdio\n      command: x\n",
		"secret value":       "mcp:\n  servers:\n    - id: a\n      transport: stdio\n      command: x\n      env:\n        - name: T\n          value: v\n          secret: true\n",
		"duplicate":          "mcp:\n  servers:\n    - id: a\n      transport: stdio\n      command: x\n    - id: a\n      transport: stdio\n      command: y\n",
		"bad id":             "mcp:\n  servers:\n    - id: A-b\n      transport: stdio\n      command: x\n",
	}
	for name, file := range cases {
		t.Run(name, func(t *testing.T) {
			settings, problems := yamlconfig.Parse([]byte(file))
			if name == "enabled by default" {
				if len(problems) > 0 || !settings.MCPServers[0].Enabled {
					t.Errorf("%v %+v", problems, settings.MCPServers)
				}
				return
			}
			if len(problems) == 0 {
				t.Error("the file is accepted")
			}
		})
	}
}
