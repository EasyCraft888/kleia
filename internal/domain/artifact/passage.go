package artifact

import "strings"

// ReplacePassage replaces in content the passage old, given exactly, by
// replacement (ADR 0088, "Changing an artifact"). It returns how many times
// old occurs: the result is the changed content only when that count is 1;
// otherwise content is returned unchanged, so that a passage missing or
// found more than once changes nothing. An empty passage occurs nowhere.
func ReplacePassage(content, old, replacement string) (string, int) {
	if old == "" {
		return content, 0
	}
	count := strings.Count(content, old)
	if count != 1 {
		return content, count
	}
	return strings.Replace(content, old, replacement, 1), count
}
