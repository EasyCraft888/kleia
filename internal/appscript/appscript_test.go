package appscript

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// The test binary stands in for osascript (helperEnv) or powershell.exe
// (psHelperEnv) when the variable is set: it does what the variable says,
// with the arguments the interpreter would get.
const (
	helperEnv   = "KLEIA_APPSCRIPT_HELPER"
	psHelperEnv = "KLEIA_APPSCRIPT_PS_HELPER"
)

func TestMain(m *testing.M) {
	if mode := os.Getenv(helperEnv); mode != "" {
		os.Exit(helper(mode, os.Args[1:]))
	}
	if mode := os.Getenv(psHelperEnv); mode != "" {
		os.Exit(psHelper(mode, os.Args[1:]))
	}
	os.Exit(m.Run())
}

var scripts = Scripts{
	FS: fstest.MapFS{
		"s/common.js":  {Data: []byte("// prelude")},
		"s/list.js":    {Data: []byte("function run(argv) {}")},
		"s/common.ps1": {Data: []byte("# prelude")},
		"s/list.ps1":   {Data: []byte("Main {}")},
	},
	Files: map[string][]string{
		"list":   {"s/common.js", "s/list.js"},
		"psList": {"s/common.ps1", "s/list.ps1"},
		"gone":   {"s/gone.js"},
	},
}

// helper acts as osascript: "echo" prints its JSON argument back as the
// data of an answer, "denied" fails as macOS refusing the Apple event,
// "sleep" never answers, "silent" prints nothing, "loud" too much.
func helper(mode string, args []string) int {
	if len(args) != 4 || args[0] != "-l" || args[1] != "JavaScript" {
		_, _ = os.Stderr.WriteString("bad arguments")
		return 2
	}
	switch mode {
	case "echo":
		out, _ := json.Marshal(map[string]any{"ok": true, "data": json.RawMessage(args[3])})
		_, _ = os.Stdout.Write(out)
	case "denied":
		_, _ = os.Stderr.WriteString("execution error: Error: Error: Not authorized to send Apple events to Mail. (-1743)\n")
		return 1
	case "unavailable":
		_, _ = os.Stderr.WriteString("execution error: Error: Application isn’t running. (-600)\n")
		return 1
	case "loud":
		_, _ = os.Stdout.WriteString(strings.Repeat("x", 64))
	case "sleep":
		time.Sleep(time.Minute)
	case "silent":
	}
	return 0
}

func osaBridge(t *testing.T, mode string) Bridge {
	t.Helper()
	t.Setenv(helperEnv, mode)
	return Bridge{Scripts: scripts, Interpreter: JXA, Path: os.Args[0]}
}

// psHelper acts as powershell.exe: "echo" prints the JSON of its standard
// input back as the data of an answer, "denied" answers as a script whose
// access was refused, "crash" dies with text on stderr, "sleep" never
// answers.
func psHelper(mode string, args []string) int {
	want := []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File"}
	if len(args) != 6 || strings.Join(args[:5], " ") != strings.Join(want, " ") || !strings.HasSuffix(args[5], ".ps1") {
		_, _ = os.Stderr.WriteString("bad arguments")
		return 2
	}
	switch mode {
	case "echo":
		in, _ := io.ReadAll(os.Stdin)
		out, _ := json.Marshal(map[string]any{"ok": true, "data": json.RawMessage(in)})
		_, _ = os.Stdout.Write(out)
	case "denied":
		_, _ = os.Stdout.WriteString(`{"error":"automation_denied"}`)
	case "crash":
		_, _ = os.Stderr.WriteString("Exception: secret subject\n")
		return 3
	case "sleep":
		time.Sleep(time.Minute)
	}
	return 0
}

func psBridge(t *testing.T, mode string) Bridge {
	t.Helper()
	t.Setenv(psHelperEnv, mode)
	return Bridge{Scripts: scripts, Interpreter: PowerShell, Path: os.Args[0]}
}

func code(err error) string {
	c, _ := CodeOf(err)
	return c
}

