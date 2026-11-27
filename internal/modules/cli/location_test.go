package cli_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/ports"
)

// scriptedRunner answers the probe with probe, any other run with res, and
// records every request.
type scriptedRunner struct {
	probe    ports.ProcessResult
	probeErr error
	res      ports.ProcessResult
	got      []ports.ProcessRequest
}

func (s *scriptedRunner) Run(_ context.Context, req ports.ProcessRequest) (ports.ProcessResult, error) {
	s.got = append(s.got, req)
	if len(req.Args) > 0 && req.Args[0] == "remotes" {
		return s.probe, s.probeErr
	}
	return s.res, nil
}

const probeSecret = "cloud: drive token-in-probe"

// locProfile has a command whose positionals are a source and a
// destination, local or remote ("name@path"), and a probe.
func locProfile(seen *cli.Call) cli.Profile {
	return cli.Profile{
		ID: "sync", Binary: "sync", Description: "Copies.",
		FixedArgs: []string{"--quiet"},
		Commands: []cli.Command{
			{Path: []string{"cp"}, Effect: cli.Write, Args: 2, ArgKinds: []cli.Kind{cli.LocationIn, cli.LocationOut}},
			{Path: []string{"cat"}, Effect: cli.Read, Args: -1, ArgKinds: []cli.Kind{cli.PathIn}},
		},
		Remote: func(arg string) (string, bool) {
			name, _, ok := strings.Cut(arg, "@")
			return name, ok
		},
		Probe:       []string{"remotes"},
		ProbeFailed: errcode.RcloneProbeFailed,
		Refine: func(call *cli.Call, _ json.RawMessage, _ *fsguard.Guard) error {
			*seen = *call
			return nil
		},
	}
}

func locTool(t *testing.T, p cli.Profile, r ports.ProcessRunner, class cli.Effect) (command.Handler, string) {
	t.Helper()
	dir := t.TempDir()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := cli.Deps{Runner: r, Locator: fakeLocator{}, Settings: func() ports.Settings {
		return ports.Settings{AllowedFolders: []string{resolved}}
	}}
	for _, h := range cli.Handlers(p, d) {
		if h.Spec().Name == cli.ToolName(p.ID, class) {
			return h, resolved
		}
	}
	t.Fatalf("no tool of class %s", class)
	return nil, ""
}

