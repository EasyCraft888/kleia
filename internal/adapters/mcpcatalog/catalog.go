// Package mcpcatalog is the list of well-known MCP servers the settings
// offer to add in one step (ADR 0043). A preset is only a pre-filled server
// configuration: once added, it is an ordinary MCP server, with the same
// validation, keychain and security core as one typed by hand.
//
// Every package is pinned to a version: an update of a server is a reviewed
// commit of this file, never whatever "latest" is on the day it starts. A
// remote server that only accepts an OAuth sign-in is added signed out, then
// signed in (ADR 0044). A server the user hosts (n8n) has no fixed address:
// the user types it, as an InputURL, then signs in or types a token.
// No human text lives here: the description of a preset and the label of
// its fields come from the locale files, under settings.mcp.catalog.<id>.
package mcpcatalog

import "github.com/easycraft/kleia/internal/ports"

// Runtimes a local preset needs on the PATH.
const (
	RuntimeNode = "npx" // Node.js
	RuntimeUV   = "uvx" // uv (Python)
)

// InputOAuthClient is the kind of the inputs of a preset whose server lets
// no client register itself: the user's own client, ClientID and
// ClientSecret.
const InputOAuthClient = "oauth_client"

// InputURL is the kind of the input of a remote preset that has no fixed
// address: the user types the address of their own instance.
const InputURL = "url"

// Names of the inputs of InputOAuthClient.
const (
	ClientID     = "clientId"
	ClientSecret = "clientSecret" //nolint:gosec // G101: an input name, not a credential
)

// Input is a value the user types when adding a preset: an environment
// variable (stdio), a header (http) of the server, the address of the
// server (InputURL), or the user's own OAuth client (InputOAuthClient).
type Input struct {
	Kind   string // ports.MCPEnvKind, ports.MCPHeaderKind, InputURL or InputOAuthClient
	Name   string // the variable or header name
	Secret bool   // typed masked, stored in the keychain
	Prefix string // put before the typed value ("Bearer ")
	Suffix string // InputURL: the path put after the typed address ("/mcp-server/http")
}

// Preset is a well-known MCP server.
type Preset struct {
	// Server is the configuration added, without the Inputs: its ID is the
	// preset's id and the prefix of its tools, its Name the brand.
	Server ports.MCPServerConfig
	// Runtime is the program a local server is started with (RuntimeNode,
	// RuntimeUV), "" for a remote one.
	Runtime string
	Inputs  []Input
	// KleiaClient: the server lets no client register itself and signs in
	// with Kleia's own client for its URL (ADR 0049); a build without that
	// client does not offer the preset.
	KleiaClient bool
}

// ID is the preset's identifier.
func (preset Preset) ID() string { return preset.Server.ID }

func npx(id, name, npmPackage string, inputs ...Input) Preset {
	return Preset{
		Server:  ports.MCPServerConfig{ID: id, Name: name, Transport: ports.MCPStdio, Command: RuntimeNode, Args: []string{"-y", npmPackage}},
		Runtime: RuntimeNode, Inputs: inputs,
	}
}

func remote(id, name, url string, inputs ...Input) Preset {
	return Preset{Server: ports.MCPServerConfig{ID: id, Name: name, Transport: ports.MCPHTTP, URL: url}, Inputs: inputs}
}

// instance is a remote server the user hosts: they type the address of
// their instance, the endpoint path is put after it.
func instance(id, name, path string, inputs ...Input) Preset {
	address := Input{Kind: InputURL, Name: "url", Suffix: path}
	return remote(id, name, "", append([]Input{address}, inputs...)...)
}

// oauthInstance is a server the user hosts that signs in with OAuth, Kleia
// registering itself with it: the user types only its address.
func oauthInstance(id, name, path string) Preset {
	preset := instance(id, name, path)
	preset.Server.Auth = ports.MCPAuthOAuth
	return preset
}

// oauth is a remote server that signs in with OAuth, Kleia registering
// itself with it.
func oauth(id, name, url string) Preset {
	preset := remote(id, name, url)
	preset.Server.Auth = ports.MCPAuthOAuth
	return preset
}

// ownClient is a remote server that signs in with OAuth but lets no client
// register itself: the user types the ID and secret of their own app.
func ownClient(id, name, url string) Preset {
	preset := oauth(id, name, url)
	preset.Inputs = []Input{{Kind: InputOAuthClient, Name: ClientID}, {Kind: InputOAuthClient, Name: ClientSecret, Secret: true}}
	return preset
}

