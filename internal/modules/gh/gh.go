// Package gh is the GitHub CLI profile of the CLI runner (E13-2, F16-3,
// ADR 0099 restating ADR 0053): what the assistant may run of `gh`, by
// effect class.
//
// Signing in, secrets, extensions, aliases and gh's own configuration are
// forbidden. `gh api` reads with GET only: any other method (or fields
// without a method, which gh sends as POST) is a write, DELETE is
// destructive, a GraphQL call reads only when it queries, whatever its
// method, and the approval window shows the method and the path.
//
// gh reaches only the GitHub host of the settings (audit K-2): a
// repository is OWNER/REPO, an address is read and its host compared with
// the configured one, and neither GH_HOST nor --hostname reaches gh. An
// optional allowlist of repositories in the settings refuses any other
// repository, requires one when it is set, refuses a gh api call that
// cannot be tied to one, and keeps searches in it (search.go). gh's own
// sign-in is used as the user set it up:
// Kleia never reads its token.
package gh

import (
	"encoding/json"
	"time"

	"github.com/easycraft/kleia/internal/modules/cli"
)

// ID is the profile's id: the prefix of its tools (gh.read).
const ID = "gh"

// Config is the module's settings.
type Config struct {
	// Repos are the repositories the assistant may touch, as
	// "owner/name" or "owner/*"; empty: any.
	Repos []string `json:"repos,omitempty"`
	// Host is the GitHub host gh may reach: "github.com", or the host of
	// a GitHub Enterprise server; empty: "github.com".
	Host string `json:"host,omitempty"`
}

const configSchema = `{
  "type": "object",
  "properties": {
    "repos": {
      "type": "array",
      "items": {"type": "string", "pattern": "^[A-Za-z0-9_.-]+/([A-Za-z0-9_.-]+|\\*)$"},
      "description": "Repositories the assistant may touch (owner/name or owner/*). Empty: any."
    },
    "host": {
      "type": "string",
      "pattern": "^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$",
      "description": "The GitHub host gh may reach: github.com, or a GitHub Enterprise host. Empty: github.com."
    }
  },
  "additionalProperties": false
}`

// Flags shared by several subcommands.
var (
	repository = cli.Flag{Names: []string{"--repo", "-R"}, Value: true}
	jsonOut    = cli.Flag{Names: []string{"--json"}, Value: true}
	jq         = cli.Flag{Names: []string{"--jq", "-q"}, Value: true}
	template   = cli.Flag{Names: []string{"--template", "-t"}, Value: true}
	limit      = cli.Flag{Names: []string{"--limit", "-L"}, Value: true}
	state      = cli.Flag{Names: []string{"--state", "-s"}, Value: true, Values: []string{"open", "closed", "merged", "all"}}
	label      = cli.Flag{Names: []string{"--label", "-l"}, Value: true, Repeat: true}
	author     = cli.Flag{Names: []string{"--author", "-A"}, Value: true}
	assignee   = cli.Flag{Names: []string{"--assignee", "-a"}, Value: true}
	search     = cli.Flag{Names: []string{"--search", "-S"}, Value: true}
	base       = cli.Flag{Names: []string{"--base", "-B"}, Value: true}
	head       = cli.Flag{Names: []string{"--head", "-H"}, Value: true}
	comments   = cli.Flag{Names: []string{"--comments", "-c"}}
	title      = cli.Flag{Names: []string{"--title", "-t"}, Value: true}
	body       = cli.Flag{Names: []string{"--body", "-b"}, Value: true}
	bodyFile   = cli.Flag{Names: []string{"--body-file", "-F"}, Value: true, Kind: cli.PathIn}
)

func with(flags ...cli.Flag) []cli.Flag { return flags }

