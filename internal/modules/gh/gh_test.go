package gh_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/gh"
	"github.com/easycraft/kleia/internal/ports"
)

type runner struct{ res ports.ProcessResult }

func (r runner) Run(context.Context, ports.ProcessRequest) (ports.ProcessResult, error) {
	return r.res, nil
}

type locator struct{}

func (locator) Locate(n string) (string, error) { return "/usr/bin/" + n, nil }

func tool(t *testing.T, class cli.Effect, repos []string, res ports.ProcessResult) command.Handler {
	t.Helper()
	dir := t.TempDir()
	cfg, _ := json.Marshal(gh.Config{Repos: repos})
	d := cli.Deps{Runner: runner{res}, Locator: locator{}, Settings: func() ports.Settings {
		return ports.Settings{AllowedFolders: []string{dir}, Modules: map[string]ports.ModuleConfig{gh.ID: {Enabled: true, Config: cfg}}}
	}}
	for _, h := range cli.Handlers(gh.Profile(), d) {
		if h.Spec().Name == cli.ToolName(gh.ID, class) {
			return h
		}
	}
	t.Fatal("no tool")
	return nil
}

func run(t *testing.T, h command.Handler, argv ...string) (map[string]string, error) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"args": argv})
	prep, err := h.(command.Preparer).Prepare(context.Background(), raw)
	return prep.Details, err
}

func code(err error) errcode.Code {
	if c, ok := errcode.As(err); ok {
		return c.Code
	}
	return ""
}

func TestGraphQLQueryReadsMutationWrites(t *testing.T) {
	read := tool(t, cli.Read, nil, ports.ProcessResult{})
	if _, err := run(t, read, "api", "graphql", "-f", "query={ viewer { login } }"); err != nil {
		t.Fatalf("a query reads: %v", err)
	}
	if _, err := run(t, read, "api", "graphql", "-f", "query=mutation { addStar }"); code(err) != errcode.CLIWrongEffect {
		t.Fatalf("a mutation writes: %v", err)
	}
	if _, err := run(t, read, "api", "graphql", "--input", "q.json"); code(err) == "" {
		t.Fatalf("an input file is not a known query: %v", err)
	}
}

func TestAPIDetailsAndMethods(t *testing.T) {
	w := tool(t, cli.Write, nil, ports.ProcessResult{})
	d, err := run(t, w, "api", "repos/a/b/issues", "-X", "PATCH", "-H", "Accept: application/json")
	if err != nil || d["method"] != "PATCH" || d["path"] != "repos/a/b/issues" {
		t.Fatalf("%v %v", d, err)
	}
	if _, err := run(t, w, "api", "//evil.test/x", "-X", "POST"); code(err) != errcode.GHEndpointRefused {
		t.Fatalf("%v", err)
	}
}

func TestRepoAllowlist(t *testing.T) {
	read := tool(t, cli.Read, []string{"acme/*", "me/site"}, ports.ProcessResult{})
	for _, ok := range [][]string{
		{"pr", "list", "-R", "ACME/web"},
		{"repo", "view", "me/site"},
		{"api", "repos/acme/web/pulls"},
		{"api", "user"},
		{"search", "repos", "kleia"},
		{"search", "issues", "bug", "--repo", "acme/x"},
	} {
		if _, err := run(t, read, ok...); err != nil {
			t.Errorf("%v: %v", ok, err)
		}
	}
	for argv, want := range map[string]errcode.Code{
		`["repo","view","other/x"]`:           errcode.GHRepoNotAllowed,
		`["api","repos/other/x/pulls"]`:       errcode.GHRepoNotAllowed,
		`["pr","list"]`:                       errcode.GHRepoRequired,
		`["search","prs","x","--repo","o/x"]`: errcode.GHRepoNotAllowed,
	} {
		var a []string
		_ = json.Unmarshal([]byte(argv), &a)
		if _, err := run(t, read, a...); code(err) != want {
			t.Errorf("%s: %v, want %s", argv, err, want)
		}
	}
}

func TestNotSignedIn(t *testing.T) {
	h := tool(t, cli.Read, nil, ports.ProcessResult{ExitCode: 4, Stderr: []byte("gh auth login")})
	raw, _ := json.Marshal(map[string]any{"args": []string{"pr", "list"}})
	out, err := h.Run(context.Background(), raw)
	if code(err) != errcode.GHNotAuthenticated || out.Text != "" {
		t.Fatalf("%q %v", out.Text, err)
	}
	h = tool(t, cli.Read, nil, ports.ProcessResult{ExitCode: 1, Stdout: []byte("no PR")})
	if out, err := h.Run(context.Background(), raw); err != nil || out.Text == "" {
		t.Fatalf("%q %v", out.Text, err)
	}
}

func TestTheProfileIsWellFormed(t *testing.T) {
	if err := cli.Check(gh.Profile()); err != nil {
		t.Fatal(err)
	}
}
