package gh_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/gh"
	"github.com/easycraft/kleia/internal/ports"
)

type fakeRunner struct{ result ports.ProcessResult }

func (runner fakeRunner) Run(context.Context, ports.ProcessRequest) (ports.ProcessResult, error) {
	return runner.result, nil
}

type fakeLocator struct{}

func (fakeLocator) Locate(name string) (string, error) { return "/usr/bin/" + name, nil }

// toolWith is the tool of a class, on settings given as raw JSON.
func toolWith(t *testing.T, class cli.Effect, config json.RawMessage, result ports.ProcessResult) command.Handler {
	t.Helper()
	folder := t.TempDir()
	deps := cli.Deps{Runner: fakeRunner{result}, Locator: fakeLocator{}, Settings: func() ports.Settings {
		return ports.Settings{AllowedFolders: []string{folder}, Modules: map[string]ports.ModuleConfig{gh.ID: {Enabled: true, Config: config}}}
	}}
	for _, handler := range cli.Handlers(gh.Profile(), deps) {
		if handler.Spec().Name == cli.ToolName(gh.ID, class) {
			return handler
		}
	}
	t.Fatal("no tool")
	return nil
}

func tool(t *testing.T, class cli.Effect, config gh.Config) command.Handler {
	t.Helper()
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	return toolWith(t, class, raw, ports.ProcessResult{})
}

func run(t *testing.T, handler command.Handler, argv ...string) (map[string]string, error) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"args": argv})
	prepared, err := handler.(command.Preparer).Prepare(context.Background(), raw)
	return prepared.Details, err
}

func code(err error) errcode.Code {
	if coded, ok := errcode.As(err); ok {
		return coded.Code
	}
	return ""
}

// expect runs each argv and checks the code it ends with ("" : it runs).
func expect(t *testing.T, handler command.Handler, cases map[string]errcode.Code) {
	t.Helper()
	for argv, want := range cases {
		var arguments []string
		if err := json.Unmarshal([]byte(argv), &arguments); err != nil {
			t.Fatal(err)
		}
		if _, err := run(t, handler, arguments...); code(err) != want || (want == "" && err != nil) {
			t.Errorf("%s: %v, want %q", argv, err, want)
		}
	}
}

func TestProfileOffTheHostAndItsSettings(t *testing.T) {
	profile := gh.Profile()
	if slices.Contains(profile.Env, "GH_HOST") || slices.Contains(profile.Env, "GITHUB_TOKEN") || slices.Contains(profile.Env, "GH_TOKEN") {
		t.Errorf("gh's environment passes a host or a token: %v", profile.Env)
	}
	var schema, defaults map[string]any
	if json.Unmarshal(profile.ConfigSchema, &schema) != nil || json.Unmarshal(profile.DefaultConfig, &defaults) != nil {
		t.Fatalf("settings: %s %s", profile.ConfigSchema, profile.DefaultConfig)
	}
	if defaults["host"] != "github.com" {
		t.Errorf("default host %v", defaults["host"])
	}
	manifest := cli.Manifest(profile)
	if manifest.ID != gh.ID || !manifest.Privileged {
		t.Errorf("manifest %+v", manifest)
	}
}

func TestForbiddenSubcommands(t *testing.T) {
	read := tool(t, cli.Read, gh.Config{})
	for _, subcommand := range []string{"auth", "secret", "extension", "alias", "config", "codespace"} {
		if _, err := run(t, read, subcommand, "list"); code(err) != errcode.CLIForbiddenCommand {
			t.Errorf("%s: %v", subcommand, err)
		}
	}
}

func TestGraphQLQueryReadsMutationWrites(t *testing.T) {
	read := tool(t, cli.Read, gh.Config{})
	if _, err := run(t, read, "api", "graphql", "-f", "query={ viewer { login } }"); err != nil {
		t.Fatalf("a query reads: %v", err)
	}
	if _, err := run(t, read, "api", "graphql", "-f", "query=mutation { addStar }"); code(err) != errcode.CLIWrongEffect {
		t.Fatalf("a mutation writes: %v", err)
	}
	if _, err := run(t, read, "api", "graphql", "--input", "query.json"); code(err) == "" {
		t.Fatalf("an input file is not a known query: %v", err)
	}
}

func TestAPIMethodsAndDetails(t *testing.T) {
	write := tool(t, cli.Write, gh.Config{})
	details, err := run(t, write, "api", "repos/acme/web/issues", "-X", "PATCH", "-H", "Accept: application/json")
	if err != nil || details["method"] != "PATCH" || details["path"] != "repos/acme/web/issues" {
		t.Fatalf("%v %v", details, err)
	}
	if details, err := run(t, write, "api", "repos/acme/web/issues", "-f", "title=Broken"); err != nil || details["method"] != "POST" {
		t.Fatalf("fields without a method are a POST: %v %v", details, err)
	}
	destructive := tool(t, cli.Destructive, gh.Config{})
	if _, err := run(t, destructive, "api", "repos/acme/web/issues/1", "-X", "DELETE"); err != nil {
		t.Fatalf("DELETE destroys: %v", err)
	}
	expect(t, write, map[string]errcode.Code{
		`["api","repos/acme/web/issues","-F","body=@secret.txt"]`:     errcode.CLIFlagValue,
		`["api","repos/acme/web/issues","-H","Authorization: token"]`: errcode.CLIFlagValue,
		`["api","repos/acme/web","--hostname","evil.test"]`:           errcode.CLIFlagNotAllowed,
	})
}

