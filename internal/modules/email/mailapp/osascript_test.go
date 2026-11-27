package mailapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/appscript"
	"github.com/easycraft/kleia/internal/modules/email"
)

// The test binary stands in for osascript when helperEnv is set: it does
// what the variable says, with the arguments osascript would get.
const helperEnv = "KLEIA_MAILAPP_HELPER"

func TestMain(m *testing.M) {
	if mode := os.Getenv(helperEnv); mode != "" {
		os.Exit(helper(mode, os.Args[1:]))
	}
	if mode := os.Getenv(psHelperEnv); mode != "" {
		os.Exit(psHelper(mode, os.Args[1:]))
	}
	os.Exit(m.Run())
}

// helper acts as osascript: "echo" prints its JSON argument back as the
// data of an answer, "denied" fails as macOS refusing the Apple event,
// "sleep" never answers, "silent" prints nothing.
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
	case "sleep":
		time.Sleep(time.Minute)
	case "silent":
	}
	return 0
}

func helperBridge(t *testing.T, mode string) OSAScript {
	t.Helper()
	t.Setenv(helperEnv, mode)
	return OSAScript{path: os.Args[0]}
}

func TestTheScriptsAreTheEmbeddedOnes(t *testing.T) {
	for _, s := range []Script{AppleAccounts, AppleList, AppleSearch, AppleGet, AppleHeaders, AppleSend} {
		src, err := Source(s)
		if err != nil || !bytes.HasPrefix(src, []byte("// Prelude of every Apple Mail script")) {
			t.Errorf("%s: %v", s, err)
		}
	}
	for _, s := range []Script{OutlookAccounts, OutlookList, OutlookSearch, OutlookGet, OutlookHeaders, OutlookSend} {
		src, err := Source(s)
		if err != nil || !bytes.HasPrefix(src, []byte("# Prelude of every classic Outlook script")) {
			t.Errorf("%s: %v", s, err)
		}
	}
	if _, err := Source("appleNothing"); err == nil {
		t.Error("a script outside the set")
	}
	if err := (OSAScript{path: os.Args[0]}).Run(context.Background(), AppleSend, strings.Repeat("x", MaxPayload), nil); !errors.Is(err, ErrPayloadTooLarge) {
		t.Errorf("payload: %v", err)
	}
}

func TestOSAScriptRunsAndReadsTheAnswer(t *testing.T) {
	var out struct {
		Account string `json:"account"`
	}
	if err := helperBridge(t, "echo").Run(context.Background(), AppleList, map[string]string{"account": "A-1"}, &out); err != nil || out.Account != "A-1" {
		t.Errorf("echo: %+v, %v", out, err)
	}
	if err := helperBridge(t, "denied").Run(context.Background(), AppleList, struct{}{}, nil); !errors.Is(err, ErrAutomationDenied) {
		t.Errorf("denied: %v", err)
	}
	if err := helperBridge(t, "unavailable").Run(context.Background(), AppleList, struct{}{}, nil); !errors.Is(err, ErrAppUnavailable) {
		t.Errorf("unavailable: %v", err)
	}
	if err := helperBridge(t, "silent").Run(context.Background(), AppleList, struct{}{}, nil); err == nil {
		t.Error("an empty answer")
	}
	if err := (OSAScript{path: "/nonexistent/osascript"}).Run(context.Background(), AppleList, struct{}{}, nil); !errors.Is(err, ErrAppUnavailable) {
		t.Errorf("no interpreter: %v", err)
	}
	done, cancel := context.WithCancel(context.Background())
	cancel()
	if err := helperBridge(t, "echo").Run(done, AppleList, struct{}{}, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled before: %v", err)
	}
}

func TestTheAppNotAnsweringBeforeTheDeadlineIsUnreachable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := helperBridge(t, "sleep").Run(ctx, AppleList, struct{}{}, nil)
	if !errors.Is(err, email.ErrUnreachable) || !errors.Is(err, ErrNoAnswer) {
		t.Errorf("no answer: %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Errorf("the run was not stopped: %v", time.Since(start))
	}
}

