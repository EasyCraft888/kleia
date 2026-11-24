// Package mcpcatalog is the list of well-known MCP servers the settings
// offer to add in one step (ADR 0043). A preset is only a pre-filled server
// configuration: once added, it is an ordinary MCP server, with the same
// validation, keychain and security core as one typed by hand.
//
// Every package is pinned to a version: an update of a server is a reviewed
// commit of this file, never whatever "latest" is on the day it starts.
// No human text lives here: the description of a preset and the label of
// its fields come from the locale files, under settings.mcp.catalog.<id>.
package mcpcatalog

import "github.com/easycraft/kleia/internal/ports"

// Runtimes a local preset needs on the PATH.
const (
	RuntimeNode = "npx" // Node.js
	RuntimeUV   = "uvx" // uv (Python)
)

// Input is a value the user types when adding a preset: an environment
// variable (stdio) or a header (http) of the server.
type Input struct {
	Kind   string // ports.MCPEnvKind or ports.MCPHeaderKind
	Name   string // the variable or header name
	Secret bool   // typed masked, stored in the keychain
	Prefix string // put before the typed value ("Bearer ")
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
}

// ID is the preset's identifier.
func (p Preset) ID() string { return p.Server.ID }

func npx(id, name, pkg string, inputs ...Input) Preset {
	return Preset{
		Server:  ports.MCPServerConfig{ID: id, Name: name, Transport: ports.MCPStdio, Command: RuntimeNode, Args: []string{"-y", pkg}},
		Runtime: RuntimeNode, Inputs: inputs,
	}
}

func remote(id, name, url string, inputs ...Input) Preset {
	return Preset{Server: ports.MCPServerConfig{ID: id, Name: name, Transport: ports.MCPHTTP, URL: url}, Inputs: inputs}
}

func secretEnv(name string) Input { return Input{Kind: ports.MCPEnvKind, Name: name, Secret: true} }

func bearer() Input {
	return Input{Kind: ports.MCPHeaderKind, Name: "Authorization", Secret: true, Prefix: "Bearer "}
}

// presets, in the order the settings show them. None duplicates a module of
// Kleia (files, notes, tasks, email, memory, web search): those go through
// their own rules. Servers that only accept an OAuth sign-in are not listed
// until the MCP client supports it.
var presets = []Preset{
	npx("notion", "Notion", "@notionhq/notion-mcp-server@2.6.1", secretEnv("NOTION_TOKEN")),
	remote("github", "GitHub", "https://api.githubcopilot.com/mcp/", bearer()),
	remote("linear", "Linear", "https://mcp.linear.app/mcp", bearer()),
	npx("hubspot", "HubSpot", "@hubspot/mcp-server@0.4.0", secretEnv("PRIVATE_APP_ACCESS_TOKEN")),
	npx("airtable", "Airtable", "airtable-mcp-server@1.14.0", secretEnv("AIRTABLE_API_KEY")),
	remote("stripe", "Stripe", "https://mcp.stripe.com", bearer()),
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
	for i, p := range presets {
		out[i] = p.clone()
	}
	return out
}

// Find returns the preset of an id.
func Find(id string) (Preset, bool) {
	for _, p := range presets {
		if p.ID() == id {
			return p.clone(), true
		}
	}
	return Preset{}, false
}

func (p Preset) clone() Preset {
	p.Server = p.Server.Clone()
	p.Inputs = append([]Input(nil), p.Inputs...)
	return p
}
