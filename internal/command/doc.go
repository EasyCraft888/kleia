// Package command is the security core that runs the tools.
//
// A module or a plugin writes only its business logic, in the form of a
// Handler. The core wraps it in a Command, with unexported fields, obtained
// only through Core.Wrap: every execution goes through Command.Execute, which
// applies the approval policy, the Approver, the journal, the maximum delay
// and the marking of untrusted results. No path allows calling the Handler
// without it.
package command
