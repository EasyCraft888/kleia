package files

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

// quote is s as a JSON string: a Windows path's backslashes escaped.
func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func targetsOf(t *testing.T, h command.Targeter, args string) []string {
	t.Helper()
	got, err := h.Targets(context.Background(), json.RawMessage(args))
	if err != nil {
		t.Fatal(err)
	}
	if got.Accounts != nil || got.Recipients != nil {
		t.Errorf("a files tool declares accounts or recipients: %+v", got)
	}
	return got.Folders
}

// TestTargetsResolveLikeRun: each files tool tells the paths it touches,
// absolute, relative ones against the first allowed folder, links resolved.
func TestTargetsResolveLikeRun(t *testing.T) {
	f := newFixture(t)
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := f.write(t, "a.txt", "x")
	if err := os.Symlink(outside, filepath.Join(f.root, "link")); err != nil {
		t.Skip("no symbolic links:", err)
	}
	cases := []struct {
		name string
		h    command.Targeter
		args string
		want []string
	}{
		{"read, relative", &Read{deps: f.deps}, `{"path":"a.txt"}`, []string{a}},
		{"read, through a link", &Read{deps: f.deps}, `{"path":"link/b.txt"}`, []string{filepath.Join(outside, "b.txt")}},
		{"create, a new file", &Create{deps: f.deps}, `{"path":"new/c.txt","content":""}`, []string{filepath.Join(f.root, "new", "c.txt")}},
		{"create, outside", &Create{deps: f.deps}, `{"path":` + quote(filepath.Join(outside, "c.txt")) + `,"content":""}`, []string{filepath.Join(outside, "c.txt")}},
		{"move: the destination, the source and its entry", &Move{deps: f.deps}, `{"from":"link","to":"b.txt"}`,
			[]string{filepath.Join(f.root, "b.txt"), outside, filepath.Join(f.root, "link")}},
		{"delete, every path", &Delete{deps: f.deps}, `{"paths":["a.txt"]}`, []string{a, a}},
		{"search, a folder", &Search{deps: f.deps}, `{"name":"*","folder":"link"}`, []string{outside}},
		{"search, every allowed folder", &Search{deps: f.deps}, `{"name":"*"}`, []string{f.root}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := targetsOf(t, c.h, c.args); !slices.Equal(got, c.want) {
				t.Errorf("targets %q, want %q", got, c.want)
			}
		})
	}
}

func TestTargetsDeclareFoldersEvenWithout(t *testing.T) {
	f := newFixture(t)
	f.settings.AllowedFolders = nil
	if got := targetsOf(t, &Search{deps: f.deps}, `{"name":"*"}`); got == nil || len(got) != 0 {
		t.Errorf("no folder: %q, want declared and empty", got)
	}
	// Unreadable allowed folders: the paths resolve without them.
	f.settings.AllowedFolders = []string{"\x00bad"}
	if got := targetsOf(t, &Read{deps: f.deps}, `{"path":`+quote(filepath.Join(f.root, "a"))+`}`); len(got) != 1 || got[0] != filepath.Join(f.root, "a") {
		t.Errorf("unreadable folders: %q", got)
	}
}

func TestTargetsRefuseUnreadableArguments(t *testing.T) {
	f := newFixture(t)
	for _, h := range []command.Targeter{&Search{deps: f.deps}, &Read{deps: f.deps}, &Create{deps: f.deps}, &Move{deps: f.deps}, &Delete{deps: f.deps}} {
		if _, err := h.Targets(context.Background(), json.RawMessage(`[`)); !errors.Is(err, command.ErrInvalidArgs) {
			t.Errorf("%T: %v", h, err)
		}
	}
	g, err := f.deps.Guard(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := resolvePath(g, ""); got != "" {
		t.Errorf("an unresolvable path: %q", got)
	}
}

// TestCreateConstrainedByFolder: through the core, a files.create inside the
// rule's folder runs on its own, outside it asks (ADR 0079).
func TestCreateConstrainedByFolder(t *testing.T) {
	f := newFixture(t)
	inside := filepath.Join(f.root, "Projects")
	if err := os.MkdirAll(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	rule := ports.PermissionRule{Pattern: CreateName, Level: ports.LevelAuto, Constraints: &ports.Constraints{Folders: []string{inside}}}
	res, asked := f.runWith(t, &Create{deps: f.deps}, rule, `{"path":"Projects/a.txt","content":"x"}`)
	if res.Status != command.StatusSuccess || asked {
		t.Fatalf("inside: %+v, asked %v", res, asked)
	}
	res, asked = f.runWith(t, &Create{deps: f.deps}, rule, `{"path":"b.txt","content":"x"}`)
	if res.Status != command.StatusSuccess || !asked {
		t.Fatalf("outside: %+v, asked %v", res, asked)
	}
}

// runWith runs h through a core whose only rule is rule, approving every
// request; asked tells whether one was made.
func (f *fixture) runWith(t *testing.T, h command.Handler, rule ports.PermissionRule, args string) (command.Result, bool) {
	t.Helper()
	env := commandtest.NewEnv(t, command.Deps{})
	p, err := policy.New([]ports.PermissionRule{rule})
	if err != nil {
		t.Fatal(err)
	}
	env.Core.SetPolicy(p)
	res, err := env.Wrap(t, h).Execute(context.Background(), command.Invocation{}, json.RawMessage(args))
	if err != nil {
		t.Fatal(err)
	}
	return res, len(env.Approver.Requests()) > 0
}
