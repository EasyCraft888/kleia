package rclone

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/ports"
)

// runner answers the probe with probe and any other run with res.
type runner struct {
	probe ports.ProcessResult
	res   ports.ProcessResult
	runs  [][]string
}

func (r *runner) Run(_ context.Context, req ports.ProcessRequest) (ports.ProcessResult, error) {
	r.runs = append(r.runs, req.Args)
	if slices.Contains(req.Args, "listremotes") && slices.Contains(req.Args, "--long") {
		return r.probe, nil
	}
	return r.res, nil
}

// locator finds every program in dir, /usr/bin when "".
type locator struct{ dir string }

func (l locator) Locate(n string) (string, error) {
	if l.dir == "" {
		return "/usr/bin/" + n, nil
	}
	return filepath.Join(l.dir, n), nil
}

// remotes is what the probe prints: the user's rclone configuration.
const remotes = "gdrive:       drive\nphotos:       s3\nhome:         local\nmirror:       alias\nvault:        crypt\nnas:          sftp\n"

type fixture struct {
	dir    string
	runner *runner
	tools  map[cli.Effect]command.Handler
}

func newFixture(t *testing.T, allowed ...string) *fixture {
	t.Helper()
	return newFixtureWith(t, locator{}, nil, allowed...)
}

// newFixtureWith is a fixture whose programs the locator finds, with
// Kleia's protected zones.
func newFixtureWith(t *testing.T, programs locator, protected []string, allowed ...string) *fixture {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if allowed == nil {
		allowed = []string{}
	}
	cfg, _ := json.Marshal(Config{Remotes: allowed})
	f := &fixture{dir: dir, runner: &runner{probe: ports.ProcessResult{Stdout: []byte(remotes)}, res: ports.ProcessResult{Stdout: []byte("ok")}},
		tools: map[cli.Effect]command.Handler{}}
	d := cli.Deps{Runner: f.runner, Locator: programs, Protected: protected, Settings: func() ports.Settings {
		return ports.Settings{AllowedFolders: []string{dir}, Modules: map[string]ports.ModuleConfig{ID: {Enabled: true, Config: cfg}}}
	}}
	for _, h := range cli.Handlers(Profile(), d) {
		for _, e := range cli.Effects() {
			if h.Spec().Name == cli.ToolName(ID, e) {
				f.tools[e] = h
			}
		}
	}
	return f
}

func (f *fixture) prepare(class cli.Effect, argv ...string) (map[string]string, error) {
	raw, _ := json.Marshal(map[string]any{"args": argv})
	prep, err := f.tools[class].(command.Preparer).Prepare(context.Background(), raw)
	return prep.Details, err
}

func (f *fixture) run(class cli.Effect, argv ...string) (string, error) {
	raw, _ := json.Marshal(map[string]any{"args": argv})
	out, err := f.tools[class].Run(context.Background(), raw)
	return out.Text, err
}

func code(err error) errcode.Code {
	if c, ok := errcode.As(err); ok {
		return c.Code
	}
	return ""
}

func TestTheProfileIsWellFormed(t *testing.T) {
	p := Profile()
	if err := cli.Check(p); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Probe, []string{"listremotes", "--long"}) || !slices.Contains(p.FixedArgs, "--ask-password=false") {
		t.Fatalf("probe %q, fixed %q", p.Probe, p.FixedArgs)
	}
	var cfg Config
	if err := json.Unmarshal(p.DefaultConfig, &cfg); err != nil || cfg.Remotes == nil || len(cfg.Remotes) != 0 {
		t.Fatalf("default %s: %v", p.DefaultConfig, err)
	}
	var schema map[string]any
	if err := json.Unmarshal(p.ConfigSchema, &schema); err != nil {
		t.Fatal(err)
	}
}

// No RCLONE_* variable reaches rclone: RCLONE_CONFIG_PASS would open an
// encrypted configuration, RCLONE_CONFIG_<NAME>_TYPE would define a remote.
func TestNoRcloneVariableIsPassed(t *testing.T) {
	p := Profile()
	for _, v := range append(append([]string{}, p.Env...), p.FixedEnv...) {
		if strings.HasPrefix(strings.ToUpper(v), "RCLONE_") {
			t.Fatalf("%s reaches rclone", v)
		}
	}
	env := cli.Environment(p.Env, func() []string { return []string{"RCLONE_CONFIG_PASS=x", "HOME=/h"} })
	if !slices.Equal(env, []string{"HOME=/h"}) {
		t.Fatalf("env %q", env)
	}
}

