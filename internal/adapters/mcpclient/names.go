package mcpclient

import "strings"

// ToolName is the name of a server's tool in the registry,
// "<server>.<tool>": the tool name lowercased, every character other than
// a-z, 0-9 and "_" replaced by "_" ("search-issues" → "search_issues",
// "Search.Issues" → "search_issues"). It returns false for an empty name.
func ToolName(server, tool string) (string, bool) {
	if tool == "" {
		return "", false
	}
	var b strings.Builder
	for _, r := range strings.ToLower(tool) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return server + "." + b.String(), true
}
