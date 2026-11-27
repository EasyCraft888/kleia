package cli_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/ports"
)

// moveProfile is locProfile with a destructive move, whose source is
// deleted.
func moveProfile(seen *cli.Call) cli.Profile {
	p := locProfile(seen)
	p.Commands = append(p.Commands, cli.Command{
		Path: []string{"mv"}, Effect: cli.Destructive, Args: 2, ArgKinds: []cli.Kind{cli.LocationIn, cli.LocationOut},
	})
	return p
}

// symlink makes link point at target, or skips the test where the system
// does not let a test make one.
func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no symbolic link here: %v", err)
	}
}

func wantLinks(t *testing.T, err error, path string) {
	t.Helper()
	c, ok := errcode.As(err)
	if !ok || c.Code != errcode.CLILocationHasLinks || c.Params["path"] != path {
		t.Fatalf("err %v, want %s naming %s", err, errcode.CLILocationHasLinks, path)
	}
	if !errors.Is(err, command.ErrInvalidArgs) {
		t.Fatalf("err %v is not a refusal of the arguments", err)
	}
}

// A link already in the destination would let the program write through
// it, past fsguard, which checked the destination's root only.
func TestALocalDestinationHoldingALinkIsRefused(t *testing.T) {
	var seen cli.Call
	r := &scriptedRunner{}
	h, dir := locTool(t, locProfile(&seen), r, cli.Write)
	link := filepath.Join(dir, "inbox", "keys")
	symlink(t, t.TempDir(), link)
	_, err := h.(command.Preparer).Prepare(context.Background(), args("cp", "cloud@a", "inbox"))
	wantLinks(t, err, link)
	_, err = h.Run(context.Background(), args("cp", "cloud@a", "inbox"))
	wantLinks(t, err, link)
	if len(r.got) != 0 {
		t.Fatalf("a refused destination runs nothing, not even the probe: %v", r.got)
	}
	// A source is only read: rclone follows no link without -L.
	if _, err := h.Run(context.Background(), args("cp", "inbox", "cloud@a")); err != nil {
		t.Fatalf("a copy from a folder holding a link: %v", err)
	}
}

func TestTheSourceOfAMoveHoldingALinkIsRefused(t *testing.T) {
	var seen cli.Call
	h, dir := locTool(t, moveProfile(&seen), &scriptedRunner{}, cli.Destructive)
	link := filepath.Join(dir, "out", "deep", "keys")
	symlink(t, t.TempDir(), link)
	_, err := h.Run(context.Background(), args("mv", "out", "cloud@a"))
	wantLinks(t, err, link)
}

func TestALinkFreeOrMissingDestinationRuns(t *testing.T) {
	var seen cli.Call
	r := &scriptedRunner{res: ports.ProcessResult{Stdout: []byte("done")}}
	h, dir := locTool(t, locProfile(&seen), r, cli.Write)
	if err := os.MkdirAll(filepath.Join(dir, "inbox", "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "inbox", "sub", "a.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dest := range []string{"inbox", "new/folder"} {
		if _, err := h.Run(context.Background(), args("cp", "cloud@a", dest)); err != nil {
			t.Fatalf("%s: %v", dest, err)
		}
	}
}

// probeRunner cancels the call while its probe runs, and records the
// probe's deadline.
type probeRunner struct {
	cancel   context.CancelFunc
	deadline time.Duration
	runs     int
}

func (p *probeRunner) Run(ctx context.Context, _ ports.ProcessRequest) (ports.ProcessResult, error) {
	p.runs++
	if d, ok := ctx.Deadline(); ok {
		p.deadline = time.Until(d)
	}
	if p.cancel != nil {
		p.cancel()
	}
	return ports.ProcessResult{Stdout: []byte("cloud: drive")}, nil
}

func TestACallCancelledDuringItsProbeStops(t *testing.T) {
	var seen cli.Call
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &probeRunner{cancel: cancel}
	h, _ := locTool(t, locProfile(&seen), r, cli.Write)
	_, err := h.Run(ctx, args("cp", "cloud@a", "cloud@b"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v, want the context's", err)
	}
	if r.runs != 1 || seen.Command != nil {
		t.Fatalf("%d runs, Refine saw %v: nothing runs after the probe", r.runs, seen.Command)
	}
}

func TestAProbeRunsAtMostThirtySeconds(t *testing.T) {
	var seen cli.Call
	p := locProfile(&seen)
	p.Timeout = 10 * time.Minute
	r := &probeRunner{}
	h, _ := locTool(t, p, r, cli.Write)
	if _, err := h.(command.Preparer).Prepare(context.Background(), args("cp", "cloud@a", "cloud@b")); err != nil {
		t.Fatal(err)
	}
	if r.deadline <= 0 || r.deadline > 30*time.Second {
		t.Fatalf("the probe's deadline is %s away, want at most 30 s", r.deadline)
	}
}