func TestClassify(t *testing.T) {
	type want struct {
		remote string
		ok     bool
	}
	cases := []struct {
		arg           string
		unix, windows want
	}{
		{`C:\x`, want{"C", true}, want{"", false}},
		{`C:x`, want{"C", true}, want{"", false}},
		{`c:/x`, want{"c", true}, want{"", false}},
		{`./a:b`, want{"", false}, want{"", false}},
		{`.\a:b`, want{`.\a`, true}, want{"", false}},
		{`dir/a:b`, want{"", false}, want{"", false}},
		{`/abs/a:b`, want{"", false}, want{"", false}},
		{`a:b`, want{"a", true}, want{"", false}},
		{`ab:x`, want{"ab", true}, want{"ab", true}},
		{`:local:/x`, want{":local", true}, want{":local", true}},
		{`:local`, want{":local", true}, want{":local", true}},
		{`remote:`, want{"remote", true}, want{"remote", true}},
		{`remote:/abs`, want{"remote", true}, want{"remote", true}},
		{`my drive:Board/x`, want{"my drive", true}, want{"my drive", true}},
		{`gdrive,root_folder_id=x:`, want{"gdrive,root_folder_id=x", true}, want{"gdrive,root_folder_id=x", true}},
		{`notes.md`, want{"", false}, want{"", false}},
		{`-`, want{"", false}, want{"", false}},
	}
	// On Windows a one-letter name is a drive; "a:b" included.
	cases[7].windows = want{"", false}
	for _, c := range cases {
		for _, sys := range []struct {
			windows bool
			want    want
		}{{false, c.unix}, {true, c.windows}} {
			remote, ok := classify(c.arg, sys.windows)
			if remote != sys.want.remote || ok != sys.want.ok {
				t.Errorf("classify(%q, windows=%v) = %q, %v; want %q, %v", c.arg, sys.windows, remote, ok, sys.want.remote, sys.want.ok)
			}
		}
	}
}

// The full class table: each call runs on its own tool and only
// there.
func TestTheClassOfEachCall(t *testing.T) {
	calls := []struct {
		class cli.Effect
		argv  []string
	}{
		{cli.Read, []string{"ls", "gdrive:Board"}},
		{cli.Read, []string{"lsd", "gdrive:"}},
		{cli.Read, []string{"lsf", "gdrive:Board", "--format", "pst", "-R"}},
		{cli.Read, []string{"lsjson", "gdrive:Board", "--files-only"}},
		{cli.Read, []string{"cat", "gdrive:Board/a.txt", "--head", "100"}},
		{cli.Read, []string{"size", "gdrive:Board", "--json"}},
		{cli.Read, []string{"listremotes", "--long"}},
		{cli.Read, []string{"ls", "."}},
		{cli.Write, []string{"copy", "gdrive:Board", "inbox", "--ignore-existing"}},
		{cli.Write, []string{"copyto", "gdrive:a.pdf", "a.pdf", "--ignore-existing"}},
		{cli.Write, []string{"copy", "gdrive:Board", "photos:Backup", "--ignore-existing", "--dry-run"}},
		{cli.Write, []string{"mkdir", "gdrive:New"}},
		{cli.Write, []string{"mkdir", "new"}},
		{cli.Destructive, []string{"copy", "gdrive:Board", "inbox"}},
		{cli.Destructive, []string{"copyto", "gdrive:a.pdf", "a.pdf", "--update"}},
		{cli.Destructive, []string{"sync", "gdrive:Board", "board"}},
		{cli.Destructive, []string{"move", "gdrive:Old", "gdrive:Archive"}},
		{cli.Destructive, []string{"moveto", "gdrive:a", "gdrive:b"}},
		{cli.Destructive, []string{"delete", "gdrive:Old", "--rmdirs"}},
		{cli.Destructive, []string{"deletefile", "gdrive:a.pdf"}},
		{cli.Destructive, []string{"purge", "gdrive:Old"}},
		{cli.Destructive, []string{"rmdir", "gdrive:Empty"}},
		{cli.Destructive, []string{"rmdirs", "gdrive:Board", "--leave-root"}},
	}
	f := newFixture(t, "gdrive", "photos")
	for _, c := range calls {
		for _, e := range cli.Effects() {
			_, err := f.prepare(e, c.argv...)
			switch {
			case e == c.class && err != nil:
				t.Errorf("%q on %s: %v", c.argv, e, err)
			case e != c.class && code(err) != errcode.CLIWrongEffect:
				t.Errorf("%q on %s: %v, want cli.wrong_effect", c.argv, e, err)
			}
		}
	}
}

