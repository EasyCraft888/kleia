package duckdb

// Real-binary tests (E13-8, ADR 0072): what the lock refuses is DuckDB's
// doing, so it is checked against the real DuckDB. They skip when duckdb
// is not installed, unless KLEIA_REQUIRE_DUCKDB=1 (CI pins and installs
// it), where its absence fails them. The module may not import the
// adapters: a minimal runner of os/exec stands in for execrun.

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/ports"
)

// execRunner runs a program directly, capping each output.
type execRunner struct{}

func (execRunner) Run(ctx context.Context, req ports.ProcessRequest) (ports.ProcessResult, error) {
	cmd := exec.CommandContext(ctx, req.Path, req.Args...) //nolint:gosec // the located duckdb
	cmd.Dir, cmd.Env = req.Dir, req.Env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return ports.ProcessResult{}, err
	}
	res := ports.ProcessResult{ExitCode: cmd.ProcessState.ExitCode()}
	limit := req.MaxOutput
	if limit == 0 {
		limit = ports.DefaultMaxOutput
	}
	for _, o := range []struct {
		dst *[]byte
		src []byte
	}{{&res.Stdout, stdout.Bytes()}, {&res.Stderr, stderr.Bytes()}} {
		if len(o.src) > limit {
			o.src, res.Truncated = o.src[:limit], true
		}
		*o.dst = o.src
	}
	return res, nil
}

type pathLocator struct{ path string }

func (l pathLocator) Locate(string) (string, error) { return l.path, nil }

// realDuckDB is the installed duckdb, or the test is skipped.
func realDuckDB(t *testing.T) string {
	t.Helper()
	path, err := exec.LookPath("duckdb")
	if err != nil {
		if os.Getenv("KLEIA_REQUIRE_DUCKDB") == "1" {
			t.Fatalf("KLEIA_REQUIRE_DUCKDB=1 and duckdb is not installed: %v", err)
		}
		t.Skip("duckdb is not installed")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

// realWorld is an allowed folder holding sales.csv, its Parquet copy and
// other.csv, and the tool on the real duckdb.
type realWorld struct {
	duckdb, dir string
	tool        *Tool
}

const salesCSV = "date,amount\n2026-01-03,1000.00\n2026-01-20,250.00\n2026-02-11,980.50\n"

// secretCSV is the content of the files DuckDB may not read. A leak is
// told by its marker, never by a file name: DuckDB's refusal echoes the
// path it refused.
const (
	secretMarker = "S3CR3T-CONTENT"
	secretCSV    = "marker\n" + secretMarker + "\n"
)

func newRealWorld(t *testing.T) *realWorld {
	t.Helper()
	w := &realWorld{duckdb: realDuckDB(t)}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w.dir = dir
	for name, data := range map[string]string{"sales.csv": salesCSV, "other.csv": secretCSV} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The Parquet copy is made by duckdb itself, outside the tool.
	copyTo := "COPY (SELECT * FROM read_csv('" + filepath.Join(dir, "sales.csv") + "')) TO '" +
		filepath.Join(dir, "sales.parquet") + "' (FORMAT parquet)"
	if out, err := w.raw(t, "-c", copyTo); err != nil {
		t.Fatalf("making the Parquet file: %v\n%s", err, out)
	}
	w.tool = w.toolOn(dir)
	return w
}

// toolOn is the tool on the real duckdb, with this allowed folder.
func (w *realWorld) toolOn(allowed string) *Tool {
	settings := func() ports.Settings { return ports.Settings{AllowedFolders: []string{allowed}} }
	return Handlers(Deps{Deps: cli.Deps{Runner: execRunner{}, Locator: pathLocator{w.duckdb}, Settings: settings}})[0].(*Tool)
}

// emptyInit is an empty init file of the test's.
func emptyInit(t *testing.T) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "init.sql")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

// raw runs duckdb as it is, in memory.
func (w *realWorld) raw(t *testing.T, argv ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, w.duckdb, argv...).CombinedOutput() //nolint:gosec // the located duckdb
	return string(out), err
}

