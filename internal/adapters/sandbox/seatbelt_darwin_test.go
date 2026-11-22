//go:build darwin

package sandbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/sandbox"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// The fake program is this test binary itself, re-executed with
// --kleia-helper (see TestMain). Under the real profile it runs the probes
// it is given, then serves /health and /probe on the unix socket named by
// --host, like llama-server would. No real model server is involved.

const helperFlag = "--kleia-helper"

func TestMain(m *testing.M) {
	if slicesContains(os.Args, helperFlag) {
		runHelper(os.Args[1:])
		return
	}
	os.Exit(m.Run())
}

func slicesContains(args []string, s string) bool {
	for _, a := range args {
		if a == s {
			return true
		}
	}
	return false
}

func runHelper(args []string) {
	host, noHealth := "", false
	var probes []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--host" && i+1 < len(args):
			host = args[i+1]
		case args[i] == "--no-health":
			noHealth = true
		case strings.HasPrefix(args[i], "--probe="):
			probes = append(probes, strings.TrimPrefix(args[i], "--probe="))
		}
	}
	scratch := filepath.Dir(host)
	pgid, _ := syscall.Getpgid(0)
	_ = os.WriteFile(filepath.Join(scratch, "pid"), []byte(strconv.Itoa(os.Getpid())+" "+strconv.Itoa(pgid)), 0o600)

	results := map[string]bool{} // probe -> succeeded
	for _, p := range probes {
		kind, arg, _ := strings.Cut(p, ":")
		var err error
		switch kind {
		case "dial":
			var c net.Conn
			if c, err = net.DialTimeout("tcp", arg, 2*time.Second); err == nil {
				_ = c.Close()
			}
		case "read":
			_, err = os.ReadFile(arg)
		case "write":
			err = os.WriteFile(arg, []byte("x"), 0o600)
		}
		results[p] = err == nil
	}

	ln, err := net.Listen("unix", host)
	if err != nil {
		os.Stderr.WriteString("listen: " + err.Error() + "\n")
		os.Exit(1)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		if noHealth {
			http.Error(w, "loading", http.StatusServiceUnavailable)
		}
	})
	mux.HandleFunc("/probe", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(results)
	})
	_ = http.Serve(ln, mux)
}

type fixture struct {
	spec      ports.SandboxSpec
	sb        *sandbox.Sandbox
	outside   string // a file the process has no business reading
	sibling   string // a file next to the weights
	dialAddr  string // a local listener the process must not reach
	weights   string
	scratchOK string
}

// newFixture lays out the program (this test binary), the weights, a sibling
// of the weights, a secret elsewhere, and a local TCP listener. Paths are
// resolved: seatbelt matches real paths.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	spec, protected, dirs := layout(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	real := func(p string) string {
		r, err := filepath.EvalSymlinks(p)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	spec.Executable = real(exe)
	spec.ModelPath = real(spec.ModelPath)
	spec.ScratchDir = real(dirs.Sandbox)

	other := t.TempDir()
	f := &fixture{
		spec:    spec,
		sb:      sandbox.New(protected),
		outside: filepath.Join(real(other), "secret.txt"),
		sibling: filepath.Join(filepath.Dir(spec.ModelPath), "sibling.txt"),
		weights: spec.ModelPath,
	}
	for _, p := range []string{f.outside, f.sibling} {
		if err := os.WriteFile(p, []byte("secret"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	f.dialAddr = ln.Addr().String()
	f.scratchOK = filepath.Join(spec.ScratchDir, "note.txt")
	f.spec.Args = []string{
		helperFlag,
		"--probe=dial:1.1.1.1:443",
		"--probe=dial:" + f.dialAddr,
		"--probe=read:" + f.outside,
		"--probe=read:" + f.sibling,
		"--probe=write:" + f.weights,
		"--probe=read:" + f.weights,
		"--probe=write:" + f.scratchOK,
	}
	return f
}

func fetch(t *testing.T, socket, path string, into any) {
	t.Helper()
	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}},
	}
	resp, err := client.Get("http://sandbox" + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if into != nil {
		if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSeatbeltDeniesEgress(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	run, err := f.sb.Start(ctx, f.spec)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = run.Stop(context.Background()) })

	if want := filepath.Join(f.spec.ScratchDir, "listen.sock"); run.Endpoint != want {
		t.Errorf("endpoint %q, want %q", run.Endpoint, want)
	}
	var got map[string]bool
	fetch(t, run.Endpoint, "/probe", &got)

	for probe, wantOK := range map[string]bool{
		"dial:1.1.1.1:443":     false,
		"dial:" + f.dialAddr:   false, // reachable without the sandbox
		"read:" + f.outside:    false,
		"read:" + f.sibling:    false,
		"write:" + f.weights:   false,
		"read:" + f.weights:    true,
		"write:" + f.scratchOK: true,
	} {
		ok, seen := got[probe]
		if !seen {
			t.Errorf("probe %s did not run: %v", probe, got)
		} else if ok != wantOK {
			t.Errorf("probe %s succeeded = %v, want %v", probe, ok, wantOK)
		}
	}
}

