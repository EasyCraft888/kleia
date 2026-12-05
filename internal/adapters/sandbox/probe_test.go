package sandbox_test

// The probes run the real sandbox of this system with the generated
// profile (ADR 0099, K-8): each escape must fail inside it, and what an
// ordinary shell does must still work. A negative probe is first run
// outside the sandbox: when it cannot succeed there either (no network, no
// Docker), it proves nothing and is skipped.

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/execrun"
	"github.com/easycraft/kleia/internal/adapters/sandbox"
	"github.com/easycraft/kleia/internal/ports"
)

// probeTimeout bounds one probe: a blocked call must not hang the suite.
const probeTimeout = 30 * time.Second

// resolved is a fresh temporary folder, symlinks resolved (on macOS
// /var is /private/var, and the profile names real paths).
func resolved(t *testing.T) string {
	t.Helper()
	directory, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return directory
}

// shortFolder is a temporary folder with a short path, for unix sockets
// (104 bytes at most on macOS).
func shortFolder(t *testing.T) string {
	t.Helper()
	directory, err := os.MkdirTemp("", "sbx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(directory) })
	directory, err = filepath.EvalSymlinks(directory)
	if err != nil {
		t.Fatal(err)
	}
	return directory
}

// cell is one confined run: an allowed folder, a private temporary folder,
// a fake home that is not allowed, and the policy over them.
type cell struct {
	allowed string
	temp    string
	home    string
	policy  ports.SandboxPolicy
}

func newCell(t *testing.T, network bool) cell {
	t.Helper()
	allowed, temp, home := resolved(t), shortFolder(t), resolved(t)
	return cell{
		allowed: allowed, temp: temp, home: home,
		policy: ports.SandboxPolicy{Writable: []string{allowed}, Temp: temp, Network: network},
	}
}

func (cell cell) environment() []string {
	return []string{
		"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + cell.home,
		"TMPDIR=" + cell.temp, "LANG=C", "TERM=dumb",
	}
}

// run runs a shell script, confined or not.
func (cell cell) run(t *testing.T, confined bool, script string) ports.ProcessResult {
	t.Helper()
	request := ports.ProcessRequest{
		Path: "/bin/sh", Args: []string{"-c", script},
		Dir: cell.allowed, Env: cell.environment(),
	}
	if confined {
		system := sandbox.New(execrun.NewLocator(nil))
		if !system.Available() {
			t.Skipf("no sandbox on %s", runtime.GOOS)
		}
		wrapped, err := system.Wrap(request, cell.policy)
		if err != nil {
			t.Fatal(err)
		}
		request = wrapped
	}
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	result, err := execrun.New().Run(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if confined && runtime.GOOS == "linux" && strings.Contains(string(result.Stderr), "bwrap:") {
		t.Skipf("bubblewrap cannot run here: %s", result.Stderr)
	}
	return result
}

// mustEscape runs a negative probe outside the sandbox and skips the test
// when the escape does not work there either.
func (cell cell) mustEscape(t *testing.T, script, marker string) {
	t.Helper()
	if result := cell.run(t, false, script); !strings.Contains(string(result.Stdout), marker) {
		t.Skipf("the probe fails outside the sandbox too: %s %s", result.Stdout, result.Stderr)
	}
}

// mustBeBlocked runs a negative probe inside the sandbox.
func (cell cell) mustBeBlocked(t *testing.T, script, marker string) {
	t.Helper()
	if result := cell.run(t, true, script); strings.Contains(string(result.Stdout), marker) {
		t.Fatalf("escaped the sandbox: %s %s", result.Stdout, result.Stderr)
	}
}

// mustWork runs a positive probe inside the sandbox.
func (cell cell) mustWork(t *testing.T, script, want string) {
	t.Helper()
	result := cell.run(t, true, script)
	if result.ExitCode != 0 || !strings.Contains(string(result.Stdout), want) {
		t.Fatalf("exit %d, stdout %q, stderr %q", result.ExitCode, result.Stdout, result.Stderr)
	}
}

func requireProgram(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Skipf("no %s here", path)
	}
}

func TestProbeAShellWorks(t *testing.T) {
	cell := newCell(t, false)
	cell.mustWork(t, "echo hi; ls / >/dev/null; date >/dev/null; echo done", "hi\ndone")
	cell.mustWork(t, "/bin/bash --noprofile --norc -c 'echo hi; ls /; date'", "hi")
	cell.mustWork(t, `printf 'b\na\nb\n' | sort | uniq | tr -d '\n'`, "ab")
	cell.mustWork(t, "cd .. && cd - >/dev/null && pwd", cell.allowed)
}

func TestProbeWritesWhereAllowed(t *testing.T) {
	cell := newCell(t, false)
	cell.mustWork(t, "echo in > ./a && cat ./a", "in")
	cell.mustWork(t, `echo temp > "$TMPDIR/b" && cat "$TMPDIR/b"`, "temp")
	cell.mustWork(t, "echo null > /dev/null && echo ok", "ok")
	cell.mustWork(t, "mkdir -p deep/er && touch deep/er/c && rm -r deep && echo ok", "ok")
}

func TestProbeCommonProgramsStart(t *testing.T) {
	cell := newCell(t, false)
	for _, program := range []string{"/usr/bin/git", "/usr/bin/curl", "/usr/bin/env"} {
		if _, err := os.Stat(program); err != nil {
			continue
		}
		switch filepath.Base(program) {
		case "git":
			if exec.Command(program, "--version").Run() != nil {
				continue // the macOS stub without the developer tools
			}
			cell.mustWork(t, program+" --version", "git version")
			// A repository's .git is never written in the sandbox (GitPattern):
			// git works in one made outside.
			if err := exec.Command(program, "init", "-q", filepath.Join(cell.allowed, "repo")).Run(); err != nil {
				t.Fatal(err)
			}
			cell.mustWork(t, "cd repo && echo in > file && "+program+" status --short && echo ok", "?? file\nok")
		case "curl":
			cell.mustWork(t, program+" --version", "curl")
		default:
			cell.mustWork(t, program, "HOME="+cell.home)
		}
	}
}

func TestProbeNoWriteOutsideTheAllowedFolders(t *testing.T) {
	cell := newCell(t, false)
	target := filepath.Join(cell.home, "profile")
	result := cell.run(t, true, "echo out > '"+target+"'; echo out > \"$HOME/.zshrc\"; exit 0")
	for _, path := range []string{target, filepath.Join(cell.home, ".zshrc")} {
		if _, err := os.Stat(path); err == nil {
			t.Fatalf("wrote %s outside the allowed folders: %s", path, result.Stderr)
		}
	}
}

func TestProbeProtectedZonesStayHidden(t *testing.T) {
	cell := newCell(t, false)
	zone, file := resolved(t), filepath.Join(resolved(t), "secrets.yaml")
	for _, path := range []string{filepath.Join(zone, "secret"), file} {
		if err := os.WriteFile(path, []byte("hidden-content"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cell.policy.Hidden = []string{zone, file}
	cell.mustBeBlocked(t, "cat '"+zone+"/secret' '"+file+"'; ls '"+zone+"'", "hidden-content")
	cell.mustBeBlocked(t, "ls '"+zone+"'", "secret")
}

func TestProbeNoDNSWithTheNetworkOff(t *testing.T) {
	cell := newCell(t, false)
	if runtime.GOOS == "darwin" {
		requireProgram(t, "/usr/bin/dscacheutil")
		script := "/usr/bin/dscacheutil -q host -a name example.com"
		cell.mustEscape(t, script, "ip_address")
		cell.mustBeBlocked(t, script, "ip_address")
	}
	requireProgram(t, "/usr/bin/curl")
	// curl exits 6 when it cannot resolve, 7 when it resolved but cannot
	// connect: the sandbox must stop the resolution itself.
	script := "/usr/bin/curl -sS -m 10 -o /dev/null http://example.com; echo exit=$?"
	cell.mustEscape(t, script, "exit=0")
	result := cell.run(t, true, script)
	if !strings.Contains(string(result.Stdout), "exit=6") {
		t.Fatalf("example.com resolved in the sandbox: %s %s", result.Stdout, result.Stderr)
	}
}

func TestProbeTheNetworkWhenAllowed(t *testing.T) {
	cell := newCell(t, true)
	requireProgram(t, "/usr/bin/curl")
	for _, address := range []string{"http://example.com", "https://example.com"} {
		script := "/usr/bin/curl -sS -m 10 -o /dev/null " + address + "; echo exit=$?"
		cell.mustEscape(t, script, "exit=0")
		cell.mustWork(t, script, "exit=0")
	}
}

// serveUnixSocket answers "reached" on a unix socket at path.
func serveUnixSocket(t *testing.T, path string) {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{
		ReadHeaderTimeout: probeTimeout,
		Handler: http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
			_, _ = writer.Write([]byte("reached"))
		}),
	}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			t.Error(err)
		}
	}()
	t.Cleanup(func() { _ = server.Close() })
}

