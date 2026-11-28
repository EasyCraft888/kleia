package notes_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/notes"
	"github.com/easycraft/kleia/internal/ports"
)

var day = time.Date(2026, 11, 22, 9, 30, 0, 0, time.UTC)

// fakeStore keeps notes in memory; err, if set, fails every call.
type fakeStore struct {
	notes []ports.Note
	err   error
}

func (f *fakeStore) Create(_ context.Context, title, body string, _ ports.ProjectID) (ports.Note, error) {
	if f.err != nil {
		return ports.Note{}, f.err
	}
	n := ports.Note{ID: fmt.Sprintf("n%d", len(f.notes)+1), Title: title, Body: body, Created: day, Updated: day}
	f.notes = append(f.notes, n)
	return n, nil
}

func (f *fakeStore) Get(_ context.Context, id string) (ports.Note, error) {
	if f.err != nil {
		return ports.Note{}, f.err
	}
	for _, n := range f.notes {
		if n.ID == id {
			return n, nil
		}
	}
	return ports.Note{}, fmt.Errorf("%w %s", ports.ErrNoteNotFound, id)
}

func (f *fakeStore) Update(ctx context.Context, id string, c ports.NoteUpdate) (ports.Note, error) {
	n, err := f.Get(ctx, id)
	if err != nil {
		return n, err
	}
	if c.Title != nil && *c.Title == "" {
		return n, fmt.Errorf("%w: the title is empty", ports.ErrNoteInvalid)
	}
	if c.Title != nil {
		n.Title = *c.Title
	}
	return n, nil
}

func (f *fakeStore) List(context.Context, ports.ProjectFilter) ([]ports.Note, error) {
	return f.notes, f.err
}

func (f *fakeStore) Delete(ctx context.Context, id string, _ ports.ProjectFilter) (ports.Note, error) {
	n, err := f.Get(ctx, id)
	if err != nil {
		return n, err
	}
	f.notes = slices.DeleteFunc(f.notes, func(o ports.Note) bool { return o.ID == id })
	return n, nil
}

func (f *fakeStore) Search(_ context.Context, q string, _ ports.ProjectFilter) ([]ports.NoteHit, error) {
	var out []ports.NoteHit
	for _, n := range f.notes {
		if strings.Contains(n.Title, q) {
			out = append(out, ports.NoteHit{Note: n, Snippet: "…" + q})
		}
	}
	return out, f.err
}

func tools(store ports.NoteStore, changed func()) map[string]command.Handler {
	out := map[string]command.Handler{}
	for _, h := range notes.Handlers(notes.Deps{Store: store, Changed: changed}) {
		out[h.Spec().Name] = h
	}
	return out
}

func run(t *testing.T, h command.Handler, args string) (command.Output, error) {
	t.Helper()
	return h.Run(context.Background(), json.RawMessage(args))
}

func TestSpecsAndEffects(t *testing.T) {
	writes := map[string]bool{notes.CreateName: true, notes.UpdateName: true, notes.DeleteName: true}
	all := tools(&fakeStore{}, nil)
	if len(all) != len(notes.Defaults()) {
		t.Fatalf("%d tools, %d defaults", len(all), len(notes.Defaults()))
	}
	for name, h := range all {
		var schema map[string]any
		if err := json.Unmarshal(h.Spec().InputSchema, &schema); err != nil {
			t.Errorf("%s: schema %v", name, err)
		}
		e := h.Effects()
		if e.Output != command.Trusted || (e.Impact == command.SideEffect) != writes[name] {
			t.Errorf("%s: effects %+v", name, e)
		}
	}
}

func TestWritesSignalTheChange(t *testing.T) {
	changes := 0
	all := tools(&fakeStore{}, func() { changes++ })
	if _, err := run(t, all[notes.CreateName], `{"title":"A","content":"x"}`); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, all[notes.UpdateName], `{"id":"n1","title":"B"}`)
	if err != nil {
		t.Fatal(err)
	}
	if changes != 2 || out.Text != "Updated note n1: B." {
		t.Fatalf("%d changes, text %q", changes, out.Text)
	}
	if _, err := run(t, all[notes.ReadName], `{"id":"n1"}`); err != nil || changes != 2 {
		t.Fatalf("read: %v, %d changes", err, changes)
	}
	out, err = run(t, all[notes.DeleteName], `{"id":"n1"}`)
	if err != nil || changes != 3 || out.Text != `Deleted note n1 "A".` {
		t.Fatalf("delete: %v, %d changes, text %q", err, changes, out.Text)
	}
	if _, err := run(t, all[notes.ReadName], `{"id":"n1"}`); err == nil {
		t.Fatal("the deleted note is still read")
	}
}

