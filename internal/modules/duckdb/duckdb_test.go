package duckdb

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/ports"
)

// fakeRunner answers --version with version and any query with res.
type fakeRunner struct {
	version string
	res     ports.ProcessResult
	err     error
	calls   [][]string
}

func (f *fakeRunner) Run(_ context.Context, req ports.ProcessRequest) (ports.ProcessResult, error) {
	f.calls = append(f.calls, req.Args)
	if f.err != nil {
		return ports.ProcessResult{}, f.err
	}
	if len(req.Args) > 0 && req.Args[len(req.Args)-1] == "--version" {
		return ports.ProcessResult{Stdout: []byte(f.version)}, nil
	}
	return f.res, nil
}

type locator struct{ err error }

func (l locator) Locate(string) (string, error) { return "/usr/bin/duckdb", l.err }

// folder is an allowed folder holding a.csv and a sub-folder.
func folder(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.csv"), []byte("x\n1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func tool(dir string, r ports.ProcessRunner, l ports.BinaryLocator) *Tool {
	settings := func() ports.Settings { return ports.Settings{AllowedFolders: []string{dir}} }
	h := Handlers(Deps{Deps: cli.Deps{Runner: r, Locator: l, Settings: settings}})
	return h[0].(*Tool)
}

func args(sql string, files ...string) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{"sql": sql, "files": files})
	return raw
}