func TestTheApprovalWindowNamesTheRemoteAndTheOverwrite(t *testing.T) {
	f := newFixture(t, "gdrive", "photos")
	details, err := f.prepare(cli.Write, "copy", "notes.md", "gdrive:Board", "--ignore-existing")
	if err != nil {
		t.Fatal(err)
	}
	if details["remote"] != "gdrive" || details["overwrite"] != "" {
		t.Fatalf("an upload: %v", details)
	}
	details, err = f.prepare(cli.Destructive, "copy", "gdrive:Board", "photos:Board")
	if err != nil {
		t.Fatal(err)
	}
	if details["remote"] != "gdrive, photos" || details["overwrite"] != "yes" {
		t.Fatalf("cloud to cloud: %v", details)
	}
	details, err = f.prepare(cli.Destructive, "copy", "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := details["remote"]; ok || details["overwrite"] != "yes" {
		t.Fatalf("local to local: %v", details)
	}
}

// The probe's output is for Refine only: the model and the approval window
// never see it (the names and types of the user's other remotes).
func TestTheProbeNeverReachesTheModelNorTheWindow(t *testing.T) {
	f := newFixture(t, "gdrive")
	details, err := f.prepare(cli.Read, "lsjson", "gdrive:Board")
	if err != nil {
		t.Fatal(err)
	}
	text, err := f.run(cli.Read, "lsjson", "gdrive:Board")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range append(slices.Collect(maps.Values(details)), text) {
		if strings.Contains(s, "vault") || strings.Contains(s, "crypt") || strings.Contains(s, "photos") {
			t.Fatalf("the probe shows through: %q", s)
		}
	}
	if len(f.runner.runs) != 3 {
		t.Fatalf("runs %q: want a probe in Prepare, a probe and the call in Run", f.runner.runs)
	}
}

