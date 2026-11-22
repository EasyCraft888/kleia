package mailapp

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
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
)

// The test binary stands in for powershell.exe when psHelperEnv is set: it
// does what the variable says, with the arguments and the standard input
// powershell.exe would get.
const psHelperEnv = "KLEIA_MAILAPP_PS_HELPER"

// psHelper acts as powershell.exe running a script of classic Outlook:
// "echo" prints the JSON of its standard input back as the data of an
// answer, "denied" answers as a script whose access Outlook's warning
// refused, "unavailable" as one that found no Outlook, "crash" dies with
// text on stderr, "sleep" never answers.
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
	case "unavailable":
		_, _ = os.Stdout.WriteString(`{"error":"app_unavailable"}`)
	case "crash":
		_, _ = os.Stderr.WriteString("Exception: secret subject\n")
		return 3
	case "sleep":
		time.Sleep(time.Minute)
	}
	return 0
}

func psBridge(t *testing.T, mode string) PowerShell {
	t.Helper()
	t.Setenv(psHelperEnv, mode)
	return PowerShell{path: os.Args[0]}
}

func TestPowerShellGivesTheJSONOnStdinAndTheScriptAsAFile(t *testing.T) {
	in := map[string]string{"subject": "'; Invoke-Expression 'calc' ; $(whoami) `id` \"", "text": "a b\nc"}
	p := PowerShell{path: `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`}
	cmd, cleanup, err := p.command(context.Background(), OutlookSend, in)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{p.path, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File"}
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
	src, _ := Source(OutlookSend)
	file, err := os.ReadFile(cmd.Args[6])
	if err != nil || !bytes.Equal(file, src) {
		t.Errorf("the script file is not the embedded script: %v", err)
	}
	if fi, err := os.Stat(cmd.Args[6]); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Errorf("the script file: %v, %v", fi, err)
	}
	cleanup()
	if _, err := os.Stat(cmd.Args[6]); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the script file stays: %v", err)
	}
	if _, _, err := p.command(context.Background(), OutlookSend, strings.Repeat("x", MaxPayload)); !errors.Is(err, ErrPayloadTooLarge) {
		t.Errorf("payload: %v", err)
	}
	if _, _, err := p.command(context.Background(), "outlookDelete", nil); err == nil {
		t.Error("a script outside the set")
	}
	if runtime.GOOS != "windows" {
		if _, _, err := (PowerShell{}).command(context.Background(), OutlookList, nil); !errors.Is(err, ErrAppUnavailable) {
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
		if got, err := powershellPath(root); !errors.Is(err, ErrAppUnavailable) {
			t.Errorf("%q accepted: %q", root, got)
		}
	}
}

func TestPowerShellRunsAndReadsTheAnswer(t *testing.T) {
	var out struct {
		Account string `json:"account"`
	}
	if err := psBridge(t, "echo").Run(context.Background(), OutlookList, map[string]string{"account": "00AB"}, &out); err != nil || out.Account != "00AB" {
		t.Errorf("echo: %+v, %v", out, err)
	}
	if err := psBridge(t, "denied").Run(context.Background(), OutlookList, struct{}{}, nil); !errors.Is(err, ErrAutomationDenied) {
		t.Errorf("denied: %v", err)
	}
	if err := psBridge(t, "unavailable").Run(context.Background(), OutlookList, struct{}{}, nil); !errors.Is(err, ErrAppUnavailable) {
		t.Errorf("unavailable: %v", err)
	}
	err := psBridge(t, "crash").Run(context.Background(), OutlookList, struct{}{}, nil)
	if err == nil || strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "exit 3") || coded(err) {
		t.Errorf("crash: %v", err)
	}
	if err := (PowerShell{path: "/nonexistent/powershell.exe"}).Run(context.Background(), OutlookList, struct{}{}, nil); !errors.Is(err, ErrAppUnavailable) {
		t.Errorf("no interpreter: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := psBridge(t, "sleep").Run(ctx, OutlookList, struct{}{}, nil); !errors.Is(err, email.ErrUnreachable) || !errors.Is(err, ErrNoAnswer) {
		t.Errorf("no answer: %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Errorf("the run was not stopped: %v", time.Since(start))
	}
	if err := psError(nil, errors.New("pipe")); err == nil || coded(err) {
		t.Errorf("no exit code: %v", err)
	}
}

func TestACrashOfPowerShellAfterSendLeavesTheOutcomeUnknown(t *testing.T) {
	acc := email.Account{Address: "alice@corp.test", App: &email.AppAccount{AccountID: "00AB"}}
	s, err := NewSender(acc, psBridge(t, "crash"), email.KindOutlookClassic)
	if err != nil {
		t.Fatal(err)
	}
	d := email.Draft{From: email.Address{Email: "alice@corp.test"}, To: []email.Address{{Email: "bob@example.test"}}, Subject: "x", Text: "y"}
	if _, err := s.Send(context.Background(), d); !errors.Is(err, email.ErrOutcomeUnknown) {
		t.Errorf("crash: %v", err)
	}
	s, _ = NewSender(acc, psBridge(t, "denied"), email.KindOutlookClassic)
	if _, err := s.Send(context.Background(), d); !errors.Is(err, email.ErrAutomationDenied) || errors.Is(err, email.ErrOutcomeUnknown) {
		t.Errorf("denied: %v", err)
	}
}