func TestOnlyTheGitHubHost(t *testing.T) {
	expect(t, tool(t, cli.Read, gh.Config{}), map[string]errcode.Code{
		`["pr","list","--repo","acme/site"]`:                            "",
		`["pr","view","12"]`:                                            "",
		`["pr","view","feature/login"]`:                                 "",
		`["repo","view","https://github.com/acme/site"]`:                "",
		`["api","https://api.github.com/repos/acme/site/pulls"]`:        "",
		`["api","user"]`:                                                "",
		`["pr","list","--repo","github.com/acme/site"]`:                 errcode.GHHostRefused,
		`["repo","view","github.com/acme/site"]`:                        errcode.GHHostRefused,
		`["repo","view","git@evil.test:acme/site"]`:                     errcode.GHHostRefused,
		`["repo","view","acme"]`:                                        errcode.GHHostRefused,
		`["search","prs","x","--repo","evil.test/acme/site"]`:           errcode.GHHostRefused,
		`["pr","view","https://github.com:443/acme/site/pull/1"]`:       errcode.GHHostRefused,
		`["pr","view","ssh://github.com/acme/site/pull/1"]`:             errcode.GHHostRefused,
		`["pr","view","https://github.com.evil.test/acme/site/pull/1"]`: errcode.GHHostRefused,
		`["api","//evil.test/x"]`:                                       errcode.GHHostRefused,
		`["api","https://github.acme.corp/api/v3/user"]`:                errcode.GHHostRefused,
	})
}

func TestAnEnterpriseHost(t *testing.T) {
	expect(t, tool(t, cli.Read, gh.Config{Host: "GitHub.Acme.Corp"}), map[string]errcode.Code{
		`["repo","view","https://github.acme.corp/acme/site"]`:                             "",
		`["api","https://github.acme.corp/api/graphql","-f","query={ viewer { login } }"]`: "",
		`["api","https://api.github.com/repos/acme/site"]`:                                 errcode.GHHostRefused,
		`["issue","view","https://github.com/acme/site/issues/7"]`:                         errcode.GHHostRefused,
		`["repo","view","https://github.acme.corp:8443/acme/site"]`:                        errcode.GHHostRefused,
	})
}

func TestRepoAllowlist(t *testing.T) {
	expect(t, tool(t, cli.Read, gh.Config{Repos: []string{"acme/*", "me/site"}}), map[string]errcode.Code{
		`["pr","list","-R","ACME/web"]`:                            "",
		`["repo","view","me/site"]`:                                "",
		`["repo","view","https://github.com/me/site.git"]`:         "",
		`["api","repos/acme/web/pulls?state=open"]`:                "",
		`["search","repos","kleia"]`:                               "",
		`["search","issues","bug","--repo","acme/x"]`:              "",
		`["repo","view","other/x"]`:                                errcode.GHRepoNotAllowed,
		`["api","repos/other/x/pulls"]`:                            errcode.GHRepoNotAllowed,
		`["pr","list"]`:                                            errcode.GHRepoRequired,
		`["pr","view","12"]`:                                       errcode.GHRepoRequired,
		`["search","prs","x","--repo","o/x"]`:                      errcode.GHRepoNotAllowed,
		`["api","user"]`:                                           errcode.GHEndpointRefused,
		`["api","repos/acme/web/../../other/x/issues"]`:            errcode.GHEndpointRefused,
		`["api","repos/acme/web/%2e%2e/%2e%2e/other/x"]`:           errcode.GHEndpointRefused,
		`["api","repos/{owner}/{repo}/pulls"]`:                     errcode.GHEndpointRefused,
		`["api","https://api.github.com/repos/acme/web/pulls"]`:    errcode.GHEndpointRefused,
		`["pr","view","https://github.com/acme/web/pull/1/files"]`: "",
	})
}

func TestUnreadableSettingsRefuse(t *testing.T) {
	read := toolWith(t, cli.Read, json.RawMessage(`{"repos": "acme/site"}`), ports.ProcessResult{})
	if _, err := run(t, read, "pr", "list", "--repo", "acme/site"); err == nil || !strings.Contains(err.Error(), "settings") {
		t.Fatalf("%v", err)
	}
}

