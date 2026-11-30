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
	var builder strings.Builder
	for _, character := range strings.ToLower(tool) {
		if (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9') || character == '_' {
			builder.WriteRune(character)
		} else {
			builder.WriteByte('_')
		}
	}
	return server + "." + builder.String(), true
}
