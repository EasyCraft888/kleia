package todo

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

type fixture struct {
	path  string
	tools map[string]command.Handler
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{path: filepath.Join(t.TempDir(), "data", FileName), tools: map[string]command.Handler{}}
	for _, h := range Handlers(Deps{Path: f.path}) {
		f.tools[h.Spec().Name] = h
	}
	return f
}

func (f *fixture) write(t *testing.T, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) read(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (f *fixture) run(t *testing.T, name, args string) command.Result {
	t.Helper()
	env := commandtest.NewEnv(t, command.Deps{}, "tasks.*", "auto")
	res, err := env.Wrap(t, f.tools[name]).Execute(context.Background(), command.Invocation{}, json.RawMessage(args))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (f *fixture) ok(t *testing.T, name, args string) command.Result {
	t.Helper()
	res := f.run(t, name, args)
	if res.Status != command.StatusSuccess {
		t.Fatalf("%s %s: %s %s", name, args, res.Status, res.Note)
	}
	return res
}

func TestDefaultsAndEffects(t *testing.T) {
	p, err := policy.WithDefaults(nil, Defaults()...)
	if err != nil {
		t.Fatal(err)
	}
	hs := Handlers(Deps{})
	if len(hs) != 5 {
		t.Fatalf("%d handlers", len(hs))
	}
	for _, h := range hs {
		name := h.Spec().Name
		if got := p.Level(name).Level; got != ports.LevelAuto {
			t.Errorf("%s: %s", name, got)
		}
		want := command.SideEffect
		if name == ListName {
			want = command.ReadOnly
		}
		if e := h.Effects(); e.Impact != want || e.Output != command.Trusted {
			t.Errorf("%s: %+v", name, e)
		}
	}
}

func TestMissingFileIsAnEmptyList(t *testing.T) {
	f := newFixture(t)
	res := f.ok(t, ListName, `{}`)
	if res.Output.Text != "No open tasks." || string(res.Output.Data) != `{"tasks":[]}` {
		t.Fatalf("%q %s", res.Output.Text, res.Output.Data)
	}
	if res := f.ok(t, ListName, `{"status":"all"}`); res.Output.Text != "No tasks." {
		t.Fatalf("%q", res.Output.Text)
	}
	if _, err := os.Stat(f.path); err == nil {
		t.Fatal("listing created the file")
	}
}

func TestTextForTheModel(t *testing.T) {
	f := newFixture(t)
	res := f.ok(t, AddName, `{"title":"  Call the notary ","due":"2026-11-30","priority":"high"}`)
	if res.Output.Text != "Added t1 [ ] Call the notary (due 2026-11-30, high priority)." {
		t.Fatalf("%q", res.Output.Text)
	}
	f.ok(t, AddName, `{"title":"Buy stamps"}`)
	if res := f.ok(t, CompleteName, `{"id":"t2"}`); res.Output.Text != "Completed t2 [x] Buy stamps." {
		t.Fatalf("%q", res.Output.Text)
	}
	if res := f.ok(t, CompleteName, `{"id":"t2","done":false}`); res.Output.Text != "Reopened t2 [ ] Buy stamps." {
		t.Fatalf("%q", res.Output.Text)
	}
	if res := f.ok(t, UpdateName, `{"id":"t2","due":"2026-12-01"}`); res.Output.Text != "Updated t2 [ ] Buy stamps (due 2026-12-01)." {
		t.Fatalf("%q", res.Output.Text)
	}
	if res := f.ok(t, ListName, `{}`); res.Output.Text != "t1 [ ] Call the notary (due 2026-11-30, high priority)\nt2 [ ] Buy stamps (due 2026-12-01)" {
		t.Fatalf("%q", res.Output.Text)
	}
	res = f.ok(t, DeleteName, `{"id":"t1"}`)
	if res.Output.Text != "Deleted t1: Call the notary." || string(res.Output.Data) != `{"id":"t1"}` {
		t.Fatalf("%q %s", res.Output.Text, res.Output.Data)
	}
}

func TestInvalidArguments(t *testing.T) {
	f := newFixture(t)
	f.write(t, "- [ ] a <!-- id=t1 -->\n")
	for _, c := range []struct{ name, args string }{
		{AddName, `{"title":"two\nlines"}`},
		{AddName, `{"title":"   "}`},
		{AddName, `{"title":"x","due":"2026-02-30"}`},
		{AddName, `{"title":"x","priority":"urgent"}`},
		{UpdateName, `{"id":"t1"}`},
		{UpdateName, `{"id":"t1","title":"a\rb"}`},
		{UpdateName, `{"id":"t1","title":" "}`},
		{UpdateName, `{"id":"t1","due":"2026-13-01"}`},
		{UpdateName, `{"id":"t1","priority":"top"}`},
		{ListName, `{"status":"later"}`},
	} {
		if res := f.run(t, c.name, c.args); res.Status != command.StatusInvalidArgs {
			t.Errorf("%s %s: %s %s", c.name, c.args, res.Status, res.Note)
		}
	}
	if got := f.read(t); got != "- [ ] a <!-- id=t1 -->\n" {
		t.Fatalf("the file changed: %q", got)
	}
}

func TestHandlersRefuseUndecodableArgsAndCancelledCalls(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, h := range Handlers(Deps{Path: filepath.Join(t.TempDir(), FileName)}) {
		if _, err := h.Run(context.Background(), json.RawMessage(`[`)); err == nil {
			t.Errorf("%s: undecodable arguments accepted", h.Spec().Name)
		}
		if _, err := h.Run(ctx, json.RawMessage(`{"id":"t1","title":"x"}`)); err == nil {
			t.Errorf("%s: cancelled call ran", h.Spec().Name)
		}
	}
}

func TestParseEdgeCases(t *testing.T) {
	const in = "- [X] Shout <!-- id=t2 -->\r\n" +
		"- [ ] Fix <!-- the leak -->\n" +
		"- [ ] Copy <!-- id=t2 due=someday priority=urgent owner=anna -->\n" +
		"- [ ] Talk about <!-- comments <!-- id=t3 -->\n" +
		"- [ ]    \n" +
		"- [ ] Empty <!-- -->\n" +
		"* [ ] not a task\n"
	doc := parse(in)
	got := doc.tasks()
	want := []Task{
		{ID: "t2", Title: "Shout", Done: true, Priority: PriorityNormal},
		{ID: "t4", Title: "Fix <!-- the leak -->", Priority: PriorityNormal},
		{ID: "t5", Title: "Copy", Priority: PriorityNormal},
		{ID: "t3", Title: "Talk about <!-- comments", Priority: PriorityNormal},
		{ID: "t6", Title: "Empty <!-- -->", Priority: PriorityNormal},
	}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("task %d: %+v, want %+v", i, got[i], want[i])
		}
	}
	const out = "- [x] Shout <!-- id=t2 -->\n" +
		"- [ ] Fix <!-- the leak --> <!-- id=t4 -->\n" +
		"- [ ] Copy <!-- id=t5 due=someday priority=urgent owner=anna -->\n" +
		"- [ ] Talk about <!-- comments <!-- id=t3 -->\n" +
		"- [ ]    \n" +
		"- [ ] Empty <!-- --> <!-- id=t6 -->\n" +
		"* [ ] not a task\n"
	if r := doc.render(); r != out {
		t.Fatalf("render:\n%s\nwant:\n%s", r, out)
	}
	if again := parse(out).render(); again != out {
		t.Fatalf("not stable:\n%s", again)
	}
}

