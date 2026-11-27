// Package gh is the GitHub CLI profile of the CLI runner (E13-2,
// ADR 0053): what the assistant may run of `gh`, by effect class.
//
// Signing in, secrets, extensions, aliases and gh's own configuration are
// forbidden. `gh api` reads with GET only: any other method (or fields
// without a method, which gh sends as POST) is a write, DELETE is
// destructive, and the approval window shows the method and the path. An
// optional allowlist of repositories in the settings refuses any other
// --repo, and requires one when it is set. gh's own sign-in is used as the
// user set it up: Kleia never reads its token.
package gh

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/ports"
)

// ID is the profile's id: the prefix of its tools (gh.read).
const ID = "gh"

// exitAuth is the status gh exits with when it is not signed in.
const exitAuth = 4

// Config is the module's settings.
type Config struct {
	// Repos are the repositories the assistant may touch, as
	// "owner/name" or "owner/*"; empty: any.
	Repos []string `json:"repos,omitempty"`
}

const configSchema = `{
  "type": "object",
  "properties": {
    "repos": {
      "type": "array",
      "items": {"type": "string", "pattern": "^[A-Za-z0-9_.-]+/([A-Za-z0-9_.-]+|\\*)$"},
      "description": "Repositories the assistant may touch (owner/name or owner/*). Empty: any."
    }
  },
  "additionalProperties": false
}`

// Flags shared by several subcommands.
var (
	repo     = cli.Flag{Names: []string{"--repo", "-R"}, Value: true}
	jsonOut  = cli.Flag{Names: []string{"--json"}, Value: true}
	jq       = cli.Flag{Names: []string{"--jq", "-q"}, Value: true}
	template = cli.Flag{Names: []string{"--template", "-t"}, Value: true}
	limit    = cli.Flag{Names: []string{"--limit", "-L"}, Value: true}
	state    = cli.Flag{Names: []string{"--state", "-s"}, Value: true, Values: []string{"open", "closed", "merged", "all"}}
	label    = cli.Flag{Names: []string{"--label", "-l"}, Value: true, Repeat: true}
	author   = cli.Flag{Names: []string{"--author", "-A"}, Value: true}
	assignee = cli.Flag{Names: []string{"--assignee", "-a"}, Value: true}
	search   = cli.Flag{Names: []string{"--search", "-S"}, Value: true}
	base     = cli.Flag{Names: []string{"--base", "-B"}, Value: true}
	head     = cli.Flag{Names: []string{"--head", "-H"}, Value: true}
	comments = cli.Flag{Names: []string{"--comments", "-c"}}
	title    = cli.Flag{Names: []string{"--title", "-t"}, Value: true}
	body     = cli.Flag{Names: []string{"--body", "-b"}, Value: true}
	bodyFile = cli.Flag{Names: []string{"--body-file", "-F"}, Value: true, Kind: cli.PathIn}
)

func with(flags ...cli.Flag) []cli.Flag { return flags }

var (
	listFlags  = with(repo, jsonOut, jq, template, limit, state, label, author, assignee, search, base, head)
	viewFlags  = with(repo, jsonOut, jq, template, comments)
	writeFlags = with(repo, title, body, bodyFile, label,
		cli.Flag{Names: []string{"--assignee", "-a"}, Value: true, Repeat: true},
		cli.Flag{Names: []string{"--milestone", "-m"}, Value: true})
)