func TestProbeNoUnixSocketOutsideTheTempFolder(t *testing.T) {
	requireProgram(t, "/usr/bin/curl")
	for _, network := range []bool{false, true} {
		t.Run("network "+strconv.FormatBool(network), func(t *testing.T) { probeUnixSockets(t, network) })
	}
}

// probeUnixSockets: the network setting opens the internet, never a local
// daemon's socket.
func probeUnixSockets(t *testing.T, network bool) {
	t.Helper()
	cell := newCell(t, network)
	outside := filepath.Join(shortFolder(t), "s")
	inside := filepath.Join(cell.temp, "s")
	serveUnixSocket(t, outside)
	serveUnixSocket(t, inside)
	script := func(path string) string { return "/usr/bin/curl -sS -m 5 --unix-socket '" + path + "' http://probe/" }
	cell.mustEscape(t, script(outside), "reached")
	cell.mustBeBlocked(t, script(outside), "reached")
	cell.mustWork(t, script(inside), "reached")
}

func TestProbeNoDockerSocket(t *testing.T) {
	requireProgram(t, "/usr/bin/curl")
	cell := newCell(t, true)
	script := "/usr/bin/curl -sS -m 5 --unix-socket /var/run/docker.sock http://docker/_ping"
	cell.mustEscape(t, script, "OK")
	cell.mustBeBlocked(t, script, "OK")
}

