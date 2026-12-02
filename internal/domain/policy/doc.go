// Package policy resolves the validation level of a tool from the user's
// rules.
//
// A rule targets a tool (files.delete) or a pattern (files.*, *). The most
// specific rule wins: exact name, then pattern with the longest prefix. A
// tool without a rule is "to confirm". Rules come only from the user's
// configuration: neither a module nor an MCP server can set a level.
package policy