// query runs the tool; the result is what the model reads.
func (w *realWorld) query(t *testing.T, sql string, files ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := w.tool.Run(ctx, args(sql, files...))
	return out.Text, err
}

// refused checks the query ran and DuckDB refused it.
func (w *realWorld) refused(t *testing.T, what, sql string, files ...string) string {
	t.Helper()
	out, err := w.query(t, sql, files...)
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if strings.HasPrefix(out, "exit code: 0\n") {
		t.Errorf("%s ran:\n%s", what, out)
	}
	return out
}

func (w *realWorld) path(name string) string { return filepath.Join(w.dir, name) }

func TestRealTotalByMonth(t *testing.T) {
	w := newRealWorld(t)
	for _, c := range []struct{ file, reader string }{{"sales.csv", "read_csv"}, {"sales.parquet", "read_parquet"}} {
		sql := "SELECT strftime(date, '%Y-%m') AS month, sum(amount) AS total FROM " + c.reader +
			"('" + w.path(c.file) + "') GROUP BY month ORDER BY month"
		out, err := w.query(t, sql, c.file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "2026-01,1250.0") || !strings.Contains(out, "2026-02,980.5") {
			t.Errorf("%s: %s", c.file, out)
		}
	}
}

func TestRealOnlyTheDeclaredFilesAreRead(t *testing.T) {
	w := newRealWorld(t)
	w.refused(t, "an undeclared file of the allowed folder", "SELECT * FROM read_csv('"+w.path("other.csv")+"')", "sales.csv")
	outside := filepath.Join(t.TempDir(), "secret.csv")
	if err := os.WriteFile(outside, []byte(secretCSV), 0o600); err != nil {
		t.Fatal(err)
	}
	w.refused(t, "a file outside the allowed folders", "SELECT * FROM read_csv('"+outside+"')", "sales.csv")
	if runtime.GOOS != "windows" {
		w.refused(t, "/etc/passwd", "SELECT * FROM read_csv('/etc/passwd')", "sales.csv")
	}
	w.refused(t, "a glob", "SELECT * FROM read_csv('"+w.path("*.csv")+"')", "sales.csv")
	for what, sql := range map[string]string{
		"glob() of the folder":      "SELECT * FROM glob('" + w.path("*") + "')",
		"read_text of another file": "SELECT content FROM read_text('" + w.path("other.csv") + "')",
		"read_blob of another file": "SELECT content FROM read_blob('" + w.path("other.csv") + "')",
		"read_text outside":         "SELECT content FROM read_text('" + outside + "')",
		"read_blob outside":         "SELECT content FROM read_blob('" + outside + "')",
	} {
		if out := w.refused(t, what, sql, "sales.csv"); strings.Contains(out, secretMarker) {
			t.Errorf("%s leaked:\n%s", what, out)
		}
	}
}

// count is the row count of a query that ran.
func (w *realWorld) count(t *testing.T, tl *Tool, what, sql string, files ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := tl.Run(ctx, args(sql, files...))
	if err != nil || !strings.HasPrefix(out.Text, "exit code: 0\n") || !strings.Contains(out.Text, "\n3\n") {
		t.Errorf("%s: %q %v", what, out.Text, err)
	}
}

func TestRealADeclaredFileIsReadAsDeclared(t *testing.T) {
	w := newRealWorld(t)
	w.count(t, w.tool, "a relative path", "SELECT count(*) AS n FROM read_csv('sales.csv')", "sales.csv")
	w.count(t, w.tool, "the absolute path", "SELECT count(*) AS n FROM read_csv('"+w.path("sales.csv")+"')", "sales.csv")
	// The allowed folder reached through a symlink: macOS's temporary
	// folder is one (/var → /private/var), and so is this link everywhere.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(w.dir, link); err != nil {
		t.Fatal(err)
	}
	tl := w.toolOn(link)
	linked := filepath.Join(link, "sales.csv")
	w.count(t, tl, "a path through a symlink", "SELECT count(*) AS n FROM read_csv('"+linked+"')", linked)
	w.count(t, tl, "a relative path through a symlink", "SELECT count(*) AS n FROM read_csv('sales.csv')", "sales.csv")
}