// kleiaClient is a remote server that signs in with OAuth but lets no
// client register itself: Kleia signs in with its own app (ADR 0049).
func kleiaClient(id, name, url string) Preset {
	preset := oauth(id, name, url)
	preset.KleiaClient = true
	return preset
}

// GitHubURL is the endpoint of GitHub's MCP server; Kleia's GitHub client
// signs in to it.
const GitHubURL = "https://api.githubcopilot.com/mcp/"

// OAuth tells whether the preset signs in with OAuth.
func (preset Preset) OAuth() bool { return preset.Server.OAuth() }

func secretVariable(name string) Input {
	return Input{Kind: ports.MCPEnvKind, Name: name, Secret: true}
}

func bearer() Input {
	return Input{Kind: ports.MCPHeaderKind, Name: "Authorization", Secret: true, Prefix: "Bearer "}
}

// presets, in the order the settings show them. None duplicates a module of
// Kleia (files, notes, tasks, email, memory, web search): those go through
// their own rules. An OAuth server is listed when it lets Kleia register
// itself, or accepts a loopback redirect for the user's own client and
// publishes its authorization server metadata (Slack's remote server
// requires an https redirect, Box publishes no metadata: neither is listed;
// Slack is offered as a local server with a user token).
var presets = []Preset{
	oauth("notion", "Notion", "https://mcp.notion.com/mcp"),
	oauth("linear", "Linear", "https://mcp.linear.app/mcp"),
	oauth("atlassian", "Atlassian", "https://mcp.atlassian.com/v1/mcp"),
	kleiaClient("github", "GitHub", GitHubURL),
	remote("github_token", "GitHub (token)", GitHubURL, bearer()),
	oauthInstance("n8n", "n8n", "/mcp-server/http"),
	instance("n8n_token", "n8n (token)", "/mcp-server/http", bearer()),
	oauth("monday", "monday.com", "https://mcp.monday.com/mcp"),
	oauth("clickup", "ClickUp", "https://mcp.clickup.com/mcp"),
	ownClient("asana", "Asana", "https://mcp.asana.com/v2/mcp"),
	oauth("miro", "Miro", "https://mcp.miro.com/"),
	oauth("canva", "Canva", "https://mcp.canva.com/mcp"),
	oauth("calendly", "Calendly", "https://mcp.calendly.com"),
	oauth("granola", "Granola", "https://mcp.granola.ai/mcp"),
	oauth("attio", "Attio", "https://mcp.attio.com/mcp"),
	oauth("close", "Close", "https://mcp.close.com/mcp"),
	npx("hubspot", "HubSpot", "@hubspot/mcp-server@0.4.0", secretVariable("PRIVATE_APP_ACCESS_TOKEN")),
	npx("slack", "Slack", "slack-mcp-server@1.3.0", secretVariable("SLACK_MCP_XOXP_TOKEN")),
	oauth("intercom", "Intercom", "https://mcp.intercom.com/mcp"),
	oauth("airtable", "Airtable", "https://mcp.airtable.com/mcp"),
	oauth("stripe", "Stripe", "https://mcp.stripe.com"),
	oauth("paypal", "PayPal", "https://mcp.paypal.com/mcp"),
	npx("notion_local", "Notion (local)", "@notionhq/notion-mcp-server@2.6.1", secretVariable("NOTION_TOKEN")),
	npx("playwright", "Playwright", "@playwright/mcp@0.0.86"),
	{
		Server: ports.MCPServerConfig{
			ID: "time", Name: "Time", Transport: ports.MCPStdio, Command: RuntimeUV, Args: []string{"mcp-server-time==2026.11.18"},
		},
		Runtime: RuntimeUV,
	},
}

// All returns the presets, each a copy the caller may change.
func All() []Preset {
	out := make([]Preset, len(presets))
	for i, preset := range presets {
		out[i] = preset.clone()
	}
	return out
}

// Find returns the preset of an id.
func Find(id string) (Preset, bool) {
	for _, preset := range presets {
		if preset.ID() == id {
			return preset.clone(), true
		}
	}
	return Preset{}, false
}

func (preset Preset) clone() Preset {
	preset.Server = preset.Server.Clone()
	preset.Inputs = append([]Input(nil), preset.Inputs...)
	return preset
}