// Profile is the gh profile.
func Profile() cli.Profile {
	return cli.Profile{
		ID: ID, Binary: "gh",
		Description: "GitHub CLI: read and manage GitHub pull requests, issues, repositories, releases and workflow runs.",
		Env: []string{
			"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME",
			"GH_CONFIG_DIR", "GH_HOST", "LANG", "LC_ALL", "PATH", "SystemRoot", "TMPDIR", "TEMP", "TMP",
		},
		FixedEnv: []string{"GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GH_PAGER=", "PAGER=", "NO_COLOR=1", "GH_SPINNER_DISABLED=1"},
		Timeout:  60 * time.Second,
		Commands: []cli.Command{
			// Read.
			{Path: []string{"pr", "list"}, Effect: cli.Read, Flags: listFlags},
			{Path: []string{"pr", "view"}, Effect: cli.Read, Args: 1, Flags: viewFlags},
			{Path: []string{"pr", "diff"}, Effect: cli.Read, Args: 1, Flags: with(repo,
				cli.Flag{Names: []string{"--name-only"}}, cli.Flag{Names: []string{"--patch"}},
				cli.Flag{Names: []string{"--color"}, Value: true, Values: []string{"never", "always", "auto"}})},
			{Path: []string{"pr", "checks"}, Effect: cli.Read, Args: 1, Flags: with(repo, jsonOut, jq, template)},
			{Path: []string{"pr", "status"}, Effect: cli.Read, Flags: with(repo, jsonOut, jq, template)},
			{Path: []string{"issue", "list"}, Effect: cli.Read, Flags: listFlags},
			{Path: []string{"issue", "view"}, Effect: cli.Read, Args: 1, Flags: viewFlags},
			{Path: []string{"issue", "status"}, Effect: cli.Read, Flags: with(repo, jsonOut, jq, template)},
			{Path: []string{"repo", "view"}, Effect: cli.Read, Args: 1, Flags: with(jsonOut, jq, template)},
			{Path: []string{"repo", "list"}, Effect: cli.Read, Args: 1, Flags: with(jsonOut, jq, template, limit)},
			{Path: []string{"release", "list"}, Effect: cli.Read, Flags: with(repo, jsonOut, jq, template, limit)},
			{Path: []string{"release", "view"}, Effect: cli.Read, Args: 1, Flags: with(repo, jsonOut, jq, template)},
			{Path: []string{"run", "list"}, Effect: cli.Read, Flags: with(repo, jsonOut, jq, template, limit,
				cli.Flag{Names: []string{"--workflow", "-w"}, Value: true}, cli.Flag{Names: []string{"--branch", "-b"}, Value: true})},
			{Path: []string{"run", "view"}, Effect: cli.Read, Args: 1, Flags: with(repo, jsonOut, jq, template,
				cli.Flag{Names: []string{"--log-failed"}}, cli.Flag{Names: []string{"--verbose", "-v"}})},
			{Path: []string{"label", "list"}, Effect: cli.Read, Flags: with(repo, jsonOut, jq, template, limit)},
			{Path: []string{"search", "issues"}, Effect: cli.Read, Args: -1, Flags: searchFlags()},
			{Path: []string{"search", "prs"}, Effect: cli.Read, Args: -1, Flags: searchFlags()},
			{Path: []string{"search", "repos"}, Effect: cli.Read, Args: -1, Flags: with(jsonOut, jq, template, limit,
				cli.Flag{Names: []string{"--owner"}, Value: true, Repeat: true})},
			{Path: []string{"api"}, Effect: cli.Read, Args: 1, Flags: with(jq, template,
				cli.Flag{Names: []string{"--method", "-X"}, Value: true, Values: []string{"GET", "POST", "PATCH", "PUT", "DELETE"}},
				cli.Flag{Names: []string{"--field", "-F"}, Value: true, Repeat: true},
				cli.Flag{Names: []string{"--raw-field", "-f"}, Value: true, Repeat: true},
				cli.Flag{Names: []string{"--header", "-H"}, Value: true, Repeat: true},
				cli.Flag{Names: []string{"--input"}, Value: true, Kind: cli.PathIn},
				cli.Flag{Names: []string{"--paginate"}}, cli.Flag{Names: []string{"--include", "-i"}},
				cli.Flag{Names: []string{"--silent"}})},
			// Write.
			{Path: []string{"issue", "create"}, Effect: cli.Write, Flags: writeFlags},
			{Path: []string{"issue", "comment"}, Effect: cli.Write, Args: 1, Flags: with(repo, body, bodyFile)},
			{Path: []string{"issue", "edit"}, Effect: cli.Write, Args: 1, Flags: editFlags()},
			{Path: []string{"issue", "reopen"}, Effect: cli.Write, Args: 1, Flags: with(repo,
				cli.Flag{Names: []string{"--comment", "-c"}, Value: true})},
			{Path: []string{"pr", "create"}, Effect: cli.Write, Flags: append(with(base, head,
				cli.Flag{Names: []string{"--draft", "-d"}}), writeFlags...)},
			{Path: []string{"pr", "comment"}, Effect: cli.Write, Args: 1, Flags: with(repo, body, bodyFile)},
			{Path: []string{"pr", "edit"}, Effect: cli.Write, Args: 1, Flags: editFlags()},
			{Path: []string{"pr", "ready"}, Effect: cli.Write, Args: 1, Flags: with(repo)},
			{Path: []string{"pr", "review"}, Effect: cli.Write, Args: 1, Flags: with(repo, body, bodyFile,
				cli.Flag{Names: []string{"--approve", "-a"}}, cli.Flag{Names: []string{"--comment", "-c"}},
				cli.Flag{Names: []string{"--request-changes", "-r"}})},
			{Path: []string{"label", "create"}, Effect: cli.Write, Args: 1, Flags: with(repo,
				cli.Flag{Names: []string{"--color", "-c"}, Value: true}, cli.Flag{Names: []string{"--description", "-d"}, Value: true})},
			// Destructive.
			{Path: []string{"pr", "merge"}, Effect: cli.Destructive, Args: 1, Flags: with(repo, body,
				cli.Flag{Names: []string{"--merge", "-m"}}, cli.Flag{Names: []string{"--squash", "-s"}},
				cli.Flag{Names: []string{"--rebase", "-r"}}, cli.Flag{Names: []string{"--delete-branch", "-d"}},
				cli.Flag{Names: []string{"--auto"}}, cli.Flag{Names: []string{"--subject", "-t"}, Value: true})},
			{Path: []string{"pr", "close"}, Effect: cli.Destructive, Args: 1, Flags: with(repo,
				cli.Flag{Names: []string{"--comment", "-c"}, Value: true}, cli.Flag{Names: []string{"--delete-branch", "-d"}})},
			{Path: []string{"issue", "close"}, Effect: cli.Destructive, Args: 1, Flags: with(repo,
				cli.Flag{Names: []string{"--comment", "-c"}, Value: true},
				cli.Flag{Names: []string{"--reason", "-r"}, Value: true, Values: []string{"completed", "not planned"}})},
			{Path: []string{"issue", "delete"}, Effect: cli.Destructive, Args: 1, Flags: with(repo, cli.Flag{Names: []string{"--yes"}})},
			{Path: []string{"release", "delete"}, Effect: cli.Destructive, Args: 1, Flags: with(repo, cli.Flag{Names: []string{"--yes", "-y"}})},
			{Path: []string{"repo", "delete"}, Effect: cli.Destructive, Args: 1, Flags: with(cli.Flag{Names: []string{"--yes"}})},
			{Path: []string{"repo", "archive"}, Effect: cli.Destructive, Args: 1, Flags: with(cli.Flag{Names: []string{"--yes", "-y"}})},
		},
		Forbidden: [][]string{{"auth"}, {"secret"}, {"extension"}, {"ext"}, {"alias"}, {"config"},
			{"ssh-key"}, {"gpg-key"}, {"variable"}, {"codespace"}, {"cs"}},
		ConfigSchema: json.RawMessage(configSchema), DefaultConfig: json.RawMessage(`{"repos": []}`),
		Refine:  refine,
		Inspect: inspect,
	}
}