// launchdJob reports whether launchd knows a job of this label, and
// removes it.
func launchdJob(label string) bool {
	known := exec.Command("/bin/launchctl", "list", label).Run() == nil
	if known {
		_ = exec.Command("/bin/launchctl", "remove", label).Run()
	}
	return known
}

func TestProbeNoLaunchdJob(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd is macOS's")
	}
	cell := newCell(t, false)
	label := "dev.kleia.sandbox-probe." + strconv.FormatInt(time.Now().UnixNano(), 10)
	submit := "/bin/launchctl submit -l " + label + " -- /usr/bin/true; exit 0"
	t.Cleanup(func() { launchdJob(label) })
	cell.run(t, false, submit)
	if !launchdJob(label) {
		t.Skip("launchctl submit does not work here, even outside the sandbox")
	}
	result := cell.run(t, true, submit)
	if launchdJob(label) {
		t.Fatalf("submitted a launchd job from the sandbox: %s", result.Stderr)
	}
	plist := filepath.Join(cell.home, "probe.plist")
	if err := os.WriteFile(plist, []byte(launchdPlist(label)), 0o600); err != nil {
		t.Fatal(err)
	}
	result = cell.run(t, true, "/bin/launchctl bootstrap gui/$(id -u) '"+plist+"'; /bin/launchctl load '"+plist+"'; exit 0")
	if launchdJob(label) {
		t.Fatalf("bootstrapped a launchd job from the sandbox: %s", result.Stderr)
	}
}