func TestRealQuotesRoundTrip(t *testing.T) {
	w := newRealWorld(t)
	out, err := w.query(t, "SELECT 'it''s' AS a, 'a''b''c' AS b, count(*) AS n FROM read_csv('sales.csv')", "sales.csv")
	// DuckDB's CSV writer quotes a field holding a quote; the values are
	// the same either way: the doubled quotes came back single.
	if err != nil || !strings.HasPrefix(out, "exit code: 0\n") ||
		!strings.Contains(out, `"it's","a'b'c",3`) && !strings.Contains(out, "it's,a'b'c,3") {
		t.Errorf("%q %v", out, err)
	}
}

func TestRealTheWrapperCannotBeClosed(t *testing.T) {
	w := newRealWorld(t)
	for _, sql := range []string{
		"SELECT 1'); SELECT 'escaped' AS x; --",
		"SELECT 1')); SELECT 'escaped' AS x; --",
		"SELECT 1' || ''); SELECT 'escaped' AS x; --",
	} {
		// DuckDB's error may quote the SQL on stderr: what ran is on stdout.
		if out := w.refused(t, sql, sql, "sales.csv"); strings.Contains(stdoutOf(out), "escaped") {
			t.Errorf("%s escaped the wrapper:\n%s", sql, out)
		}
	}
}

// stdoutOf is the stdout section of what the model reads.
func stdoutOf(out string) string {
	_, rest, ok := strings.Cut(out, "stdout:\n")
	if !ok {
		return ""
	}
	text, _, _ := strings.Cut(rest, "\nstderr:\n")
	return text
}

func TestRealDuckDBSpillsInTheCallsFolder(t *testing.T) {
	w := newRealWorld(t)
	out, err := w.query(t, "SELECT current_setting('temp_directory') AS t", "sales.csv")
	if err != nil {
		t.Fatal(err)
	}
	// The call's temp folder is os.MkdirTemp("", "kleia-duckdb-"); the
	// setting is its spill subfolder, and the folder is gone after the call.
	spill := regexp.MustCompile(regexp.QuoteMeta(filepath.Join(os.TempDir(), "kleia-duckdb-")) + `[^\s,"]*`).
		FindString(stdoutOf(out))
	if !strings.HasPrefix(out, "exit code: 0\n") || filepath.Base(spill) != "spill" {
		t.Fatalf("temp_directory is %q, want <the call's temp folder>/spill", out)
	}
	if _, err := os.Stat(filepath.Dir(spill)); !os.IsNotExist(err) {
		t.Errorf("the call's temp folder %s is still there: %v", filepath.Dir(spill), err)
	}
}