var (
	listFlags  = with(repository, jsonOut, jq, template, limit, state, label, author, assignee, search, base, head)
	viewFlags  = with(repository, jsonOut, jq, template, comments)
	writeFlags = with(repository, title, body, bodyFile, label,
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
			"GH_CONFIG_DIR", "LANG", "LC_ALL", "PATH", "SystemRoot", "TMPDIR", "TEMP", "TMP",
		},
		FixedEnv: []string{"GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GH_PAGER=", "PAGER=", "NO_COLOR=1", "GH_SPINNER_DISABLED=1"},
		Timeout:  60 * time.Second,
		Commands: []cli.Command{
			// Read.
			{Path: []string{"pr", "list"}, Effect: cli.Read, Flags: listFlags},
			{Path: []string{"pr", "view"}, Effect: cli.Read, Args: 1, Flags: viewFlags},
			{Path: []string{"pr", "diff"}, Effect: cli.Read, Args: 1, Flags: with(repository,
				cli.Flag{Names: []string{"--name-only"}}, cli.Flag{Names: []string{"--patch"}},
				cli.Flag{Names: []string{"--color"}, Value: true, Values: []string{"never", "always", "auto"}})},
			{Path: []string{"pr", "checks"}, Effect: cli.Read, Args: 1, Flags: with(repository, jsonOut, jq, template)},
			{Path: []string{"pr", "status"}, Effect: cli.Read, Flags: with(repository, jsonOut, jq, template)},
			{Path: []string{"issue", "list"}, Effect: cli.Read, Flags: listFlags},
			{Path: []string{"issue", "view"}, Effect: cli.Read, Args: 1, Flags: viewFlags},
			{Path: []string{"issue", "status"}, Effect: cli.Read, Flags: with(repository, jsonOut, jq, template)},
			{Path: []string{"repo", "view"}, Effect: cli.Read, Args: 1, Flags: with(jsonOut, jq, template)},
			{Path: []string{"repo", "list"}, Effect: cli.Read, Args: 1, Flags: with(jsonOut, jq, template, limit)},
			{Path: []string{"release", "list"}, Effect: cli.Read, Flags: with(repository, jsonOut, jq, template, limit)},
			{Path: []string{"release", "view"}, Effect: cli.Read, Args: 1, Flags: with(repository, jsonOut, jq, template)},
			{Path: []string{"run", "list"}, Effect: cli.Read, Flags: with(repository, jsonOut, jq, template, limit,
				cli.Flag{Names: []string{"--workflow", "-w"}, Value: true}, cli.Flag{Names: []string{"--branch", "-b"}, Value: true})},
			{Path: []string{"run", "view"}, Effect: cli.Read, Args: 1, Flags: with(repository, jsonOut, jq, template,
				cli.Flag{Names: []string{"--log-failed"}}, cli.Flag{Names: []string{"--verbose", "-v"}})},
			{Path: []string{"label", "list"}, Effect: cli.Read, Flags: with(repository, jsonOut, jq, template, limit)},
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
			{Path: []string{"issue", "comment"}, Effect: cli.Write, Args: 1, Flags: with(repository, body, bodyFile)},
			{Path: []string{"issue", "edit"}, Effect: cli.Write, Args: 1, Flags: editFlags()},
			{Path: []string{"issue", "reopen"}, Effect: cli.Write, Args: 1, Flags: with(repository,
				cli.Flag{Names: []string{"--comment", "-c"}, Value: true})},
			{Path: []string{"pr", "create"}, Effect: cli.Write, Flags: append(with(base, head,
				cli.Flag{Names: []string{"--draft", "-d"}}), writeFlags...)},
			{Path: []string{"pr", "comment"}, Effect: cli.Write, Args: 1, Flags: with(repository, body, bodyFile)},
			{Path: []string{"pr", "edit"}, Effect: cli.Write, Args: 1, Flags: editFlags()},
			{Path: []string{"pr", "ready"}, Effect: cli.Write, Args: 1, Flags: with(repository)},
			{Path: []string{"pr", "review"}, Effect: cli.Write, Args: 1, Flags: with(repository, body, bodyFile,
				cli.Flag{Names: []string{"--approve", "-a"}}, cli.Flag{Names: []string{"--comment", "-c"}},
				cli.Flag{Names: []string{"--request-changes", "-r"}})},
			{Path: []string{"label", "create"}, Effect: cli.Write, Args: 1, Flags: with(repository,
				cli.Flag{Names: []string{"--color", "-c"}, Value: true}, cli.Flag{Names: []string{"--description", "-d"}, Value: true})},
			// Destructive.
			{Path: []string{"pr", "merge"}, Effect: cli.Destructive, Args: 1, Flags: with(repository, body,
				cli.Flag{Names: []string{"--merge", "-m"}}, cli.Flag{Names: []string{"--squash", "-s"}},
				cli.Flag{Names: []string{"--rebase", "-r"}}, cli.Flag{Names: []string{"--delete-branch", "-d"}},
				cli.Flag{Names: []string{"--auto"}}, cli.Flag{Names: []string{"--subject", "-t"}, Value: true})},
			{Path: []string{"pr", "close"}, Effect: cli.Destructive, Args: 1, Flags: with(repository,
				cli.Flag{Names: []string{"--comment", "-c"}, Value: true}, cli.Flag{Names: []string{"--delete-branch", "-d"}})},
			{Path: []string{"issue", "close"}, Effect: cli.Destructive, Args: 1, Flags: with(repository,
				cli.Flag{Names: []string{"--comment", "-c"}, Value: true},
				cli.Flag{Names: []string{"--reason", "-r"}, Value: true, Values: []string{"completed", "not planned"}})},
			{Path: []string{"issue", "delete"}, Effect: cli.Destructive, Args: 1, Flags: with(repository, cli.Flag{Names: []string{"--yes"}})},
			{Path: []string{"release", "delete"}, Effect: cli.Destructive, Args: 1, Flags: with(repository, cli.Flag{Names: []string{"--yes", "-y"}})},
			{Path: []string{"repo", "delete"}, Effect: cli.Destructive, Args: 1, Flags: with(cli.Flag{Names: []string{"--yes"}})},
			{Path: []string{"repo", "archive"}, Effect: cli.Destructive, Args: 1, Flags: with(cli.Flag{Names: []string{"--yes", "-y"}})},
		},
		Forbidden: [][]string{{"auth"}, {"secret"}, {"extension"}, {"ext"}, {"alias"}, {"config"},
			{"ssh-key"}, {"gpg-key"}, {"variable"}, {"codespace"}, {"cs"}},
		ConfigSchema: json.RawMessage(configSchema), DefaultConfig: json.RawMessage(`{"repos": [], "host": "` + defaultHost + `"}`),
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
	return with(repository, title, body, bodyFile,
		cli.Flag{Names: []string{"--add-label"}, Value: true, Repeat: true},
		cli.Flag{Names: []string{"--remove-label"}, Value: true, Repeat: true},
		cli.Flag{Names: []string{"--add-assignee"}, Value: true, Repeat: true},
		cli.Flag{Names: []string{"--remove-assignee"}, Value: true, Repeat: true})
}