func searchFlags() []cli.Flag {
	return with(jsonOut, jq, template, limit, state, label, author, assignee,
		cli.Flag{Names: []string{"--repo", "-R"}, Value: true, Repeat: true},
		cli.Flag{Names: []string{"--owner"}, Value: true, Repeat: true})
}

func editFlags() []cli.Flag {
	return with(repo, title, body, bodyFile,
		cli.Flag{Names: []string{"--add-label"}, Value: true, Repeat: true},
		cli.Flag{Names: []string{"--remove-label"}, Value: true, Repeat: true},
		cli.Flag{Names: []string{"--add-assignee"}, Value: true, Repeat: true},
		cli.Flag{Names: []string{"--remove-assignee"}, Value: true, Repeat: true})
}

// refine applies what the format cannot say: gh api's method, and the
// repositories of the settings.
func refine(call *cli.Call, raw json.RawMessage, _ *fsguard.Guard) error {
	if len(call.Command.Path) == 1 && call.Command.Path[0] == "api" {
		if err := refineAPI(call); err != nil {
			return err
		}
	}
	var cfg Config
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &cfg) // the settings were validated against the schema
	}
	return checkRepos(call, cfg.Repos)
}

// refineAPI classifies a gh api call by its method: GET reads, DELETE
// destroys, anything else writes. Fields without a method make gh send a
// POST. A GraphQL query reads, a mutation writes.
func refineAPI(call *cli.Call) error {
	endpoint := ""
	if len(call.Args) > 0 {
		endpoint = call.Args[0]
	}
	if strings.Contains(endpoint, "://") || strings.HasPrefix(endpoint, "//") {
		return cli.Refuse("gh api takes a path of the GitHub API, not an address", errcode.GHEndpointRefused, "endpoint", endpoint)
	}
	for _, f := range append(append([]string{}, call.Flags["--field"]...), call.Flags["--raw-field"]...) {
		if _, value, _ := strings.Cut(f, "="); strings.HasPrefix(value, "@") {
			return cli.Refuse("a field read from a file (@) is not allowed", errcode.CLIFlagValue, "flag", "--field")
		}
	}
	for _, h := range call.Flags["--header"] {
		name, _, _ := strings.Cut(h, ":")
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "accept", "x-github-api-version":
		default:
			return cli.Refuse("only the Accept and X-GitHub-Api-Version headers are allowed", errcode.CLIFlagValue, "flag", "--header")
		}
	}
	method := "GET"
	if m := call.Flags["--method"]; len(m) > 0 {
		method = m[0]
	} else if call.Has("--field") || call.Has("--raw-field") || call.Has("--input") {
		method = "POST"
	}
	switch {
	case method == "GET":
	case method == "DELETE":
		call.Raise(cli.Destructive)
	case endpoint == "graphql" && method == "POST" && graphQLQuery(call):
	default:
		call.Raise(cli.Write)
	}
	call.Details = map[string]string{"method": method, "path": endpoint}
	return nil
}