func TestDecode(t *testing.T) {
	var out map[string]int
	if err := Decode([]byte(`{"ok": true, "data": {"n": 1}}`+"\n"), &out); err != nil || out["n"] != 1 {
		t.Errorf("data: %v, %v", out, err)
	}
	for code, want := range codes {
		if err := Decode([]byte(`{"error": "`+code+`"}`), nil); !errors.Is(err, want) {
			t.Errorf("%s: %v", code, err)
		}
	}
	if err := Decode([]byte(`{"error": "failed"}`), nil); err == nil || !strings.Contains(err.Error(), "(failed)") {
		t.Errorf("failed: %v", err)
	}
	if err := Decode([]byte(`{"error": "Secret Text!"}`), nil); err == nil || strings.Contains(err.Error(), "Secret") {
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
}

type fakeInfo struct {
	fs.FileInfo
	dir bool
}

func (f fakeInfo) IsDir() bool { return f.dir }

func TestDetectNeverAsksTheApp(t *testing.T) {
	var asked []string
	stat := func(dir bool, err error) probes {
		return probes{
			stat: func(p string) (fs.FileInfo, error) {
				asked = append(asked, p)
				return fakeInfo{dir: dir}, err
			},
			registered: func(id string) bool {
				asked = append(asked, id)
				return false
			},
		}
	}
	if got := detect("darwin", stat(true, nil)); !got[email.KindAppleMail] || got[email.KindOutlookClassic] {
		t.Errorf("mac with Mail: %v", got)
	}
	if len(asked) != 1 || asked[0] != "/System/Applications/Mail.app" {
		t.Errorf("looked at %q", asked)
	}
	if got := detect("darwin", stat(false, nil)); got[email.KindAppleMail] {
		t.Errorf("a file: %v", got)
	}
	if got := detect("darwin", stat(true, fs.ErrNotExist)); got[email.KindAppleMail] {
		t.Errorf("no Mail: %v", got)
	}
	asked = nil
	if got := detect("linux", stat(true, nil)); got[email.KindAppleMail] || got[email.KindOutlookClassic] {
		t.Errorf("linux: %v", got)
	}
	if len(asked) != 0 {
		t.Errorf("looked at %q on Linux", asked)
	}
	first := Detect()
	first[email.KindAppleMail] = !first[email.KindAppleMail]
	if Detect()[email.KindAppleMail] == first[email.KindAppleMail] {
		t.Error("Detect hands out its own map")
	}
}

func TestDetectFindsClassicOutlookByItsCOMClassOnly(t *testing.T) {
	var asked []string
	on := func(registered bool) probes {
		return probes{
			stat: func(p string) (fs.FileInfo, error) {
				asked = append(asked, p)
				return fakeInfo{dir: true}, nil
			},
			registered: func(id string) bool {
				asked = append(asked, id)
				return registered
			},
		}
	}
	if got := detect("windows", on(true)); !got[email.KindOutlookClassic] || got[email.KindAppleMail] {
		t.Errorf("Windows with classic Outlook: %v", got)
	}
	if len(asked) != 1 || asked[0] != "Outlook.Application" {
		t.Errorf("looked at %q", asked)
	}
	if got := detect("windows", on(false)); got[email.KindOutlookClassic] {
		t.Errorf("Windows without classic Outlook (or with New Outlook only): %v", got)
	}
	asked = nil
	if got := detect("darwin", on(true)); got[email.KindOutlookClassic] {
		t.Errorf("a registered class off Windows: %v", got)
	}
	if len(asked) != 1 || asked[0] != "/System/Applications/Mail.app" {
		t.Errorf("looked at %q on macOS", asked)
	}
	if appscript.COMRegistered("Outlook.Application") && runtime.GOOS != "windows" {
		t.Error("a COM class off Windows")
	}
}