func TestATitleWithACommentSurvivesARoundTrip(t *testing.T) {
	f := newFixture(t)
	f.ok(t, AddName, `{"title":"Read <!-- id=t9 due=2026-01-01 --> twice"}`)
	f.ok(t, AddName, `{"title":"End with <!-- id=t8 -->"}`)
	res := f.ok(t, ListName, `{}`)
	var list ListResult
	if err := json.Unmarshal(res.Output.Data, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Tasks) != 2 || list.Tasks[0].Title != "Read <!-- id=t9 due=2026-01-01 --> twice" ||
		list.Tasks[1] != (Task{ID: "t2", Title: "End with <!-- id=t8 -->", Priority: PriorityNormal}) {
		t.Fatalf("%+v", list.Tasks)
	}
}

// A task written while projects existed (ADR 0086) keeps its project pair:
// nothing reads it, and no rewrite of the file drops it.
func TestATaskKeepsTheProjectPairItWasWrittenWith(t *testing.T) {
	f := newFixture(t)
	f.write(t, "- [ ] Call Paul <!-- id=t1 project=4f2a9c project2=x -->\n")
	res := f.ok(t, ListName, `{}`)
	if strings.Contains(string(res.Output.Data), "4f2a9c") || strings.Contains(res.Output.Text, "4f2a9c") {
		t.Fatalf("the model sees the pair: %s %s", res.Output.Data, res.Output.Text)
	}
	f.ok(t, UpdateName, `{"id":"t1","title":"Call Paul back","priority":"high"}`)
	f.ok(t, CompleteName, `{"id":"t1"}`)
	if got, want := f.read(t), "- [x] Call Paul back <!-- id=t1 priority=high project=4f2a9c project2=x -->\n"; got != want {
		t.Fatalf("file:\n%s\nwant:\n%s", got, want)
	}
}