func TestSourceJoinsTheFilesOfAScript(t *testing.T) {
	src, err := scripts.Source("list")
	if err != nil || string(src) != "// prelude\nfunction run(argv) {}" {
		t.Errorf("%q, %v", src, err)
	}
	for _, name := range []string{"nothing", "gone"} {
		if _, err := scripts.Source(name); err == nil {
			t.Errorf("%s: a script outside the set", name)
		}
	}
	if _, err := (Scripts{}).Source("list"); err == nil {
		t.Error("no FS")
	}
}

func TestOSAScriptGivesTheJSONAsOneArgument(t *testing.T) {
	in := map[string]string{"subject": "\"); do shell script \"id\" -- $(id) `id`", "text": "a b\nc"}
	b := Bridge{Scripts: scripts, Interpreter: JXA}
	cmd, cleanup, err := b.osaCommand(context.Background(), "list", in)
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Path != "/usr/bin/osascript" || len(cmd.Args) != 5 || cmd.Args[1] != "-l" || cmd.Args[2] != "JavaScript" {
		t.Fatalf("command %s %q", cmd.Path, cmd.Args)
	}
	var back map[string]string
	if err := json.Unmarshal([]byte(cmd.Args[4]), &back); err != nil || back["subject"] != in["subject"] || back["text"] != in["text"] {
		t.Errorf("argument %q: %v", cmd.Args[4], err)
	}
	src, _ := scripts.Source("list")
	file, err := os.ReadFile(cmd.Args[3])
	if err != nil || !bytes.Equal(file, src) {
		t.Errorf("the script file is not the embedded script: %v", err)
	}
	// Windows keeps only a read-only bit, not POSIX modes.
	if fi, err := os.Stat(cmd.Args[3]); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Errorf("the script file: %v, %v", fi, err)
	}
	cleanup()
	if _, err := os.Stat(cmd.Args[3]); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the script file stays: %v", err)
	}
	if _, _, err := b.osaCommand(context.Background(), "list", strings.Repeat("x", MaxPayload)); !errors.Is(err, ErrPayloadTooLarge) {
		t.Errorf("payload: %v", err)
	}
	if _, _, err := b.osaCommand(context.Background(), "nothing", nil); err == nil {
		t.Error("a script outside the set")
	}
	if _, _, err := b.osaCommand(context.Background(), "list", func() {}); err == nil {
		t.Error("an argument that is not JSON")
	}
}

func TestOSAScriptRunsAndReadsTheAnswer(t *testing.T) {
	var out struct {
		Account string `json:"account"`
	}
	if err := osaBridge(t, "echo").Run(context.Background(), "list", map[string]string{"account": "A-1"}, &out); err != nil || out.Account != "A-1" {
		t.Errorf("echo: %+v, %v", out, err)
	}
	if err := osaBridge(t, "denied").Run(context.Background(), "list", struct{}{}, nil); code(err) != CodeAutomationDenied {
		t.Errorf("denied: %v", err)
	}
	if err := osaBridge(t, "unavailable").Run(context.Background(), "list", struct{}{}, nil); code(err) != CodeAppUnavailable {
		t.Errorf("unavailable: %v", err)
	}
	if err := osaBridge(t, "silent").Run(context.Background(), "list", struct{}{}, nil); err == nil {
		t.Error("an empty answer")
	}
	loud := osaBridge(t, "loud")
	loud.MaxOutput = 16
	if err := loud.Run(context.Background(), "list", struct{}{}, nil); err == nil || !strings.Contains(err.Error(), "too much") {
		t.Errorf("too much: %v", err)
	}
	err := Bridge{Scripts: scripts, Interpreter: JXA, Path: "/nonexistent/osascript"}.Run(context.Background(), "list", struct{}{}, nil)
	if code(err) != CodeAppUnavailable || errors.Unwrap(err) == nil {
		t.Errorf("no interpreter: %v", err)
	}
	done, cancel := context.WithCancel(context.Background())
	cancel()
	if err := osaBridge(t, "echo").Run(done, "list", struct{}{}, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled before: %v", err)
	}
	if err := (Bridge{Scripts: scripts}).Run(context.Background(), "list", nil, nil); err == nil {
		t.Error("no interpreter named")
	}
	if err := osaBridge(t, "echo").Run(context.Background(), "nothing", nil, nil); err == nil {
		t.Error("a script outside the set")
	}
}

