package gh

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/ports"
)

// defaultHost is the GitHub host when the settings name none.
const defaultHost = "github.com"

// exitAuth is the status gh exits with when it is not signed in.
const exitAuth = 4

var (
	// ownerRepository is a repository as gh takes it on the host of the
	// settings: OWNER/REPO, nothing before, nothing after.
	ownerRepository = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	// pathPart is an owner or a repository in the path of an address.
	pathPart = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

// host is the GitHub host of the settings, in lower case.
func (config Config) host() string {
	if host := strings.ToLower(strings.TrimSpace(config.Host)); host != "" {
		return host
	}
	return defaultHost
}

// apiHosts are the hosts of the GitHub API of the settings' host: GitHub's
// own API host, or the GitHub Enterprise host itself (/api/v3, /api/graphql).
func (config Config) apiHosts() []string {
	if host := config.host(); host != defaultHost {
		return []string{host}
	}
	return []string{"api." + defaultHost, defaultHost}
}

// refine applies what the format cannot say: the host every repository
// and address must be on, gh api's method, and the repositories of the
// settings.
func refine(call *cli.Call, raw json.RawMessage) error {
	var config Config
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &config); err != nil {
			return fmt.Errorf("gh: the settings cannot be read: %w", err)
		}
	}
	// gh reaches the host of the settings, never one of Kleia's
	// environment: without GH_HOST it would send OWNER/REPO to github.com
	// even when a GitHub Enterprise host is set.
	call.Env = append(call.Env, "GH_HOST="+config.host())
	if isAPI(call) {
		if err := refineAPI(call); err != nil {
			return err
		}
		return checkEndpoint(argument(call.Args), config)
	}
	named, err := repositories(call, config.host())
	if err != nil {
		return err
	}
	return checkRepos(call, named, config.Repos)
}

func isAPI(call *cli.Call) bool {
	return len(call.Command.Path) == 1 && call.Command.Path[0] == "api"
}

// repositories are the repositories a call names, each checked to be on
// the host: its --repo values, the repository of `repo view`, and the
// repository of a pull request's or an issue's address.
func repositories(call *cli.Call, host string) ([]string, error) {
	var named []string
	add := func(repository string, err error) error {
		if repository != "" {
			named = append(named, repository)
		}
		return err
	}
	for _, value := range call.Flags["--repo"] {
		if err := add(repositoryOf(value, host)); err != nil {
			return nil, err
		}
	}
	switch subcommand := call.Command.Path; {
	case slices.Equal(subcommand, []string{"repo", "view"}), slices.Equal(subcommand, []string{"repo", "delete"}),
		slices.Equal(subcommand, []string{"repo", "archive"}):
		for _, value := range call.Args {
			if err := add(repositoryOf(value, host)); err != nil {
				return nil, err
			}
		}
	case subcommand[0] == "pr", subcommand[0] == "issue":
		for _, value := range call.Args {
			if err := add(referenceRepository(value, host)); err != nil {
				return nil, err
			}
		}
	}
	return named, nil
}

// repositoryOf checks a repository value (--repo, `repo view`): OWNER/REPO,
// or the address of a repository on the host. Anything else, a HOST/
// prefix among them, is refused.
func repositoryOf(value, host string) (string, error) {
	if ownerRepository.MatchString(value) {
		return value, nil
	}
	if !isAddress(value) {
		return "", hostRefused(value, host)
	}
	address, err := addressOn(value, host, []string{host})
	if err != nil {
		return "", err
	}
	return addressRepository(address), nil
}

// referenceRepository checks a pull request or an issue argument: a
// number or a branch names no repository, an address must be on the host
// and names its repository.
func referenceRepository(value, host string) (string, error) {
	if !isAddress(value) {
		return "", nil
	}
	address, err := addressOn(value, host, []string{host})
	if err != nil {
		return "", err
	}
	return addressRepository(address), nil
}