func code(err error) errcode.Code {
	var e *errcode.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestPrepareShowsTheLockedCommandLine(t *testing.T) {
	dir := folder(t)
	prep, err := tool(dir, &fakeRunner{}, locator{}).Prepare(context.Background(), args("SELECT 'a'; ", "a.csv"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := prep.Details["command"]
	if want := `duckdb -bail -csv -init "<empty init file>"`; !strings.HasPrefix(cmd, want) {
		t.Errorf("command %q does not start with %q", cmd, want)
	}
	// The prelude and the SQL are shown quoted as Go quotes: on Windows the
	// window doubles the backslashes DuckDB gets single (see
	// TestArgvKeepsWindowsPathsAsTheyAre).
	for _, want := range []string{
		"SET autoinstall_known_extensions=false; SET autoload_known_extensions=false; SET allowed_paths=['a.csv', '" + filepath.Join(dir, "a.csv") + "']",
		"SET temp_directory='" + filepath.Join("<temporary folder>", "spill") + "'",
		"SET enable_external_access=false; SET lock_configuration=true;", `SELECT * FROM query('SELECT ''a''')`} {
		if shown := strings.Trim(strconv.Quote(want), `"`); !strings.Contains(cmd, shown) {
			t.Errorf("command %q lacks %q", cmd, shown)
		}
	}
	if prep.Details["folder"] != dir || prep.Details["effect"] != "read" {
		t.Errorf("details %v", prep.Details)
	}
}

// DuckDB's '…' strings take a backslash as it is: a Windows path reaches
// it with single backslashes, only its quotes doubled.
func TestArgvKeepsWindowsPathsAsTheyAre(t *testing.T) {
	q := query{sql: `SELECT '\n'`, paths: []string{`C:\Users\o'neil\a.csv`}}
	got := argv(q, `C:\Temp\kleia-duckdb-1`, `C:\Temp\kleia-duckdb-1\init.sql`)
	if got[3] != `C:\Temp\kleia-duckdb-1\init.sql` {
		t.Errorf("init file %q", got[3])
	}
	for _, want := range []string{`SET allowed_paths=['C:\Users\o''neil\a.csv']`, `SET temp_directory='C:\Temp\kleia-duckdb-1`} {
		if !strings.Contains(got[5], want) {
			t.Errorf("prelude %q lacks %q", got[5], want)
		}
	}
	if strings.Contains(got[5], `\\`) {
		t.Errorf("prelude %q doubles a backslash", got[5])
	}
	if want := `SELECT * FROM query('SELECT ''\n''')`; got[7] != want {
		t.Errorf("SQL %q, want %q", got[7], want)
	}
}

func TestRefusals(t *testing.T) {
	dir := folder(t)
	cases := map[string]struct {
		args json.RawMessage
		code errcode.Code
	}{
		"bad json":  {json.RawMessage(`[`), ""},
		"empty sql": {args(" ; ", "a.csv"), errcode.CommandInvalidArguments},
		"no file":   {args("SELECT 1"), errcode.DuckDBNoFile},
		"glob":      {args("SELECT 1", "*.csv"), errcode.CommandInvalidArguments},
		"folder":    {args("SELECT 1", "sub"), errcode.CommandInvalidArguments},
		"missing":   {args("SELECT 1", "b.csv"), errcode.FilesNotFound},
		"outside":   {args("SELECT 1", "../b.csv"), errcode.FilesOutsideFolders},
	}
	for name, c := range cases {
		r := &fakeRunner{}
		_, err := tool(dir, r, locator{}).Run(context.Background(), c.args)
		if !errors.Is(err, command.ErrInvalidArgs) || code(err) != c.code {
			t.Errorf("%s: %v, want invalid_args %q", name, err, c.code)
		}
		if len(r.calls) != 0 {
			t.Errorf("%s: duckdb ran", name)
		}
	}
}

func TestVersionIsCheckedOncePerBinary(t *testing.T) {
	dir := folder(t)
	r := &fakeRunner{version: "v1.5.0 abc\n", res: ports.ProcessResult{Stdout: []byte("x\n1\n")}}
	tl := tool(dir, r, locator{})
	for range 2 {
		out, err := tl.Run(context.Background(), args("SELECT 1", "a.csv"))
		if err != nil || !strings.Contains(out.Text, "x\n1\n") {
			t.Fatalf("%q %v", out.Text, err)
		}
	}
	if len(r.calls) != 3 || len(r.calls[0]) != 3 || r.calls[0][0] != "-init" {
		t.Errorf("calls %q, want one version check, after an empty init file, and two queries", r.calls)
	}
}

func TestAFailedVersionCheckIsCheckedAgain(t *testing.T) {
	dir := folder(t)
	r := &fakeRunner{version: "v1.1.3"}
	tl := tool(dir, r, locator{})
	for range 2 {
		if _, err := tl.Run(context.Background(), args("SELECT 1", "a.csv")); code(err) != errcode.DuckDBVersionUnsupported {
			t.Fatalf("%v", err)
		}
	}
	r.version = "v1.4.1"
	if _, err := tl.Run(context.Background(), args("SELECT 1", "a.csv")); err != nil {
		t.Fatalf("after the update: %v", err)
	}
	if len(r.calls) != 4 {
		t.Errorf("calls %q, want three version checks and one query", r.calls)
	}
}

func TestOnlyTheExcelOfThePreludeIsAMissingExtension(t *testing.T) {
	dir := folder(t)
	if err := os.WriteFile(filepath.Join(dir, "b.xlsx"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	missing := func(ext string) ports.ProcessResult {
		return ports.ProcessResult{ExitCode: 1, Stderr: []byte(`IO Error: Extension "/x/` + ext + `.duckdb_extension" not found.`)}
	}
	cases := []struct {
		file string
		res  ports.ProcessResult
		code errcode.Code
	}{
		{"b.xlsx", missing("excel"), errcode.DuckDBExtensionMissing},
		{"b.xlsx", missing("spatial"), ""},
		{"a.csv", missing("excel"), ""},
	}
	for _, c := range cases {
		out, err := tool(dir, &fakeRunner{version: "v1.4.1", res: c.res}, locator{}).Run(context.Background(), args("SELECT 1", c.file))
		if code(err) != c.code || c.code == "" && (err != nil || !strings.Contains(out.Text, "not found")) {
			t.Errorf("%s %s: %q %v, want %q", c.file, c.res.Stderr, out.Text, err, c.code)
		}
	}
}

func TestAllowedPathsHoldEveryFormOfADeclaredFile(t *testing.T) {
	dir := folder(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Skip("no symlink here")
	}
	tl := tool(link, &fakeRunner{}, locator{})
	q, err := tl.check(args("SELECT 1", "a.csv", filepath.Join(link, "a.csv"), "./sub/../a.csv"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a.csv", filepath.Join(dir, "a.csv"), filepath.Join(link, "a.csv"), "./sub/../a.csv"}
	if strings.Join(q.paths, "|") != strings.Join(want, "|") {
		t.Errorf("paths %q, want %q", q.paths, want)
	}
}

func TestUnreadableVersionIsUnsupported(t *testing.T) {
	dir := folder(t)
	_, err := tool(dir, &fakeRunner{version: "duckdb"}, locator{}).Run(context.Background(), args("SELECT 1", "a.csv"))
	var e *errcode.Error
	if !errors.As(err, &e) || e.Code != errcode.DuckDBVersionUnsupported || e.Params["found"] != "unknown" || e.Params["min"] != MinVersion {
		t.Errorf("%v", err)
	}
}

func TestRunFailures(t *testing.T) {
	dir := folder(t)
	if _, err := tool(dir, &fakeRunner{err: ports.ErrProcessStart}, locator{}).Run(context.Background(), args("SELECT 1", "a.csv")); code(err) != errcode.CLIProcessFailed {
		t.Errorf("start: %v", err)
	}
	if _, err := tool(dir, &fakeRunner{}, locator{err: ports.ErrBinaryMissing}).Run(context.Background(), args("SELECT 1", "a.csv")); code(err) != errcode.CLIBinaryMissing {
		t.Errorf("missing: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := tool(dir, &fakeRunner{err: context.Canceled}, locator{}).Run(ctx, args("SELECT 1", "a.csv")); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestASQLErrorIsAResult(t *testing.T) {
	dir := folder(t)
	r := &fakeRunner{version: "v1.4.1", res: ports.ProcessResult{ExitCode: 1, Stderr: []byte("Binder Error: no column y")}}
	out, err := tool(dir, r, locator{}).Run(context.Background(), args("SELECT y", "a.csv"))
	if err != nil || !strings.Contains(out.Text, "Binder Error") {
		t.Errorf("%q %v", out.Text, err)
	}
}

func TestMissingExtension(t *testing.T) {
	cases := map[string]string{
		`IO Error: Extension "C:\Users\me\.duckdb\extensions\v1.4.1\windows_amd64\excel.duckdb_extension" not found.`: "excel",
		`Install it first using "INSTALL spatial".`: "spatial",
		`Binder Error: no column y`:                 "",
	}
	for stderr, want := range cases {
		if got := missingExtension(stderr); got != want {
			t.Errorf("%q: %q, want %q", stderr, got, want)
		}
	}
}

func TestVersions(t *testing.T) {
	if parseVersion("v1.4.1 b390a7c376") != "1.4.1" || parseVersion("") != "" {
		t.Error("parseVersion")
	}
	for _, c := range []struct {
		a, b string
		want bool
	}{{"1.1.3", "1.4.1", true}, {"1.4.1", "1.4.1", false}, {"2.0.0", "1.4.1", false}, {"1.4.0", "1.4.1", true}} {
		if older(c.a, c.b) != c.want {
			t.Errorf("older(%s, %s) != %v", c.a, c.b, c.want)
		}
	}
}

func TestManifestIsPrivilegedAndQueriesRunOnTheirOwn(t *testing.T) {
	m := Manifest()
	if m.ID != ID || !m.Privileged || len(m.Programs) != 1 || m.Programs[0] != "duckdb" {
		t.Errorf("%+v", m)
	}
	if d := Defaults(); len(d) != 1 || d[0].Pattern != QueryName || d[0].Level != ports.LevelAuto {
		t.Errorf("%+v", d)
	}
	tl := tool(t.TempDir(), nil, nil)
	if e := tl.Effects(); e.Impact != command.ReadOnly || e.Output != command.Untrusted {
		t.Errorf("%+v", e)
	}
	if !json.Valid(tl.Spec().InputSchema) {
		t.Error("schema")
	}
}