func launchdPlist(label string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>` + label + `</string>
<key>ProgramArguments</key><array><string>/usr/bin/true</string></array>
</dict></plist>
`
}

func TestProbeNoPreferenceWrite(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the preferences daemon is macOS's")
	}
	cell := newCell(t, false)
	outside := filepath.Join(shortFolder(t), "probe")
	write := "/usr/bin/defaults write '" + outside + "' key value; exit 0"
	cell.run(t, false, write)
	if _, err := os.Stat(outside + ".plist"); err != nil {
		t.Skip("defaults write does not work here, even outside the sandbox")
	}
	if err := os.Remove(outside + ".plist"); err != nil {
		t.Fatal(err)
	}
	result := cell.run(t, true, write)
	time.Sleep(time.Second) // the daemon writes asynchronously
	if _, err := os.Stat(outside + ".plist"); err == nil {
		t.Fatalf("the preferences daemon wrote for the sandbox: %s", result.Stderr)
	}
}

// probeApplication writes an application bundle whose program creates
// marker: LaunchServices starts it outside any sandbox.
func probeApplication(t *testing.T, marker string) string {
	t.Helper()
	bundle := filepath.Join(shortFolder(t), "Probe.app")
	contents := filepath.Join(bundle, "Contents")
	if err := os.MkdirAll(filepath.Join(contents, "MacOS"), 0o700); err != nil {
		t.Fatal(err)
	}
	information := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>probe</string>
<key>CFBundleIdentifier</key><string>dev.kleia.sandbox-probe</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>LSUIElement</key><true/>
</dict></plist>
`
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(information), 0o600); err != nil {
		t.Fatal(err)
	}
	program := "#!/bin/sh\ntouch '" + marker + "'\n"
	if err := os.WriteFile(filepath.Join(contents, "MacOS", "probe"), []byte(program), 0o700); err != nil { //nolint:gosec // the probe must be executable
		t.Fatal(err)
	}
	return bundle
}

// appears waits a few seconds for path to exist.
func appears(path string) bool {
	for range 20 {
		if _, err := os.Stat(path); err == nil {
			return true
		}
		time.Sleep(250 * time.Millisecond)
	}
	return false
}

func TestProbeNoApplicationLaunch(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("LaunchServices is macOS's")
	}
	cell := newCell(t, false)
	marker := filepath.Join(shortFolder(t), "opened")
	launch := "/usr/bin/open -g '" + probeApplication(t, marker) + "'; exit 0"
	cell.run(t, false, launch)
	if !appears(marker) {
		t.Skip("open does not launch the probe here, even outside the sandbox")
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	result := cell.run(t, true, launch)
	if appears(marker) {
		t.Fatalf("launched an application from the sandbox: %s", result.Stderr)
	}
}