func TestDeletingTheHighestIdLetsItBeReused(t *testing.T) {
	f := newFixture(t)
	f.ok(t, AddName, `{"title":"a"}`)
	f.ok(t, AddName, `{"title":"b"}`)
	f.ok(t, DeleteName, `{"id":"t2"}`)
	if res := f.ok(t, AddName, `{"title":"c"}`); !strings.HasPrefix(res.Output.Text, "Added t2 ") {
		t.Fatalf("%q", res.Output.Text)
	}
}

func TestConcurrentAddsGetDistinctIds(t *testing.T) {
	f := newFixture(t)
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.tools[AddName].Run(context.Background(), json.RawMessage(`{"title":"x"}`)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	doc := parse(f.read(t))
	seen := map[string]bool{}
	for _, task := range doc.tasks() {
		seen[task.ID] = true
	}
	if len(seen) != 10 {
		t.Fatalf("%d distinct ids:\n%s", len(seen), f.read(t))
	}
}

func TestAFailingWriteKeepsThePreviousFile(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("folder permissions are not enforced")
	}
	f := newFixture(t)
	f.write(t, "- [ ] a <!-- id=t1 -->\n")
	dir := filepath.Dir(f.path)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	res := f.run(t, CompleteName, `{"id":"t1"}`)
	if res.Status != command.StatusFailed || !strings.Contains(res.Note, "cannot write the task file") {
		t.Fatalf("%s %s", res.Status, res.Note)
	}
	if got := f.read(t); got != "- [ ] a <!-- id=t1 -->\n" {
		t.Fatalf("%q", got)
	}
}

func TestUnreadableFileFails(t *testing.T) {
	f := newFixture(t)
	if err := os.MkdirAll(f.path, 0o700); err != nil { // a folder where the file should be
		t.Fatal(err)
	}
	if res := f.run(t, ListName, `{}`); res.Status != command.StatusFailed || !strings.Contains(res.Note, "cannot read the task file") {
		t.Fatalf("%s %s", res.Status, res.Note)
	}
	if res := f.run(t, AddName, `{"title":"x"}`); res.Status != command.StatusFailed {
		t.Fatalf("%s %s", res.Status, res.Note)
	}
}

func TestDataFolderCannotBeCreated(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("folder permissions are not enforced")
	}
	root := t.TempDir()
	if err := os.Chmod(root, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o700) })
	add := Handlers(Deps{Path: filepath.Join(root, "data", FileName)})[0]
	if _, err := add.Run(context.Background(), json.RawMessage(`{"title":"x"}`)); err == nil ||
		!strings.Contains(err.Error(), "cannot create the data folder") {
		t.Fatalf("%v", err)
	}
}

func TestWriteAtomicLeavesNothingBehindOnFailure(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "tasks.md")
	// A non-empty folder at the target: the rename fails.
	if err := os.MkdirAll(filepath.Join(target, "keep"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(target, []byte("new"), 0o600); err == nil {
		t.Fatal("the rename onto a folder succeeded")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "tasks.md" {
		t.Fatalf("a temporary file is left: %v %v", entries, err)
	}
	if err := writeAtomic(filepath.Join(dir, "missing", "x"), nil, 0o600); err == nil {
		t.Fatal("a write in a missing folder succeeded")
	}
}

func TestWriteKeepsTheModeOfTheFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix modes")
	}
	f := newFixture(t)
	f.write(t, "- [ ] a <!-- id=t1 -->\n")
	if err := os.Chmod(f.path, 0o640); err != nil {
		t.Fatal(err)
	}
	f.ok(t, CompleteName, `{"id":"t1"}`)
	info, err := os.Stat(f.path)
	if err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("%v %v", info, err)
	}
}