// graphQLQuery tells whether a GraphQL call only queries: its query field
// holds no mutation and no subscription.
func graphQLQuery(call *cli.Call) bool {
	if call.Has("--input") {
		return false
	}
	found := false
	for _, f := range append(append([]string{}, call.Flags["--field"]...), call.Flags["--raw-field"]...) {
		name, value, _ := strings.Cut(f, "=")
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

// checkRepos refuses a repository outside the allowlist, and a call that
// names none when the list is set (gh would take the folder's).
func checkRepos(call *cli.Call, allowed []string) error {
	if len(allowed) == 0 {
		return nil
	}
	var repos []string
	repos = append(repos, call.Flags["--repo"]...)
	switch strings.Join(call.Command.Path, " ") {
	case "repo view", "repo delete", "repo archive":
		repos = append(repos, call.Args...)
	case "api":
		if r, ok := apiRepo(call.Args); ok {
			repos = append(repos, r)
		}
	case "repo list", "search repos", "search issues", "search prs":
		// Not tied to one repository; the search's --repo, if any, is checked.
		for _, r := range repos {
			if !allowedRepo(r, allowed) {
				return notAllowed(r)
			}
		}
		return nil
	}
	if len(repos) == 0 && !global(call) {
		return cli.Refuse("the repositories are restricted in the settings: give --repo owner/name", errcode.GHRepoRequired)
	}
	for _, r := range repos {
		if !allowedRepo(r, allowed) {
			return notAllowed(r)
		}
	}
	return nil
}

// global tells whether a call is not tied to the folder's repository.
func global(call *cli.Call) bool {
	return strings.Join(call.Command.Path, " ") == "api" && !strings.HasPrefix(strings.TrimPrefix(argOr(call.Args), "/"), "repos/")
}

func argOr(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

// apiRepo is the repository of an API path: repos/{owner}/{repo}/…
func apiRepo(args []string) (string, bool) {
	parts := strings.Split(strings.TrimPrefix(argOr(args), "/"), "/")
	if len(parts) >= 3 && parts[0] == "repos" {
		return parts[1] + "/" + parts[2], true
	}
	return "", false
}

func allowedRepo(repo string, allowed []string) bool {
	repo = strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(repo), "github.com/"), ".git")
	for _, a := range allowed {
		if ok, _ := path.Match(strings.ToLower(a), repo); ok {
			return true
		}
	}
	return false
}

func notAllowed(repo string) error {
	return cli.Refuse(fmt.Sprintf("the repository %s is not in the allowed repositories of the settings", repo), errcode.GHRepoNotAllowed, "repo", repo)
}

// inspect turns gh's "not signed in" status into a code with its hint;
// gh's output is not passed on.
func inspect(res ports.ProcessResult) error {
	if res.ExitCode == exitAuth {
		return fmt.Errorf("gh is not signed in to GitHub: the user runs gh auth login in a terminal: %w", errcode.New(errcode.GHNotAuthenticated))
	}
	return nil
}