func TestDeleteAsksFirstByDefault(t *testing.T) {
	for _, r := range notes.Defaults() {
		want := ports.LevelAuto
		if r.Pattern == notes.DeleteName {
			want = ports.LevelConfirm
		}
		if r.Level != want {
			t.Errorf("%s: level %v, want %v", r.Pattern, r.Level, want)
		}
	}
}

func TestReadReturnsTheMarkdown(t *testing.T) {
	store := &fakeStore{notes: []ports.Note{{ID: "n1", Title: "A", Body: "# A\n", Updated: day}}}
	out, err := run(t, tools(store, nil)[notes.ReadName], `{"id":"n1"}`)
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "Note n1 \"A\" (updated 2026-11-22T09:30:00Z):\n\n# A\n" {
		t.Fatalf("text %q", out.Text)
	}
	var n notes.Note
	if err := json.Unmarshal(out.Data, &n); err != nil || n.Body != "# A\n" || n.ID != "n1" {
		t.Fatalf("data %s: %v", out.Data, err)
	}
}

func TestListAndSearchLimitTheirResults(t *testing.T) {
	store := &fakeStore{}
	for i := range 30 {
		_, _ = store.Create(context.Background(), fmt.Sprintf("note %d", i), "", "")
	}
	all := tools(store, nil)
	for args, want := range map[string]int{`{}`: 20, `{"limit":3}`: 3, `{"limit":500}`: 20} {
		out, err := run(t, all[notes.ListName], args)
		if err != nil {
			t.Fatal(err)
		}
		var res notes.ListResult
		if err := json.Unmarshal(out.Data, &res); err != nil || len(res.Notes) != want {
			t.Errorf("list %s: %d notes, want %d (%v)", args, len(res.Notes), want, err)
		}
	}
	out, err := run(t, all[notes.SearchName], `{"query":"note","limit":2}`)
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "n1 note 0: …note\nn2 note 1: …note" {
		t.Fatalf("search text %q", out.Text)
	}
}

func TestEmptyResults(t *testing.T) {
	all := tools(&fakeStore{}, nil)
	out, err := run(t, all[notes.ListName], `{}`)
	if err != nil || out.Text != "No notes." {
		t.Fatalf("list %q: %v", out.Text, err)
	}
	out, err = run(t, all[notes.SearchName], `{"query":"x"}`)
	if err != nil || out.Text != `No note matches "x".` {
		t.Fatalf("search %q: %v", out.Text, err)
	}
}

func TestRefusals(t *testing.T) {
	failing := &fakeStore{err: errors.New("disk on fire")}
	cases := []struct {
		store   ports.NoteStore
		tool    string
		args    string
		invalid bool
		text    string
	}{
		{&fakeStore{}, notes.UpdateName, `{"id":"n1","content":"a","append":"b"}`, true, "not both"},
		{&fakeStore{}, notes.ReadName, `{"id":"n9"}`, false, "no note has the id n9; call notes.list"},
		{&fakeStore{notes: []ports.Note{{ID: "n1"}}}, notes.UpdateName, `{"id":"n1","title":""}`, true, "title is empty"},
		{&fakeStore{}, notes.CreateName, `not json`, true, notes.CreateName},
		{failing, notes.CreateName, `{"title":"A"}`, false, "disk on fire"},
		{failing, notes.ListName, `{}`, false, "disk on fire"},
		{failing, notes.SearchName, `{"query":"a"}`, false, "disk on fire"},
	}
	for _, c := range cases {
		_, err := run(t, tools(c.store, nil)[c.tool], c.args)
		if err == nil || errors.Is(err, command.ErrInvalidArgs) != c.invalid || !strings.Contains(err.Error(), c.text) {
			t.Errorf("%s %s: %v", c.tool, c.args, err)
		}
	}
}

func TestCancelledCall(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for name, h := range tools(&fakeStore{}, nil) {
		if _, err := h.Run(ctx, json.RawMessage(`{"id":"n1","title":"A","query":"q"}`)); !errors.Is(err, context.Canceled) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