func TestTheAppNotAnsweringBeforeTheDeadlineIsNoAnswer(t *testing.T) {
	for _, interp := range []Interpreter{JXA, PowerShell} {
		t.Run(string(interp), func(t *testing.T) {
			b := osaBridge(t, "sleep")
			if interp == PowerShell {
				t.Setenv(helperEnv, "")
				b = psBridge(t, "sleep")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			start := time.Now()
			if err := b.Run(ctx, b.script(), struct{}{}, nil); !errors.Is(err, ErrNoAnswer) || !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("no answer: %v", err)
			}
			if time.Since(start) > 10*time.Second {
				t.Errorf("the run was not stopped: %v", time.Since(start))
			}
		})
	}
}

// script is the test script of the bridge's interpreter.
func (b Bridge) script() string {
	if b.Interpreter == PowerShell {
		return "psList"
	}
	return "list"
}

func TestDecode(t *testing.T) {
	var out map[string]int
	if err := Decode([]byte(`{"ok": true, "data": {"n": 1}}`+"\n"), &out); err != nil || out["n"] != 1 {
		t.Errorf("data: %v, %v", out, err)
	}
	err := Decode([]byte(`{"error": "not_found"}`), nil)
	if code(err) != "not_found" || !strings.Contains(err.Error(), "(not_found)") {
		t.Errorf("not_found: %v", err)
	}
	err = Decode([]byte(`{"error": "Secret Text!"}`), nil)
	if c, ok := CodeOf(err); !ok || c != "" || strings.Contains(err.Error(), "Secret") || !strings.Contains(err.Error(), "no code") {
		t.Errorf("the app's text in the error: %v", err)
	}
	for _, bad := range []string{``, `not json`, `{}`, `{"ok": true, "data": "x"}`} {
		if err := Decode([]byte(bad), &out); err == nil {
			t.Errorf("%q decoded", bad)
		}
	}
	if err := Decode([]byte(`{"ok": true}`), &out); err != nil {
		t.Errorf("no data: %v", err)
	}
	if _, ok := CodeOf(errors.New("x")); ok {
		t.Error("a code of a plain error")
	}
}

func TestOSAErrorReadsOnlyTheNumber(t *testing.T) {
	if err := osaError([]byte("execution error: Mail got an error: secret subject (-10814)"), errors.New("exit 1")); code(err) != CodeAppUnavailable {
		t.Errorf("-10814: %v", err)
	}
	err := osaError([]byte("execution error: secret subject (-2700)"), errors.New("exit 1"))
	if err == nil || strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "-2700") {
		t.Errorf("-2700: %v", err)
	}
	if _, ok := CodeOf(err); ok {
		t.Errorf("-2700 coded: %v", err)
	}
	c := &capped{max: 8, quiet: true}
	_, _ = c.Write([]byte("0123456789(-1743)"))
	if c.buf.String() != "9(-1743)" || !c.over {
		t.Errorf("capped keeps %q", c.buf.String())
	}
	loud := &capped{max: 4}
	if _, err := loud.Write([]byte("12345")); err == nil {
		t.Error("over the bound")
	}
}