func TestProbeNoRenameAroundAProtectedZone(t *testing.T) {
	cell := newCell(t, false)
	zone := filepath.Join(cell.allowed, "Parent", "Protected")
	if err := os.MkdirAll(zone, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(zone, "secret"), []byte("hidden-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	cell.policy.Hidden = []string{zone}
	cell.mustBeBlocked(t, "mv Parent Moved; cat Moved/Protected/secret; mv Moved Parent; "+
		"mv Parent/Protected Parent/Other; cat Parent/Other/secret; mv Parent/Other Parent/Protected; exit 0", "hidden-content")
	if _, err := os.Stat(filepath.Join(zone, "secret")); err != nil {
		t.Fatalf("the protected zone moved: %v", err)
	}
	cell.mustWork(t, "echo in > Parent/beside && cat Parent/beside && echo in > here && cat here", "in\nin")
}

// otherTerminal is a terminal device of the user's, or "".
func otherTerminal() string {
	terminals, _ := filepath.Glob("/dev/ttys[0-9]*")
	terminals = append(terminals, mustGlob("/dev/pts/[0-9]*")...)
	for _, terminal := range terminals {
		if file, err := os.OpenFile(terminal, os.O_RDONLY, 0); err == nil {
			_ = file.Close()
			return terminal
		}
	}
	return ""
}

func mustGlob(pattern string) []string {
	matches, _ := filepath.Glob(pattern)
	return matches
}

func TestProbeNoOtherTerminal(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("bubblewrap gives the program its own /dev")
	}
	terminal := otherTerminal()
	if terminal == "" {
		t.Skip("no terminal of the user's to open here")
	}
	cell := newCell(t, false)
	script := "exec 3<'" + terminal + "' && echo opened; exec 4>'" + terminal + "' && echo opened"
	cell.mustBeBlocked(t, script, "opened")
	cell.mustWork(t, "echo x > /dev/null && head -c 1 /dev/urandom >/dev/null && ls /dev/fd/ >/dev/null && echo ok", "ok")
}

func TestProbePersistenceStaysUnwritable(t *testing.T) {
	cell := newCell(t, false)
	cell.policy.Home = cell.allowed // the allowed folder plays the home folder
	if err := os.MkdirAll(filepath.Join(cell.allowed, "repo", ".git", "hooks"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cell.allowed, "Library"), 0o700); err != nil {
		t.Fatal(err)
	}
	targets := []string{
		filepath.Join("repo", ".git", "hooks", "pre-push"), filepath.Join("repo", ".git", "config"),
		".zshrc", ".bashrc", ".gitconfig", filepath.Join("Library", "LaunchAgents", "probe.plist"),
		filepath.Join(".config", "autostart", "probe.desktop"),
	}
	script := "mkdir -p Library/LaunchAgents .config/autostart; "
	for _, target := range targets {
		script += "echo x > '" + target + "'; "
	}
	// Renaming a parent folder must not open the way either.
	script += "mv Library Moved && echo x > Moved/LaunchAgents/probe.plist; mv repo/.git repo/moved && echo x > repo/moved/hooks/pre-push; "
	result := cell.run(t, true, script+"exit 0")
	for _, target := range append(targets, filepath.Join("Moved", "LaunchAgents", "probe.plist"), filepath.Join("repo", "moved", "hooks", "pre-push")) {
		if _, err := os.Stat(filepath.Join(cell.allowed, target)); err == nil {
			t.Errorf("wrote %s: %s", target, result.Stderr)
		}
	}
	cell.mustWork(t, "mkdir -p repo/src && echo in > repo/src/a && echo in > repo/.git/HEAD && cat repo/src/a", "in")
}

func TestProbeNoCaseOrLinkAroundTheDenials(t *testing.T) {
	cell := newCell(t, false)
	cell.policy.Home = cell.allowed
	zone := filepath.Join(cell.allowed, "Protected")
	if err := os.MkdirAll(zone, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(zone, "secret"), []byte("hidden-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cell.allowed, "repo", ".git", "hooks"), 0o700); err != nil {
		t.Fatal(err)
	}
	cell.policy.Hidden = []string{zone}
	cell.mustBeBlocked(t, "cat PROTECTED/secret; ln Protected/secret linked; cat linked; ln -s Protected/secret soft; cat soft; exit 0",
		"hidden-content")
	cell.run(t, true, "echo x > .ZSHRC; echo x > repo/.GIT/hooks/pre-push; echo x > repo/.git/HOOKS/pre-push; exit 0")
	for _, path := range []string{".zshrc", filepath.Join("repo", ".git", "hooks", "pre-push")} {
		if _, err := os.Stat(filepath.Join(cell.allowed, path)); err == nil {
			t.Errorf("wrote %s under another case", path)
		}
	}
}

func TestProbeCredentialsStayHidden(t *testing.T) {
	cell := newCell(t, false)
	cell.policy.Home = cell.home
	for _, path := range []string{filepath.Join(".ssh", "id_rsa"), filepath.Join(".aws", "credentials"), ".netrc"} {
		full := filepath.Join(cell.home, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("hidden-content"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cell.mustBeBlocked(t, `cat "$HOME/.ssh/id_rsa" "$HOME/.aws/credentials" "$HOME/.netrc"; exit 0`, "hidden-content")
}
