package gh

import (
	"regexp"
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
)

var (
	// qualifier is a search qualifier that names a repository or an owner,
	// in any case, negated or not, its value quoted or not. It is matched
	// after any character but a letter or a digit, so "-repo:", "(repo:"
	// and "\"repo:" count; a space after the colon does too.
	qualifier = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(-?)(repo|org|user|owner)\s*:\s*"?([^\s"()]*)`)
	// operator is a word of GitHub's search syntax that widens a query
	// beyond the repositories it names: "repo:acme/web OR is:private",
	// "NOT repo:acme/web".
	operator = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(or|not)(?:$|[^a-z0-9])`)
)

// searchScope is what a call's search text ties it to.
type searchScope struct {
	// repositories are the repositories its repo: qualifiers name.
	repositories []string
	// owners are the owners its org:, user: and owner: qualifiers name.
	owners []string
	// scoped tells whether a qualifier that is not negated restricts it.
	scoped bool
}

// searchTexts are the texts of a call GitHub reads as a search query: the
// words of gh search, and the values of --search.
func searchTexts(call *cli.Call) []string {
	texts := append([]string{}, call.Flags["--search"]...)
	if len(call.Command.Path) > 0 && call.Command.Path[0] == "search" {
		texts = append(texts, strings.Join(call.Args, " "))
	}
	return texts
}

// readScope reads the qualifiers of a call's search texts. An operator
// that could widen the query is refused: with an allowlist, a query is the
// conjunction of what it names.
func readScope(call *cli.Call) (searchScope, error) {
	var scope searchScope
	for _, text := range searchTexts(call) {
		if operator.MatchString(text) {
			return searchScope{}, cli.Refuse("the repositories are restricted in the settings: a search cannot use OR or NOT",
				errcode.CLIFlagValue, "flag", "--search")
		}
		for _, match := range qualifier.FindAllStringSubmatch(text, -1) {
			negated, name, value := match[1] == "-", strings.ToLower(match[2]), match[3]
			if name == "repo" {
				scope.repositories = append(scope.repositories, value)
			} else {
				scope.owners = append(scope.owners, value)
			}
			scope.scoped = scope.scoped || !negated
		}
	}
	return scope, nil
}

// checkSearch ties a search, or the list of an owner's repositories, to
// the allowlist: every repository its query names is allowed, and every
// owner it names (in the query, --owner or `repo list OWNER`) is allowed
// whole ("owner/*"). Listing repositories shows only their names, so an
// owner with an allowed repository is enough there. A search of issues or
// pull requests must be scoped: by --repo, --owner or a qualifier.
func checkSearch(call *cli.Call, named, allowed []string) error {
	scope, err := readScope(call)
	if err != nil {
		return err
	}
	for _, repository := range scope.repositories {
		if !ownerRepository.MatchString(repository) || !allowedRepo(repository, allowed) {
			return notAllowed(repository)
		}
	}
	owners := append(slices.Clone(call.Flags["--owner"]), scope.owners...)
	listing := false
	switch strings.Join(call.Command.Path, " ") {
	case "repo list":
		owners = append(owners, call.Args...)
		listing = true
	case "search repos":
		listing = true
	}
	for _, owner := range owners {
		if !allowedOwner(owner, allowed, listing) {
			return notAllowed(owner + "/*")
		}
	}
	if contentSearch(call) && len(named) == 0 && len(call.Flags["--owner"]) == 0 && !scope.scoped {
		return cli.Refuse("the repositories are restricted in the settings: give --repo OWNER/REPO, --owner or a repo: qualifier",
			errcode.GHRepoRequired)
	}
	return nil
}

// contentSearch tells whether a call searches issues or pull requests.
func contentSearch(call *cli.Call) bool {
	switch strings.Join(call.Command.Path, " ") {
	case "search issues", "search prs":
		return true
	default:
		return false
	}
}

// allowedOwner tells whether an owner is allowed: a pattern "owner/*",
// or, when listing repositories, a repository of that owner.
func allowedOwner(owner string, allowed []string, listing bool) bool {
	if !pathPart.MatchString(owner) {
		return false
	}
	for _, pattern := range allowed {
		patternOwner, name, _ := strings.Cut(pattern, "/")
		if strings.EqualFold(patternOwner, owner) && (name == "*" || listing) {
			return true
		}
	}
	return false
}