// pids reads the process id and group id the helper wrote in the scratch
// folder.
func pids(t *testing.T, scratch string) (pid, pgid int) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(scratch, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Fields(string(data))
	if len(parts) != 2 {
		t.Fatalf("pid file %q", data)
	}
	pid, _ = strconv.Atoi(parts[0])
	pgid, _ = strconv.Atoi(parts[1])
	return pid, pgid
}

// gone reports that no process of the group exists any more, zombie
// included: the process was killed and waited for.
func gone(pid, pgid int) bool {
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) && errors.Is(syscall.Kill(-pgid, 0), syscall.ESRCH)
}

func TestStopReapsProcess(t *testing.T) {
	t.Run("Stop", func(t *testing.T) {
		f := newFixture(t)
		run, err := f.sb.Start(context.Background(), f.spec)
		if err != nil {
			t.Fatal(err)
		}
		pid, pgid := pids(t, f.spec.ScratchDir)
		if pgid == syscall.Getpgrp() {
			t.Fatalf("the process shares Kleia's group %d: killing the group would kill Kleia", pgid)
		}
		if gone(pid, pgid) {
			t.Fatal("the process is not running before Stop")
		}
		if err := run.Stop(context.Background()); err != nil {
			t.Fatal(err)
		}
		if !gone(pid, pgid) {
			t.Errorf("process %d (group %d) still exists after Stop", pid, pgid)
		}
	})

	t.Run("a Start that fails", func(t *testing.T) {
		f := newFixture(t)
		f.spec.Args = append(f.spec.Args, "--no-health") // never ready
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if _, err := f.sb.Start(ctx, f.spec); err == nil {
			t.Fatal("Start succeeded although the program never answered /health")
		}
		pid, pgid := pids(t, f.spec.ScratchDir)
		if !gone(pid, pgid) {
			t.Errorf("process %d (group %d) still exists after the failed Start", pid, pgid)
		}
	})
}

// A refusal happens before any process exists.
func TestRefusedStartSpawnsNothing(t *testing.T) {
	cases := map[string]struct {
		code errcode.Code
		mod  func(f *fixture)
	}{
		"missing model": {errcode.SandboxModelMissing, func(f *fixture) { f.spec.ModelPath += ".nope" }},
		"missing executable": {errcode.SandboxExecutableMissing, func(f *fixture) {
			f.spec.Executable += ".nope"
		}},
		"protected model": {errcode.SandboxModelProtected, func(f *fixture) {
			dir := filepath.Join(filepath.Dir(f.spec.ScratchDir), "models")
			_ = os.MkdirAll(dir, 0o700)
			f.spec.ModelPath = filepath.Join(dir, "w.gguf")
			_ = os.WriteFile(f.spec.ModelPath, []byte("x"), 0o600)
		}},
		"empty protected list": {errcode.SandboxUnavailable, func(f *fixture) { f.sb = sandbox.New(nil) }},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			c.mod(f)
			_, err := f.sb.Start(context.Background(), f.spec)
			_ = wantCode(t, err, c.code)
			if _, statErr := os.Stat(filepath.Join(f.spec.ScratchDir, "pid")); statErr == nil {
				t.Fatal("the program ran: it wrote its pid")
			}
		})
	}
}
