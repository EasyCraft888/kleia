package yamlconfig

import (
	"errors"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

// grantFile is a dedicated grant of contaminated conversations (ADR 0079):
// an exact tool name, optionally bounded.
type grantFile struct {
	Tool        string                `yaml:"tool"`
	Constraints *grantConstraintsFile `yaml:"constraints,omitempty"`
}

// grantConstraintsFile bounds the calls a grant covers. A grant has no
// outside level: outside, the call asks as it would without the grant.
type grantConstraintsFile struct {
	Folders    []string `yaml:"folders,omitempty"`
	Accounts   []string `yaml:"accounts,omitempty"`
	Recipients []string `yaml:"recipients,omitempty"`
}

// contaminatedGrants reads the section and reports its problems.
func contaminatedGrants(in []grantFile, add func(string, ...any)) []ports.Grant {
	var out []ports.Grant
	for i, g := range in {
		grant := ports.Grant{Tool: g.Tool}
		if c := g.Constraints; c != nil {
			grant.Constraints = &ports.Constraints{Folders: c.Folders, Accounts: c.Accounts, Recipients: c.Recipients}
		}
		if err := policy.CheckGrants(append(out[:len(out):len(out)], grant)); err != nil {
			add("contaminated_grants[%d]: %s", i, cause(err))
			continue
		}
		out = append(out, grant)
	}
	return out
}

// cause is the message of the innermost error of err's chain.
func cause(err error) string {
	for next := errors.Unwrap(err); next != nil; next = errors.Unwrap(err) {
		err = next
	}
	return err.Error()
}

// contaminatedGrantsToFile writes the grants, nil when there are none.
func contaminatedGrantsToFile(grants []ports.Grant) []grantFile {
	var out []grantFile
	for _, g := range grants {
		f := grantFile{Tool: g.Tool}
		if c := g.Constraints; c != nil {
			f.Constraints = &grantConstraintsFile{Folders: c.Folders, Accounts: c.Accounts, Recipients: c.Recipients}
		}
		out = append(out, f)
	}
	return out
}
