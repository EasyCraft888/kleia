package fsguard

// IsGitName and NormalizeOn expose their helpers to the tests, for every
// system.
var (
	IsGitName   = isGitName
	NormalizeOn = normalizeOn
)
