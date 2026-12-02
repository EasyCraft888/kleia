// Package registry aggregates the tools of the active modules and MCP servers.
//
// It only accepts *command.Command values built by the core: a tool only runs
// through its Command. Names are unique, and tools forbidden by the user never
// appear in the list sent to the model.
package registry