// isAddress tells whether gh would take a value as an address rather
// than a name.
func isAddress(value string) bool {
	lower := strings.ToLower(value)
	return strings.Contains(value, "://") || strings.HasPrefix(value, "//") ||
		strings.HasPrefix(lower, "http:") || strings.HasPrefix(lower, "https:")
}

// addressOn parses an address and checks it is on one of the hosts: http
// or https, no user information (github.com:443@evil.test), no port, the
// host compared without regard to case.
func addressOn(value, host string, hosts []string) (*url.URL, error) {
	address, err := url.Parse(value)
	if err != nil || address.User != nil || address.Port() != "" ||
		(address.Scheme != "https" && address.Scheme != "http") ||
		!slices.Contains(hosts, strings.ToLower(address.Hostname())) {
		return nil, hostRefused(value, host)
	}
	return address, nil
}

// addressRepository is the OWNER/REPO an address's path starts with, or
// "" when it names none.
func addressRepository(address *url.URL) string {
	parts := strings.Split(strings.Trim(address.Path, "/"), "/")
	if len(parts) < 2 || !pathPart.MatchString(parts[0]) || !pathPart.MatchString(parts[1]) {
		return ""
	}
	return parts[0] + "/" + strings.TrimSuffix(parts[1], ".git")
}

// checkEndpoint checks gh api's endpoint. An address must be on the API
// of the host. With an allowlist, only a path repos/OWNER/REPO/… of an
// allowed repository runs: an address, repositories/…, graphql and any
// other path cannot be tied to one.
func checkEndpoint(endpoint string, config Config) error {
	tied := ""
	if isAddress(endpoint) {
		if _, err := addressOn(endpoint, config.host(), config.apiHosts()); err != nil {
			return err
		}
	} else {
		tied = endpointRepository(endpoint)
	}
	if len(config.Repos) == 0 {
		return nil
	}
	if tied == "" {
		return cli.Refuse(fmt.Sprintf("the repositories are restricted in the settings: gh api %s is not tied to one; use repos/OWNER/REPO/…", endpoint),
			errcode.GHEndpointRefused, "endpoint", endpoint)
	}
	if !allowedRepo(tied, config.Repos) {
		return notAllowed(tied)
	}
	return nil
}

// endpointRepository is the repository of an API path repos/OWNER/REPO/…,
// or "" when the path is not tied to one, or could step out of it.
func endpointRepository(endpoint string) string {
	endpointPath, _, _ := strings.Cut(strings.TrimPrefix(endpoint, "/"), "?")
	if strings.Contains(endpointPath, "%") {
		return ""
	}
	parts := strings.Split(endpointPath, "/")
	if slices.Contains(parts, "..") || slices.Contains(parts, ".") {
		return ""
	}
	if len(parts) < 3 || parts[0] != "repos" || !pathPart.MatchString(parts[1]) || !pathPart.MatchString(parts[2]) {
		return ""
	}
	return parts[1] + "/" + parts[2]
}

// refineAPI classifies a gh api call by its method: GET reads, DELETE
// destroys, anything else writes. Fields without a method make gh send a
// POST. A GraphQL call reads only when its query field is a query, whatever
// its method; anything else writes.
func refineAPI(call *cli.Call) error {
	endpoint := argument(call.Args)
	for _, field := range fields(call) {
		if _, value, _ := strings.Cut(field, "="); strings.HasPrefix(value, "@") {
			return cli.Refuse("a field read from a file (@) is not allowed", errcode.CLIFlagValue, "flag", "--field")
		}
	}
	for _, header := range call.Flags["--header"] {
		name, _, _ := strings.Cut(header, ":")
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "accept", "x-github-api-version":
		default:
			return cli.Refuse("only the Accept and X-GitHub-Api-Version headers are allowed", errcode.CLIFlagValue, "flag", "--header")
		}
	}
	method := "GET"
	if methods := call.Flags["--method"]; len(methods) > 0 {
		method = methods[0]
	} else if call.Has("--field") || call.Has("--raw-field") || call.Has("--input") {
		method = "POST"
	}
	switch {
	case method == "DELETE":
		call.Raise(cli.Destructive)
	case isGraphQL(endpoint):
		// A GraphQL call is what its query does, whatever the method: a
		// mutation sent with -X GET still writes.
		if !graphQLQuery(call) {
			call.Raise(cli.Write)
		}
	case method == "GET":
	default:
		call.Raise(cli.Write)
	}
	call.Details = map[string]string{"method": method, "path": endpoint}
	return nil
}