func TestALocationIsARemoteOrACheckedPath(t *testing.T) {
	var seen cli.Call
	r := &scriptedRunner{probe: ports.ProcessResult{Stdout: []byte(probeSecret)}, res: ports.ProcessResult{Stdout: []byte("done")}}
	h, dir := locTool(t, locProfile(&seen), r, cli.Write)
	prep, err := h.(command.Preparer).Prepare(context.Background(), args("cp", "cloud@a/b", "inbox"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"cp", "--quiet", "cloud@a/b", filepath.Join(dir, "inbox")}; !slices.Equal(seen.Argv, want) {
		t.Fatalf("argv %q, want %q", seen.Argv, want)
	}
	if !slices.Equal(seen.Remotes, []string{"cloud"}) || string(seen.Probe) != probeSecret {
		t.Fatalf("remotes %q, probe %q", seen.Remotes, seen.Probe)
	}
	for k, v := range prep.Details {
		if strings.Contains(v, "token-in-probe") {
			t.Fatalf("the probe reached the detail %s", k)
		}
	}
	out, err := h.Run(context.Background(), args("cp", "cloud@a/b", "cloud@c"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.Text, "token-in-probe") || !strings.Contains(out.Text, "done") {
		t.Fatalf("the model reads %q", out.Text)
	}
	if !slices.Equal(seen.Remotes, []string{"cloud"}) {
		t.Fatalf("a remote is recorded once: %q", seen.Remotes)
	}
	// The probe runs in Prepare and in Run, with the fixed arguments.
	var probes int
	for _, req := range r.got {
		if req.Args[0] == "remotes" {
			probes++
			if !slices.Equal(req.Args, []string{"remotes", "--quiet"}) {
				t.Fatalf("probe %q", req.Args)
			}
		}
	}
	if probes != 2 {
		t.Fatalf("%d probes, want 2", probes)
	}
}

func TestALocalCallNeedsNoProbe(t *testing.T) {
	var seen cli.Call
	r := &scriptedRunner{probeErr: errors.New("never")}
	h, dir := locTool(t, locProfile(&seen), r, cli.Write)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Run(context.Background(), args("cp", "a.txt", "b.txt")); err != nil {
		t.Fatal(err)
	}
	if len(r.got) != 1 || seen.Probe != nil || len(seen.Remotes) != 0 {
		t.Fatalf("runs %v, probe %q", r.got, seen.Probe)
	}
}

func TestALocalLocationGoesThroughFsguard(t *testing.T) {
	var seen cli.Call
	r := &scriptedRunner{}
	h, _ := locTool(t, locProfile(&seen), r, cli.Write)
	outside := t.TempDir()
	for _, argv := range [][]string{{"cp", outside, "cloud@x"}, {"cp", "cloud@x", filepath.Join(outside, "y")}} {
		_, err := h.Run(context.Background(), args(argv...))
		if c, ok := errcode.As(err); !ok || c.Code != errcode.FilesOutsideFolders {
			t.Fatalf("%q: %v", argv, err)
		}
	}
	if len(r.got) != 0 {
		t.Fatalf("a refused path runs nothing, not even the probe: %v", r.got)
	}
}

func TestALocationInHoldingAProtectedZoneIsRefused(t *testing.T) {
	var seen cli.Call
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	zone := filepath.Join(dir, "Kleia")
	if err := os.Mkdir(zone, 0o700); err != nil {
		t.Fatal(err)
	}
	d := cli.Deps{Runner: &scriptedRunner{}, Locator: fakeLocator{}, Protected: []string{zone},
		Settings: func() ports.Settings { return ports.Settings{AllowedFolders: []string{dir}} }}
	h := cli.Handlers(locProfile(&seen), d)[1]
	_, err = h.Run(context.Background(), args("cp", dir, "cloud@backup"))
	if c, ok := errcode.As(err); !ok || c.Code != errcode.FilesProtectedZone {
		t.Fatalf("uploading a folder that holds a protected zone: %v", err)
	}
}

func TestTheLastArgKindRepeats(t *testing.T) {
	var seen cli.Call
	h, dir := locTool(t, locProfile(&seen), &scriptedRunner{}, cli.Read)
	for _, name := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Run(context.Background(), args("cat", "a", "b", "-")); err != nil {
		t.Fatal(err)
	}
	if want := []string{filepath.Join(dir, "a"), filepath.Join(dir, "b"), "-"}; !slices.Equal(seen.Args, want) {
		t.Fatalf("args %q, want %q", seen.Args, want)
	}
	_, err := h.Run(context.Background(), args("cat", "a", t.TempDir()))
	if c, ok := errcode.As(err); !ok || c.Code != errcode.FilesOutsideFolders {
		t.Fatalf("the second path is checked too: %v", err)
	}
}

func TestAFailedProbeHasTheProfileCode(t *testing.T) {
	for name, r := range map[string]*scriptedRunner{
		"exit":  {probe: ports.ProcessResult{ExitCode: 1, Stderr: []byte("boom")}},
		"start": {probeErr: ports.ErrProcessStart},
	} {
		var seen cli.Call
		h, _ := locTool(t, locProfile(&seen), r, cli.Write)
		_, err := h.(command.Preparer).Prepare(context.Background(), args("cp", "cloud@a", "cloud@b"))
		if c, ok := errcode.As(err); !ok || c.Code != errcode.RcloneProbeFailed {
			t.Fatalf("%s: %v", name, err)
		}
	}
	var seen cli.Call
	p := locProfile(&seen)
	p.ProbeFailed = ""
	h, _ := locTool(t, p, &scriptedRunner{probe: ports.ProcessResult{ExitCode: 2}}, cli.Write)
	_, err := h.Run(context.Background(), args("cp", "cloud@a", "cloud@b"))
	if c, ok := errcode.As(err); !ok || c.Code != errcode.CLIProcessFailed {
		t.Fatalf("default code: %v", err)
	}
}

func TestInspectReadsTheProbe(t *testing.T) {
	var seen cli.Call
	p := locProfile(&seen)
	p.Inspect = func(res ports.ProcessResult) error {
		if res.ExitCode == 3 {
			return errcode.New(errcode.RcloneConfigLocked)
		}
		return nil
	}
	h, _ := locTool(t, p, &scriptedRunner{probe: ports.ProcessResult{ExitCode: 3}}, cli.Write)
	_, err := h.Run(context.Background(), args("cp", "cloud@a", "cloud@b"))
	if c, ok := errcode.As(err); !ok || c.Code != errcode.RcloneConfigLocked {
		t.Fatalf("err %v", err)
	}
}

func TestAProbeOfAMissingProgram(t *testing.T) {
	var seen cli.Call
	p := locProfile(&seen)
	d := cli.Deps{Runner: &scriptedRunner{}, Locator: fakeLocator{err: ports.ErrBinaryMissing},
		Settings: func() ports.Settings { return ports.Settings{AllowedFolders: []string{t.TempDir()}} }}
	_, err := cli.Handlers(p, d)[1].(command.Preparer).Prepare(context.Background(), args("cp", "cloud@a", "cloud@b"))
	if c, ok := errcode.As(err); !ok || c.Code != errcode.CLIBinaryMissing {
		t.Fatalf("err %v", err)
	}
}

func TestCheckWantsARemoteHookForALocation(t *testing.T) {
	var seen cli.Call
	p := locProfile(&seen)
	if err := cli.Check(p); err != nil {
		t.Fatal(err)
	}
	p.Remote = nil
	if err := cli.Check(p); err == nil {
		t.Fatal("a Location kind without Remote hook passes")
	}
	q := profile()
	if err := cli.Check(q); err != nil {
		t.Fatal(err)
	}
	q.Commands[0].Flags[1].Kind = cli.LocationOut
	q.Remote = locProfile(&seen).Remote
	if err := cli.Check(q); err == nil {
		t.Fatal("a flag that takes a location passes")
	}
}

func TestWithoutARemoteHookEveryLocationIsLocal(t *testing.T) {
	var seen cli.Call
	p := locProfile(&seen)
	p.Remote = nil
	r := &scriptedRunner{}
	h, _ := locTool(t, p, r, cli.Write)
	// "cloud@a" is a file name in the folder: checked, and no probe runs.
	if _, err := h.Run(context.Background(), args("cp", "cloud@a", "b")); err != nil {
		t.Fatalf("err %v", err)
	}
	if len(r.got) != 1 || len(seen.Remotes) != 0 {
		t.Fatalf("runs %v, remotes %q", r.got, seen.Remotes)
	}
}