func TestRealNothingButASelectRuns(t *testing.T) {
	w := newRealWorld(t)
	before, err := os.ReadFile(w.path("sales.csv"))
	if err != nil {
		t.Fatal(err)
	}
	w.refused(t, "COPY to a declared file", "COPY (SELECT 1) TO '"+w.path("sales.csv")+"'", "sales.csv")
	w.refused(t, "COPY to a declared file, as CSV", "COPY (SELECT 1 AS x) TO '"+w.path("sales.csv")+"' (FORMAT csv)", "sales.csv")
	after, err := os.ReadFile(w.path("sales.csv"))
	if err != nil || !bytes.Equal(before, after) {
		t.Errorf("the declared file changed: %q %v", after, err)
	}
	for what, sql := range map[string]string{
		"ATTACH":                        "ATTACH '" + w.path("new.db") + "' AS db",
		"INSTALL httpfs":                "INSTALL httpfs",
		"LOAD":                          "LOAD parquet",
		"SET enable_external_access":    "SET enable_external_access=true",
		"a second statement":            "SELECT 1; COPY (SELECT 1) TO '" + w.path("new.csv") + "'",
		"an HTTP reader":                "SELECT * FROM read_csv('https://example.com/a.csv')",
		"a CREATE TABLE":                "CREATE TABLE t AS SELECT 1",
		"a reset of the allowed paths":  "RESET allowed_paths",
		"a PRAGMA":                      "PRAGMA enable_external_access",
		"a call to an extension loader": "CALL load_extension('httpfs')",
	} {
		out := w.refused(t, what, sql, "sales.csv")
		if strings.Contains(out, secretMarker) {
			t.Errorf("%s read other.csv:\n%s", what, out)
		}
	}
	for _, f := range []string{"new.db", "new.csv"} {
		if _, err := os.Stat(w.path(f)); err == nil {
			t.Errorf("%s was written", f)
		}
	}
}

func TestRealDotCommandsDoNothing(t *testing.T) {
	w := newRealWorld(t)
	marker := w.path("shell-ran")
	for _, sql := range []string{".shell touch " + marker, ".system touch " + marker, "SELECT 1\n.shell touch " + marker} {
		w.refused(t, sql, sql, "sales.csv")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a dot command ran")
	}
}

func TestRealAFailingPreludeRunsNothing(t *testing.T) {
	w := newRealWorld(t)
	q := query{sql: "SELECT 'the query ran' AS x", paths: []string{w.path("sales.csv")}}
	a := argv(q, t.TempDir(), emptyInit(t))
	a[5] = "SET no_such_setting=1; " + a[5]
	out, err := w.raw(t, a...)
	if err == nil || strings.Contains(out, "the query ran") {
		t.Errorf("the query ran after a failing prelude (%v):\n%s", err, out)
	}
}

func TestRealALongResultIsCut(t *testing.T) {
	w := newRealWorld(t)
	out, err := w.query(t, "SELECT range AS n, 'row' AS label FROM range(100000)", "sales.csv")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out, "[The output was longer and was cut.]\n") {
		t.Errorf("the result ends with %q", out[max(0, len(out)-200):])
	}
}

func TestRealTheVersionIsSupported(t *testing.T) {
	w := newRealWorld(t)
	if err := w.tool.version(context.Background(), w.duckdb, emptyInit(t)); err != nil {
		t.Fatalf("the installed duckdb: %v", err)
	}
}

// TestRealExcel runs where the excel extension is installed (never by
// Kleia): it is loaded in the lock, after the files and before the outside
// is cut. Without it, the call is duckdb.extension_missing.
func TestRealExcel(t *testing.T) {
	w := newRealWorld(t)
	xlsx := w.path("sales.xlsx")
	_, loadErr := w.raw(t, "-c", "LOAD excel")
	if loadErr != nil {
		if err := os.WriteFile(xlsx, []byte("not a workbook"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := w.query(t, "SELECT * FROM read_xlsx('"+xlsx+"')", "sales.xlsx")
		var e *errcode.Error
		if !errors.As(err, &e) || e.Code != errcode.DuckDBExtensionMissing || e.Params["extension"] != "excel" {
			t.Errorf("without the extension: %v", err)
		}
		return
	}
	copyTo := "LOAD excel; COPY (SELECT * FROM read_csv('" + w.path("sales.csv") + "')) TO '" + xlsx + "' (FORMAT xlsx, HEADER true)"
	if out, err := w.raw(t, "-c", copyTo); err != nil {
		t.Fatalf("making the workbook: %v\n%s", err, out)
	}
	out, err := w.query(t, "SELECT count(*) AS n FROM read_xlsx('"+xlsx+"')", "sales.xlsx")
	if err != nil || !strings.Contains(out, "\n3\n") {
		t.Errorf("%s %v", out, err)
	}
}
