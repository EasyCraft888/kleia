// Package mcpclient connects the MCP servers the user declares in the
// settings and offers their tools to the assistant (E8-8, ADR 0012), with
// the official Go SDK (github.com/modelcontextprotocol/go-sdk).
//
// A server is a supervised connection: a local server is a subprocess
// spoken to over stdio (a privileged plugin, ADR 0003), a remote one is
// reached over Streamable HTTP. The Manager starts the enabled servers,
// restarts a crashed one with an exponential backoff, and applies a change
// of the settings to the affected servers only.
//
// Each tool of a server becomes a command.Handler named "<server>.<tool>"
// whose schema is the server's input schema, wrapped by the security core:
// argument validation, the user's rule and the journal are the Command's.
// Every MCP tool declares a side effect and an untrusted output: nothing a
// server returns can be verified.
package mcpclient