func TestNotSignedIn(t *testing.T) {
	handler := toolWith(t, cli.Read, nil, ports.ProcessResult{ExitCode: 4, Stderr: []byte("gh auth login")})
	raw, _ := json.Marshal(map[string]any{"args": []string{"pr", "list"}})
	output, err := handler.Run(context.Background(), raw)
	if code(err) != errcode.GHNotAuthenticated || output.Text != "" {
		t.Fatalf("%q %v", output.Text, err)
	}
	handler = toolWith(t, cli.Read, nil, ports.ProcessResult{ExitCode: 1, Stdout: []byte("no PR")})
	if output, err := handler.Run(context.Background(), raw); err != nil || output.Text == "" {
		t.Fatalf("%q %v", output.Text, err)
	}
}

// A GraphQL call is classed by its query whatever its method: a mutation
// sent with GET writes, on the graphql path or an address of it.
func TestGraphQLIsClassedByItsQueryWhateverTheMethod(t *testing.T) {
	expect(t, tool(t, cli.Read, gh.Config{}), map[string]errcode.Code{
		`["api","graphql","-X","GET","-f","query={ viewer { login } }"]`:                        "",
		`["api","graphql","-X","GET","-f","query=mutation { addStar }"]`:                        errcode.CLIWrongEffect,
		`["api","graphql","-X","GET"]`:                                                          errcode.CLIWrongEffect,
		`["api","graphql?query=mutation%7BaddStar%7D","-X","GET"]`:                              errcode.CLIWrongEffect,
		`["api","/graphql/","--method","GET","-f","query=MUTATION { addStar }"]`:                errcode.CLIWrongEffect,
		`["api","https://api.github.com/graphql","-X","GET","-f","query=mutation { addStar }"]`: errcode.CLIWrongEffect,
	})
	if _, err := run(t, tool(t, cli.Write, gh.Config{}), "api", "graphql", "-X", "GET", "-f", "query=mutation { addStar }"); err != nil {
		t.Fatalf("the write tool runs it: %v", err)
	}
}

// With an allowlist, a search reaches only what the list allows: its
// qualifiers, --owner and the owner of `repo list` are checked, and an
// issue or pull request search must be scoped.
func TestSearchesStayInTheAllowlist(t *testing.T) {
	expect(t, tool(t, cli.Read, gh.Config{Repos: []string{"acme/*", "me/site"}}), map[string]errcode.Code{
		`["search","issues","repo:acme/web token"]`:                             "",
		`["search","issues","token repo:acme/web -repo:acme/old"]`:              "",
		`["search","prs","bug","org:ACME"]`:                                     "",
		`["search","issues","bug","--owner","acme"]`:                            "",
		`["issue","list","-R","acme/web","--search","label:bug repo:me/site"]`:  "",
		`["search","repos","kleia","--owner","me"]`:                             "",
		`["repo","list","me"]`:                                                  "",
		`["repo","list","acme"]`:                                                "",
		`["repo","list"]`:                                                       "",
		`["search","issues","repo:secret-org/private token"]`:                   errcode.GHRepoNotAllowed,
		`["search","issues","token","REPO:secret-org/private"]`:                 errcode.GHRepoNotAllowed,
		`["search","issues","token","repo:\"secret-org/private\""]`:             errcode.GHRepoNotAllowed,
		`["search","issues","repo:acme/web -repo:secret-org/private"]`:          errcode.GHRepoNotAllowed,
		`["search","issues","repo:","secret-org/private"]`:                      errcode.GHRepoNotAllowed,
		`["search","issues","(repo:secret-org/private)"]`:                       errcode.GHRepoNotAllowed,
		`["search","issues","repo:secret-org"]`:                                 errcode.GHRepoNotAllowed,
		`["search","prs","x","--repo","acme/web","org:secret-org"]`:             errcode.GHRepoNotAllowed,
		`["search","prs","x","user:me"]`:                                        errcode.GHRepoNotAllowed,
		`["search","issues","x","--owner","me"]`:                                errcode.GHRepoNotAllowed,
		`["issue","list","-R","acme/web","--search","repo:secret-org/private"]`: errcode.GHRepoNotAllowed,
		`["pr","list","-R","acme/web","--search","Org:secret-org"]`:             errcode.GHRepoNotAllowed,
		`["search","repos","--owner","secret-org"]`:                             errcode.GHRepoNotAllowed,
		`["search","repos","kleia","org:secret-org"]`:                           errcode.GHRepoNotAllowed,
		`["repo","list","secret-org"]`:                                          errcode.GHRepoNotAllowed,
		`["search","issues","token"]`:                                           errcode.GHRepoRequired,
		`["search","prs","token -repo:acme/web"]`:                               errcode.GHRepoRequired,
		`["search","issues","repo:acme/web OR is:private"]`:                     errcode.CLIFlagValue,
		`["search","issues","token","NOT","repo:acme/web"]`:                     errcode.CLIFlagValue,
		`["issue","list","-R","acme/web","--search","bug OR label:x"]`:          errcode.CLIFlagValue,
	})
	expect(t, tool(t, cli.Read, gh.Config{}), map[string]errcode.Code{
		`["search","issues","repo:secret-org/private token OR x"]`: "",
		`["repo","list","secret-org"]`:                             "",
	})
}
