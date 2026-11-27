package mailapp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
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
