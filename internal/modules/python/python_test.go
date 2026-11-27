package python_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/python"
	"github.com/easycraft/kleia/internal/ports"
)

// fakeRuntime records the run it is given and answers with res, err.
type fakeRuntime struct {
	got ports.PythonRun
	res ports.PythonResult
	err error
}

func (f *fakeRuntime) Run(_ context.Context, run ports.PythonRun) (ports.PythonResult, error) {
	f.got = run
	return f.res, f.err
}

func run(t *testing.T, rt *fakeRuntime, script string) (command.Output, error) {
	t.Helper()
	args, err := json.Marshal(map[string]string{"script": script})
	if err != nil {
		t.Fatal(err)
	}
	return python.New(python.Deps{Runtime: rt}).Run(context.Background(), args)
}

func TestManifestIsOffAndNotPrivileged(t *testing.T) {
	m := python.Manifest()
	if m.ID != python.ID || m.EnabledByDefault || m.Privileged || len(m.Programs) != 0 {
		t.Fatalf("manifest = %+v, want python, off, not privileged", m)
	}
}

func TestDefaultsRunOnTheirOwn(t *testing.T) {
	d := python.Defaults()
	if len(d) != 1 || d[0].Pattern != python.RunName || d[0].Level != ports.LevelAuto {
		t.Fatalf("defaults = %+v", d)
	}
}

func TestSpecLimits(t *testing.T) {
	spec := python.New(python.Deps{}).Spec()
	if spec.Name != python.RunName || spec.Timeout != 60*time.Second || spec.OnceOnly {
		t.Fatalf("spec = %+v, want python.run, 60 s", spec)
	}
	if !strings.Contains(spec.Description, "Prefer this to bash for calculations and data processing") ||
		!strings.Contains(spec.Description, "No network") ||
		!strings.Contains(spec.Description, "csv, json, statistics, decimal, fractions, datetime, re") ||
		!strings.Contains(spec.Description, "time.sleep returns at once and does not wait") {
		t.Fatalf("description = %q", spec.Description)
	}
	if !strings.Contains(string(spec.InputSchema), fmt.Sprintf(`"maxLength": %d`, 32<<10)) {
		t.Fatalf("schema = %s, want a 32 KiB script", spec.InputSchema)
	}
	if got := python.New(python.Deps{Timeout: 3 * time.Second}).Spec().Timeout; got != 3*time.Second {
		t.Fatalf("Deps.Timeout gives %v, want 3s", got)
	}
}

func TestEffectsAreReadOnlyAndTrusted(t *testing.T) {
	e := python.New(python.Deps{}).Effects()
	if e.Impact != command.ReadOnly || e.Output != command.Trusted || e.Source != "" {
		t.Fatalf("effects = %+v", e)
	}
}

func TestRunReturnsTheOutputAndJournalsTheFacts(t *testing.T) {
	rt := &fakeRuntime{res: ports.PythonResult{ExitCode: 0, Stdout: []byte("total: 3\n"), Stderr: []byte("warn\n")}}
	out, err := run(t, rt, "print(1 + 2)")
	if err != nil {
		t.Fatal(err)
	}
	if rt.got.Script != "print(1 + 2)" || !rt.got.Scratch || rt.got.Folder != "" || rt.got.MaxOutput != ports.DefaultMaxOutput {
		t.Fatalf("run = %+v", rt.got)
	}
	if !strings.Contains(out.Text, "total: 3") || !strings.Contains(out.Text, "warn") || strings.Contains(out.Text, "discarded") {
		t.Fatalf("text = %q", out.Text)
	}
	want := map[string]string{"script": "print(1 + 2)", "exit_code": "0", "output_bytes": "14"}
	for k, v := range want {
		if out.Journal[k] != v {
			t.Errorf("journal[%s] = %q, want %q", k, out.Journal[k], v)
		}
	}
}

func TestRunTellsTheScratchWasDiscarded(t *testing.T) {
	rt := &fakeRuntime{res: ports.PythonResult{ExitCode: 1, Stdout: []byte("x\n"), Truncated: true, ScratchWritten: true}}
	out, err := run(t, rt, "pass")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.Text, "discarded") != 1 || !strings.Contains(out.Text, "exit code: 1") || !strings.Contains(out.Text, "cut") {
		t.Fatalf("text = %q", out.Text)
	}
	if out.Journal["exit_code"] != "1" {
		t.Fatalf("journal = %v", out.Journal)
	}
}

func TestRunMemoryLimitHasItsCode(t *testing.T) {
	_, err := run(t, &fakeRuntime{err: fmt.Errorf("adapter: %w", ports.ErrPythonMemoryLimit)}, "x")
	c, ok := errcode.As(err)
	if !ok || c.Code != errcode.PythonMemoryLimit || c.Params["limit"] != "256" {
		t.Fatalf("err = %v, want python.memory_limit {limit: 256}", err)
	}
}

func TestRunPassesOtherFailures(t *testing.T) {
	boom := errors.New("boom")
	_, err := run(t, &fakeRuntime{err: boom}, "x")
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	if _, ok := errcode.As(err); ok {
		t.Fatalf("err = %v carries a code", err)
	}
}

func TestRunRefusesBadArguments(t *testing.T) {
	_, err := python.New(python.Deps{Runtime: &fakeRuntime{}}).Run(context.Background(), json.RawMessage(`[`))
	if !errors.Is(err, command.ErrInvalidArgs) {
		t.Fatalf("err = %v, want ErrInvalidArgs", err)
	}
}