// isGraphQL tells whether gh api's endpoint is GitHub's GraphQL API:
// "graphql", or an address or a path ending in /graphql (/api/graphql of a
// GitHub Enterprise host).
func isGraphQL(endpoint string) bool {
	endpointPath, _, _ := strings.Cut(strings.ToLower(endpoint), "?")
	endpointPath, _, _ = strings.Cut(endpointPath, "#")
	endpointPath = strings.TrimRight(endpointPath, "/")
	return endpointPath == "graphql" || strings.HasSuffix(endpointPath, "/graphql")
}

// fields are the values of --field and --raw-field, in that order.
func fields(call *cli.Call) []string {
	return append(slices.Clone(call.Flags["--field"]), call.Flags["--raw-field"]...)
}

// graphQLQuery tells whether a GraphQL call only queries: its query field
// holds no mutation and no subscription.
func graphQLQuery(call *cli.Call) bool {
	if call.Has("--input") {
		return false
	}
	found := false
	for _, field := range fields(call) {
		name, value, _ := strings.Cut(field, "=")
		if name != "query" {
			continue
		}
		found = true
		lower := strings.ToLower(value)
		if strings.Contains(lower, "mutation") || strings.Contains(lower, "subscription") {
			return false
		}
	}
	return found
}

// checkRepos refuses a repository outside the allowlist, a search that
// reaches beyond it, and a call that names none when the list is set (gh
// would take the folder's).
func checkRepos(call *cli.Call, named, allowed []string) error {
	if len(allowed) == 0 {
		return nil
	}
	if err := checkSearch(call, named, allowed); err != nil {
		return err
	}
	for _, repository := range named {
		if !allowedRepo(repository, allowed) {
			return notAllowed(repository)
		}
	}
	if len(named) == 0 && !unbound(call) {
		return cli.Refuse("the repositories are restricted in the settings: give --repo OWNER/REPO", errcode.GHRepoRequired)
	}
	return nil
}

// unbound tells whether a call is not tied to the folder's repository:
// listing an owner's repositories, searching.
func unbound(call *cli.Call) bool {
	switch strings.Join(call.Command.Path, " ") {
	case "repo list", "search repos", "search issues", "search prs":
		return true
	default:
		return false
	}
}

func argument(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

func allowedRepo(repository string, allowed []string) bool {
	repository = strings.ToLower(repository)
	for _, pattern := range allowed {
		if matched, _ := path.Match(strings.ToLower(pattern), repository); matched {
			return true
		}
	}
	return false
}

func notAllowed(repository string) error {
	return cli.Refuse(fmt.Sprintf("the repository %s is not in the allowed repositories of the settings", repository),
		errcode.GHRepoNotAllowed, "repo", repository)
}

func hostRefused(value, host string) error {
	return cli.Refuse(fmt.Sprintf("%s is not on the GitHub host %s: a repository is OWNER/REPO, an address is on %s", value, host, host),
		errcode.GHHostRefused, "value", value, "host", host)
}

// inspect turns gh's "not signed in" status into a code with its hint;
// gh's output is not passed on.
func inspect(result ports.ProcessResult) error {
	if result.ExitCode == exitAuth {
		return fmt.Errorf("gh is not signed in to GitHub: the user runs gh auth login in a terminal: %w", errcode.New(errcode.GHNotAuthenticated))
	}
	return nil
}