func TestPowerShellGivesTheJSONOnStdinAndTheScriptAsAFile(t *testing.T) {
	in := map[string]string{"subject": "'; Invoke-Expression 'calc' ; $(whoami) `id` \"", "text": "a b\nc"}
	b := Bridge{Scripts: scripts, Interpreter: PowerShell, Path: `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`}
	cmd, cleanup, err := b.psCommand(context.Background(), "psList", in)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{b.Path, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File"}
	if len(cmd.Args) != 7 || strings.Join(cmd.Args[:6], "|") != strings.Join(want, "|") || !strings.HasSuffix(cmd.Args[6], ".ps1") {
		t.Fatalf("command %q", cmd.Args)
	}
	for _, a := range cmd.Args {
		if strings.Contains(a, "Invoke-Expression") || strings.Contains(a, "whoami") {
			t.Errorf("the payload is an argument: %q", a)
		}
	}
	stdin, err := io.ReadAll(cmd.Stdin)
	var back map[string]string
	if err != nil || json.Unmarshal(stdin, &back) != nil || back["subject"] != in["subject"] || back["text"] != in["text"] {
		t.Errorf("stdin %q: %v", stdin, err)
	}
	src, _ := scripts.Source("psList")
	file, err := os.ReadFile(cmd.Args[6])
	if err != nil || !bytes.Equal(file, src) {
		t.Errorf("the script file is not the embedded script: %v", err)
	}
	cleanup()
	if _, err := os.Stat(cmd.Args[6]); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the script file stays: %v", err)
	}
	if _, _, err := b.psCommand(context.Background(), "psList", strings.Repeat("x", MaxPayload)); !errors.Is(err, ErrPayloadTooLarge) {
		t.Errorf("payload: %v", err)
	}
	if _, _, err := b.psCommand(context.Background(), "nothing", nil); err == nil {
		t.Error("a script outside the set")
	}
	if runtime.GOOS != "windows" {
		if _, _, err := (Bridge{Scripts: scripts, Interpreter: PowerShell}).psCommand(context.Background(), "psList", nil); code(err) != CodeAppUnavailable {
			t.Errorf("no Windows directory: %v", err)
		}
	}
}

func TestPowerShellIsTheOneOfTheWindowsDirectory(t *testing.T) {
	const want = `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`
	for _, root := range []string{`C:\Windows`, `C:\Windows\`, `c:\WINDOWS`} {
		got, err := powershellPath(root)
		if err != nil || !strings.EqualFold(got, want) {
			t.Errorf("%q: %q, %v", root, got, err)
		}
	}
	for _, root := range []string{"", "Windows", `\\server\share\Windows`, `C:\Windows\..\Users\x`, "/usr", `C:\Win"dows`, `C:\Windows` + "\x00", `C:/Windows`} {
		if got, err := powershellPath(root); code(err) != CodeAppUnavailable {
			t.Errorf("%q accepted: %q", root, got)
		}
	}
}

func TestPowerShellRunsAndReadsTheAnswer(t *testing.T) {
	var out struct {
		Account string `json:"account"`
	}
	if err := psBridge(t, "echo").Run(context.Background(), "psList", map[string]string{"account": "00AB"}, &out); err != nil || out.Account != "00AB" {
		t.Errorf("echo: %+v, %v", out, err)
	}
	if err := psBridge(t, "denied").Run(context.Background(), "psList", struct{}{}, nil); code(err) != CodeAutomationDenied {
		t.Errorf("denied: %v", err)
	}
	err := psBridge(t, "crash").Run(context.Background(), "psList", struct{}{}, nil)
	if _, ok := CodeOf(err); err == nil || strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "exit 3") || ok {
		t.Errorf("crash: %v", err)
	}
	if err := (Bridge{Scripts: scripts, Interpreter: PowerShell, Path: "/nonexistent/powershell.exe"}).Run(context.Background(), "psList", struct{}{}, nil); code(err) != CodeAppUnavailable {
		t.Errorf("no interpreter: %v", err)
	}
	if err := psError(nil, errors.New("pipe")); err == nil {
		t.Error("no exit code")
	} else if _, ok := CodeOf(err); ok {
		t.Errorf("no exit code, coded: %v", err)
	}
}

func TestCOMRegisteredOnlyOnWindows(t *testing.T) {
	if COMRegistered("Outlook.Application") && runtime.GOOS != "windows" {
		t.Error("a COM class off Windows")
	}
}