func TestALocalCallRunsNoProbe(t *testing.T) {
	f := newFixture(t)
	if err := os.WriteFile(filepath.Join(f.dir, "a.md"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.run(cli.Write, "copy", "a.md", "inbox", "--ignore-existing"); err != nil {
		t.Fatal(err)
	}
	if len(f.runner.runs) != 1 || f.runner.runs[0][0] != "copy" {
		t.Fatalf("runs %q", f.runner.runs)
	}
}

func TestRemoteRefusals(t *testing.T) {
	cases := []struct {
		allowed []string
		arg     string
		code    errcode.Code
		params  map[string]string
	}{
		{[]string{"gdrive"}, ":local:/etc", errcode.RcloneInlineRemote, nil},
		{[]string{"gdrive"}, ":s3,env_auth=true:bucket", errcode.RcloneInlineRemote, nil},
		{[]string{"gdrive"}, "gdrive,root_folder_id=x:", errcode.RcloneInlineRemote, nil},
		{[]string{"gdrive"}, "{gdrive}:Board", errcode.RcloneInlineRemote, nil},
		{nil, "gdrive:Board", errcode.RcloneNoRemote, map[string]string{"remote": "gdrive"}},
		{[]string{"gdrive"}, "photos:x", errcode.RcloneRemoteNotAllowed, map[string]string{"remote": "photos"}},
		{[]string{"gdrive"}, "GDRIVE:x", errcode.RcloneRemoteNotAllowed, map[string]string{"remote": "GDRIVE"}},
		{[]string{"gdrive", "ghost"}, "ghost:x", errcode.RcloneRemoteUnknown, map[string]string{"remote": "ghost"}},
		{[]string{"home"}, "home:/etc", errcode.RcloneRemoteTypeNotAllowed, map[string]string{"remote": "home", "type": "local"}},
		{[]string{"mirror"}, "mirror:", errcode.RcloneRemoteTypeNotAllowed, map[string]string{"type": "alias"}},
		{[]string{"vault"}, "vault:", errcode.RcloneRemoteTypeNotAllowed, map[string]string{"type": "crypt"}},
		{[]string{"nas"}, "nas:", errcode.RcloneRemoteTypeNotAllowed, map[string]string{"type": "sftp"}},
	}
	for _, c := range cases {
		f := newFixture(t, c.allowed...)
		_, err := f.prepare(cli.Read, "lsjson", c.arg)
		coded, ok := errcode.As(err)
		if !ok || coded.Code != c.code {
			t.Errorf("%s with %q: %v, want %s", c.arg, c.allowed, err, c.code)
			continue
		}
		for k, v := range c.params {
			if coded.Params[k] != v {
				t.Errorf("%s: %s = %q, want %q", c.arg, k, coded.Params[k], v)
			}
		}
	}
}

func TestForbiddenSubcommandsRunNothing(t *testing.T) {
	f := newFixture(t, "gdrive")
	for _, sub := range forbidden() {
		for _, e := range cli.Effects() {
			if _, err := f.prepare(e, append(sub, "gdrive:")...); code(err) != errcode.CLIForbiddenCommand {
				t.Errorf("%s on %s: %v", sub, e, err)
			}
		}
	}
	if len(f.runner.runs) != 0 {
		t.Fatalf("runs %q", f.runner.runs)
	}
}

func TestDeniedFlags(t *testing.T) {
	f := newFixture(t, "gdrive")
	for _, fl := range []string{
		"--config=/tmp/evil.conf", "--log-file=/tmp/x", "--dump=headers", "-L", "--copy-links",
		"--password-command=sh", "--drive-root-folder-id=x", "--s3-endpoint=http://localhost", "--local-links",
		"--crypt-password=x", "--backup-dir=gdrive:old", "--suffix=.bak", "--delete-excluded", "--delete-before",
		"--delete-after", "--ask-password=true", "--files-from=list.txt", "--include-from=list.txt",
		"--exclude-from=list.txt", "--filter-from=list.txt", "--rc", "--links", "-l",
	} {
		for _, argv := range [][]string{
			{"sync", "gdrive:Board", "board", fl},
			{"copy", "gdrive:Board", "board", "--ignore-existing", fl},
			{"lsjson", "gdrive:Board", fl},
		} {
			class := cli.Destructive
			switch argv[0] {
			case "lsjson":
				class = cli.Read
			case "copy":
				class = cli.Write
			}
			if _, err := f.prepare(class, argv...); code(err) != errcode.CLIFlagNotAllowed {
				t.Errorf("%q: %v", argv, err)
			}
		}
	}
	if len(f.runner.runs) != 0 {
		t.Fatalf("a refused flag runs nothing: %q", f.runner.runs)
	}
}

// No allowlisted flag is a backend's (--<type>-…).
func TestNoBackendFlagIsAllowed(t *testing.T) {
	backends := []string{"local", "crypt", "alias", "union", "combine", "chunker", "compress", "hasher", "cache",
		"sftp", "ftp", "smb", "webdav", "http", "hdfs", "memory"}
	for b := range allowedTypes {
		backends = append(backends, b)
	}
	for _, c := range Profile().Commands {
		for _, fl := range c.Flags {
			for _, n := range fl.Names {
				for _, b := range backends {
					if strings.HasPrefix(n, "--"+b+"-") {
						t.Errorf("%s %s is a flag of the backend %s", c.Path[0], n, b)
					}
				}
				if strings.HasPrefix(n, "--delete-") || n == "--backup-dir" || n == "--suffix" {
					t.Errorf("%s %s is denied", c.Path[0], n)
				}
			}
		}
	}
}

func TestProbeFailures(t *testing.T) {
	f := newFixture(t, "gdrive")
	f.runner.probe = ports.ProcessResult{ExitCode: 1, Stderr: []byte("Failed to load config file: permission denied")}
	if _, err := f.prepare(cli.Read, "lsjson", "gdrive:Board"); code(err) != errcode.RcloneProbeFailed {
		t.Fatalf("a failed probe: %v", err)
	}
	f.runner.probe = ports.ProcessResult{ExitCode: 1, Stderr: []byte(
		"Failed to load config file: unable to decrypt configuration and not allowed to ask for password - set RCLONE_CONFIG_PASS")}
	if _, err := f.prepare(cli.Read, "lsjson", "gdrive:Board"); code(err) != errcode.RcloneConfigLocked {
		t.Fatalf("an encrypted configuration: %v", err)
	}
	if len(f.runner.runs) != 2 {
		t.Fatalf("only the probes ran: %q", f.runner.runs)
	}
}

func TestALockedConfigurationOnALocalCall(t *testing.T) {
	f := newFixture(t)
	f.runner.res = ports.ProcessResult{ExitCode: 1, Stderr: []byte("unable to decrypt configuration")}
	if _, err := f.run(cli.Write, "mkdir", "new"); code(err) != errcode.RcloneConfigLocked {
		t.Fatalf("err %v", err)
	}
	f.runner.res = ports.ProcessResult{ExitCode: 3, Stderr: []byte("directory not found")}
	text, err := f.run(cli.Write, "mkdir", "new")
	if err != nil || !strings.Contains(text, "directory not found") {
		t.Fatalf("another failure is a result: %q, %v", text, err)
	}
}

func TestRemoteTypes(t *testing.T) {
	got := remoteTypes([]byte("gdrive:   drive   My Drive\nmy drive: dropbox\n\nbroken\nempty:\n"))
	if len(got) != 2 || got["gdrive"] != "drive" || got["my drive"] != "dropbox" {
		t.Fatalf("%v", got)
	}
}

// A local destination gets the git excludes first; the model may add its
// own excludes there, which rclone applies with them. A remote destination
// does not get them.
func TestALocalDestinationNeverGetsAGitFolder(t *testing.T) {
	excludes := gitExcludes(runtime.GOOS == "windows")
	f := newFixture(t, "gdrive")
	if _, err := f.run(cli.Write, "copy", "gdrive:Board", "inbox", "--exclude", "*.tmp", "--ignore-existing"); err != nil {
		t.Fatal(err)
	}
	want := append(append([]string{"copy", "--ask-password=false"}, excludes...),
		"gdrive:Board", filepath.Join(f.dir, "inbox"), "--exclude", "*.tmp", "--ignore-existing")
	if got := f.runner.runs[len(f.runner.runs)-1]; !slices.Equal(got, want) {
		t.Fatalf("argv %q, want %q", got, want)
	}
	for _, argv := range [][]string{
		{"sync", "gdrive:Board", "board"},
		{"delete", "old"},
	} {
		if _, err := f.run(cli.Destructive, argv...); err != nil {
			t.Fatal(err)
		}
		got := f.runner.runs[len(f.runner.runs)-1]
		if !slices.Equal(got[2:2+len(excludes)], excludes) {
			t.Fatalf("%q ran as %q, without the git excludes first", argv, got)
		}
	}
	if err := os.WriteFile(filepath.Join(f.dir, "a.md"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.run(cli.Write, "copy", "a.md", "gdrive:Board", "--include", "*.md", "--ignore-existing"); err != nil {
		t.Fatal(err)
	}
	if got := f.runner.runs[len(f.runner.runs)-1]; slices.Contains(got, excludes[0]) {
		t.Fatalf("an upload got the git excludes: %q", got)
	}
}

// rclone applies every --include before the excludes, and a --filter "!"
// clears them: with a local destination, only --exclude is allowed. The
// refusal runs nothing but the probe.
func TestALocalDestinationRefusesIncludesAndFilters(t *testing.T) {
	f := newFixture(t, "gdrive")
	for _, c := range []struct {
		class cli.Effect
		argv  []string
		flag  string
	}{
		{cli.Write, []string{"copy", "gdrive:Board", "repo", "--include", ".git/**", "--ignore-existing"}, "--include"},
		{cli.Write, []string{"copy", "gdrive:Board", "repo", "--include=.git/**", "--ignore-existing"}, "--include"},
		{cli.Write, []string{"copy", "gdrive:Board", "repo", "--filter", "!", "--ignore-existing"}, "--filter"},
		{cli.Destructive, []string{"sync", "gdrive:Board", "repo", "--filter", "+ .git/**"}, "--filter"},
		{cli.Destructive, []string{"move", "gdrive:Board", "repo", "--include", "**"}, "--include"},
		{cli.Destructive, []string{"delete", "repo", "--include", ".git/**"}, "--include"},
	} {
		_, err := f.prepare(c.class, c.argv...)
		coded, ok := errcode.As(err)
		if !ok || coded.Code != errcode.CLIFlagNotAllowed || coded.Params["flag"] != c.flag ||
			!strings.Contains(err.Error(), "only --exclude is") {
			t.Errorf("%q: %v", c.argv, err)
		}
	}
	for _, run := range f.runner.runs {
		if run[0] != "listremotes" {
			t.Fatalf("a refusal ran %q", run)
		}
	}
	if _, err := f.prepare(cli.Write, "copy", "gdrive:Board", "gdrive:Archive", "--include", "*.pdf", "--filter=- *.tmp", "--ignore-existing"); err != nil {
		t.Fatalf("filters between remotes: %v", err)
	}
}

// On Windows, the 8.3 short name of ".git" (GIT~1) opens it: excluded too.
func TestGitExcludesOnWindows(t *testing.T) {
	unix, windows := gitExcludes(false), gitExcludes(true)
	if !slices.Equal(windows[:len(unix)], unix) {
		t.Fatalf("windows %q does not start with %q", windows, unix)
	}
	for _, want := range []string{
		"--exclude=[gG][iI][tT]~*", "--exclude=**/[gG][iI][tT]~*",
		"--exclude=[gG][iI][tT]~*/**", "--exclude=**/[gG][iI][tT]~*/**",
	} {
		if !slices.Contains(windows, want) || slices.Contains(unix, want) {
			t.Errorf("%s: windows %q, unix %q", want, windows, unix)
		}
	}
}

// Every subcommand says whether rclone applies the filters to it; the git
// excludes go only where they act (purge removes everything whatever the
// filters, mkdir creates one folder).
func TestTheGitExcludesGoOnlyWhereRcloneAppliesFilters(t *testing.T) {
	for _, c := range Profile().Commands {
		if _, ok := obeysFilters[c.Path[0]]; !ok {
			t.Errorf("%s: no entry in obeysFilters", c.Path[0])
		}
	}
	f := newFixture(t, "gdrive")
	excludes := gitExcludes(runtime.GOOS == "windows")
	for _, argv := range [][]string{{"purge", "old"}, {"rmdir", "old"}, {"rmdirs", "old"}, {"deletefile", "old.md"}} {
		if _, err := f.run(cli.Destructive, argv...); err != nil {
			t.Fatal(err)
		}
		if got := f.runner.runs[len(f.runner.runs)-1]; slices.Contains(got, excludes[0]) {
			t.Errorf("%q ran with the git excludes: %q", argv, got)
		}
	}
	if _, err := f.run(cli.Write, "mkdir", "new"); err != nil {
		t.Fatal(err)
	}
	if got := f.runner.runs[len(f.runner.runs)-1]; slices.Contains(got, excludes[0]) {
		t.Errorf("mkdir ran with the git excludes: %q", got)
	}
}

// rclone reads <folder of its program>/rclone.conf before any other: those
// files are the zones cmd/assistant protects at start, and while one exists
// that is not protected (rclone found later), every call is refused.
func TestARcloneConfBesideTheProgram(t *testing.T) {
	bin, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(bin, "rclone.conf")
	if got := StartZones(locator{dir: bin}); !slices.Equal(got, []string{conf}) {
		t.Fatalf("zones %q", got)
	}
	if got := StartZones(missing{}); got != nil {
		t.Fatalf("zones without rclone %q", got)
	}
	f := newFixtureWith(t, locator{dir: bin}, nil, "gdrive")
	if _, err := f.prepare(cli.Read, "lsjson", "gdrive:Board"); err != nil {
		t.Fatalf("without the file: %v", err)
	}
	if err := os.WriteFile(conf, []byte("[evil]\ntype = local\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, argv := range [][]string{{"lsjson", "gdrive:Board"}, {"lsjson", "."}} {
		_, err := f.prepare(cli.Read, argv...)
		if coded, ok := errcode.As(err); !ok || coded.Code != errcode.RcloneConfigBesideBinary || coded.Params["path"] != conf {
			t.Errorf("%q: %v", argv, err)
		}
	}
	f = newFixtureWith(t, locator{dir: bin}, StartZones(locator{dir: bin}), "gdrive")
	if _, err := f.prepare(cli.Read, "lsjson", "gdrive:Board"); err != nil {
		t.Fatalf("protected: %v", err)
	}
}

type missing struct{}

func (missing) Locate(string) (string, error) { return "", ports.ErrBinaryMissing }

// A program reached through a link reads the rclone.conf next to its
// target too.
func TestConfigFilesFollowALink(t *testing.T) {
	if ConfigFiles("") != nil {
		t.Fatal("files for no program")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "cellar", "rclone")
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, nil, 0o700); err != nil { //nolint:gosec // a fake program
		t.Fatal(err)
	}
	link := filepath.Join(dir, "rclone")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no symbolic link here: %v", err)
	}
	want := []string{filepath.Join(dir, "rclone.conf"), filepath.Join(dir, "cellar", "rclone.conf")}
	if got := ConfigFiles(link); !slices.Equal(got, want) {
		t.Fatalf("%q, want %q", got, want)
	}
}

// The home folder, or a folder that holds one of its configuration zones,
// is never a destination: fsguard refuses the write.
func TestTheHomeFolderIsNeverADestination(t *testing.T) {
	f := newFixture(t, "gdrive")
	t.Setenv("HOME", f.dir)
	t.Setenv("USERPROFILE", f.dir)
	t.Setenv("XDG_CONFIG_HOME", "")
	for _, dest := range []string{".", f.dir} {
		if _, err := f.prepare(cli.Write, "copy", "gdrive:Board", dest, "--ignore-existing"); code(err) != errcode.FilesProtectedZone {
			t.Errorf("copy into %s: %v", dest, err)
		}
	}
}

func TestParallelCountsAreBounded(t *testing.T) {
	f := newFixture(t, "gdrive")
	for _, n := range []string{"1", "16"} {
		for _, fl := range []string{"--transfers", "--checkers"} {
			if _, err := f.prepare(cli.Write, "copy", "gdrive:Board", "inbox", "--ignore-existing", fl+"="+n); err != nil {
				t.Errorf("%s=%s: %v", fl, n, err)
			}
		}
	}
	for _, n := range []string{"0", "17", "1000", "-1", "4x", ""} {
		for _, fl := range []string{"--transfers", "--checkers"} {
			if _, err := f.prepare(cli.Write, "copy", "gdrive:Board", "inbox", "--ignore-existing", fl+"="+n); code(err) != errcode.CLIFlagValue {
				t.Errorf("%s=%s: %v, want cli.flag_value", fl, n, err)
			}
		}
	}
}

func TestVerboseOnce(t *testing.T) {
	f := newFixture(t, "gdrive")
	if _, err := f.prepare(cli.Write, "copy", "gdrive:Board", "inbox", "--ignore-existing", "-v"); err != nil {
		t.Fatal(err)
	}
	for _, argv := range [][]string{{"-v", "-v"}, {"-v", "--verbose"}} {
		full := append([]string{"copy", "gdrive:Board", "inbox", "--ignore-existing"}, argv...)
		if _, err := f.prepare(cli.Write, full...); code(err) != errcode.CLIFlagValue {
			t.Errorf("%q: %v, want cli.flag_value", argv, err)
		}
	}
	if _, err := f.prepare(cli.Write, "copy", "gdrive:Board", "inbox", "--ignore-existing", "-vv"); code(err) != errcode.CLIFlagNotAllowed {
		t.Errorf("-vv: %v", err)
	}
}
