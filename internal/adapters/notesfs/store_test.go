package notesfs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

var clock = time.Date(2026, 11, 22, 9, 30, 0, 0, time.UTC)

type zeros struct{ calls int }

// Read returns zeros twice, then ones: the second id drawn collides.
func (zeros *zeros) Read(data []byte) (int, error) {
	zeros.calls++
	for i := range data {
		data[i] = 0
		if zeros.calls > 2 {
			data[i] = 1
		}
	}
	return len(data), nil
}

type broken struct{}

func (broken) Read([]byte) (int, error) { return 0, errors.New("no entropy") }

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	directory := filepath.Join(t.TempDir(), FolderName)
	return New(Deps{Dir: directory, Now: func() time.Time { return clock }, Random: &zeros{}}), directory
}

func write(t *testing.T, directory, name, content string) {
	t.Helper()
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func pointerTo(value string) *string { return &value }

func TestCreateDrawsAnUnusedID(t *testing.T) {
	store, _ := newStore(t)
	ctx := context.Background()
	first, err := store.Create(ctx, "One", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Create(ctx, "One", "")
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != "naaaaaaaa" || second.ID == first.ID {
		t.Fatalf("ids %s and %s", first.ID, second.ID)
	}
}

func TestCreateRefusesABadTitle(t *testing.T) {
	store, directory := newStore(t)
	for _, title := range []string{"", "  ", "two\nlines"} {
		if _, err := store.Create(context.Background(), title, "x"); !errors.Is(err, ports.ErrNoteInvalid) {
			t.Errorf("%q: %v", title, err)
		}
	}
	if _, err := os.Stat(directory); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the folder was created: %v", err)
	}
}

func TestCreateFailsWithoutRandomness(t *testing.T) {
	store := New(Deps{Dir: t.TempDir(), Random: broken{}})
	if _, err := store.Create(context.Background(), "One", ""); err == nil {
		t.Fatal("no error")
	}
}

func TestDefaultsAreTheSystemClockAndRandomness(t *testing.T) {
	store := New(Deps{Dir: t.TempDir()})
	note, err := store.Create(context.Background(), "One", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(note.ID) != 9 || note.Created.IsZero() {
		t.Fatalf("note %+v", note)
	}
}

func TestCancelledContext(t *testing.T) {
	store, _ := newStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := store.Create(ctx, "One", ""); !errors.Is(err, context.Canceled) {
		t.Errorf("create: %v", err)
	}
	if _, err := store.Get(ctx, "n1"); !errors.Is(err, context.Canceled) {
		t.Errorf("get: %v", err)
	}
	if _, err := store.Update(ctx, "n1", ports.NoteUpdate{Title: pointerTo("x")}); !errors.Is(err, context.Canceled) {
		t.Errorf("update: %v", err)
	}
	if _, err := store.List(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("list: %v", err)
	}
	if _, err := store.Delete(ctx, "n1"); !errors.Is(err, context.Canceled) {
		t.Errorf("delete: %v", err)
	}
}

func TestDeleteRemovesTheFile(t *testing.T) {
	store, _ := newStore(t)
	ctx := context.Background()
	note, err := store.Create(ctx, "Gone", "body")
	if err != nil {
		t.Fatal(err)
	}
	kept, err := store.Create(ctx, "Kept", "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.Delete(ctx, note.ID)
	if err != nil || got.Title != "Gone" {
		t.Fatalf("delete: %+v, %v", got, err)
	}
	if _, err := store.Get(ctx, note.ID); !errors.Is(err, ports.ErrNoteNotFound) {
		t.Fatalf("get after delete: %v", err)
	}
	all, err := store.List(ctx)
	if err != nil || len(all) != 1 || all[0].ID != kept.ID {
		t.Fatalf("list after delete: %+v, %v", all, err)
	}
	if _, err := store.Delete(ctx, note.ID); !errors.Is(err, ports.ErrNoteNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestUpdateRefusesInvalidChanges(t *testing.T) {
	store, _ := newStore(t)
	for name, update := range map[string]ports.NoteUpdate{
		"nothing":    {},
		"both":       {Body: pointerTo("a"), Append: pointerTo("b")},
		"bad title":  {Title: pointerTo("")},
		"blank text": {Append: pointerTo(" \n")},
	} {
		if _, err := store.Update(context.Background(), "n1", update); !errors.Is(err, ports.ErrNoteInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := store.Update(context.Background(), "n1", ports.NoteUpdate{Title: pointerTo("x")}); !errors.Is(err, ports.ErrNoteNotFound) {
		t.Errorf("unknown: %v", err)
	}
}

func TestAppendToAnEmptyBody(t *testing.T) {
	store, _ := newStore(t)
	note, err := store.Create(context.Background(), "One", "")
	if err != nil {
		t.Fatal(err)
	}
	note, err = store.Update(context.Background(), note.ID, ports.NoteUpdate{Append: pointerTo("First.\n\n")})
	if err != nil {
		t.Fatal(err)
	}
	if note.Body != "First.\n" {
		t.Fatalf("body %q", note.Body)
	}
}

func TestUpdateKeepsTheModeOfTheFile(t *testing.T) {
	store, directory := newStore(t)
	write(t, directory, "a.md", "---\nid: n1\ntitle: A\n---\nx\n")
	if err := os.Chmod(filepath.Join(directory, "a.md"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(context.Background(), "n1", ports.NoteUpdate{Body: pointerTo("y\n")}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(directory, "a.md"))
	if err != nil {
		t.Fatal(err)
	}
	// Windows keeps only a read-only bit, not POSIX modes.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", info.Mode())
	}
}

func TestScanSkipsWhatIsNotANote(t *testing.T) {
	store, directory := newStore(t)
	write(t, directory, ".hidden.md", "# Hidden\n")
	write(t, directory, "image.png", "png")
	if err := os.Mkdir(filepath.Join(directory, "sub.md"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, directory, "Real.MD", "body\n")
	list, err := store.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Title != "Real" {
		t.Fatalf("notes %+v", list)
	}
	// A name taken by a folder is not reused.
	note, err := store.Create(context.Background(), "Sub", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(directory, "sub-2.md")); err != nil {
		t.Fatalf("note %+v: %v", note, err)
	}
}

func TestDuplicateIDsAreMadeDistinct(t *testing.T) {
	store, directory := newStore(t)
	write(t, directory, "a.md", "---\nid: n1\ntitle: A\n---\n")
	write(t, directory, "b.md", "---\nid: n1\ntitle: B\n---\n")
	list, err := store.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID == list[1].ID {
		t.Fatalf("notes %+v", list)
	}
	again, err := store.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if again[0].ID != list[0].ID || again[1].ID != list[1].ID {
		t.Fatal("the ids are not stable")
	}
}

func TestUnreadableFolder(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	write(t, filepath.Dir(file), "file", "x")
	store := New(Deps{Dir: file})
	if _, err := store.List(context.Background()); err == nil {
		t.Error("list: no error")
	}
	store = New(Deps{Dir: filepath.Join(file, "notes")})
	if _, err := store.Create(context.Background(), "One", ""); err == nil {
		t.Error("create: no error")
	}
}

func TestSearchRefusesAnEmptyQuery(t *testing.T) {
	store, _ := newStore(t)
	if _, err := store.Search(context.Background(), "  "); !errors.Is(err, ports.ErrNoteInvalid) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := store.Search(ctx, "x"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestParse(t *testing.T) {
	modified := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	cases := []struct {
		name, text, title, body string
		dated                   bool
	}{
		{"plain", "# Heading\nbody\n", "Heading", "# Heading\nbody\n", false},
		{"no heading", "body\n", "plain", "body\n", false},
		{"empty front matter", "---\n---\nbody\n", "plain", "body\n", false},
		{"closed at the end", "---\ntitle: T\n---", "T", "", false},
		{"unclosed", "---\ntitle: T\n", "plain", "---\ntitle: T\n", false},
		{"invalid yaml", "---\ntitle: [\n---\nb\n", "plain", "---\ntitle: [\n---\nb\n", false},
		{"not a mapping", "---\n- a\n---\nb\n", "plain", "---\n- a\n---\nb\n", false},
		{"date only", "---\ntitle: T\ncreated: 2026-11-01\nupdated: 2026-11-02\n---\nb\n", "T", "b\n", true},
	}
	for _, testCase := range cases {
		file := parse("plain.md", testCase.text, modified)
		if file.note.Title != testCase.title || file.note.Body != testCase.body || (file.note.Updated != modified) == !testCase.dated {
			t.Errorf("%s: %+v", testCase.name, file.note)
		}
		if file.note.ID != derivedID("plain.md") {
			t.Errorf("%s: id %s", testCase.name, file.note.ID)
		}
	}
}

func TestRenderQuotesWhatYAMLWouldMisread(t *testing.T) {
	file := &file{name: "a.md", note: ports.Note{ID: "n1", Title: "2026: plans", Created: clock, Updated: clock}}
	data, err := file.render()
	if err != nil {
		t.Fatal(err)
	}
	back := parse("a.md", string(data), time.Time{})
	if back.note.Title != "2026: plans" || !back.note.Created.Equal(clock) {
		t.Fatalf("%s\n%+v", data, back.note)
	}
}

func TestSlug(t *testing.T) {
	for input, want := range map[string]string{
		"Call the notary":              "call-the-notary",
		"Été à Noël !":                 "ete-a-noel",
		"  --  ":                       "note",
		"日本":                           "note",
		strings.Repeat("ab", 50):       strings.Repeat("ab", 30),
		strings.Repeat("x", 59) + " y": strings.Repeat("x", 59),
	} {
		if got := slug(input); got != want {
			t.Errorf("slug(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestSnippet(t *testing.T) {
	long := strings.Repeat("word ", 30) + "needle " + strings.Repeat("more ", 30)
	got, ok := snippet(long, []rune("needle"))
	if !ok || !strings.HasPrefix(got, "…word") || !strings.HasSuffix(got, "more…") || !strings.Contains(got, "needle") {
		t.Fatalf("snippet %q", got)
	}
	got, ok = snippet(long, []rune("absent"))
	if ok || strings.HasPrefix(got, "…") || !strings.HasSuffix(got, "…") {
		t.Fatalf("no match: %q", got)
	}
	got, ok = snippet("Straße\n\nnext", []rune("next"))
	if !ok || got != "Straße next" {
		t.Fatalf("short: %q", got)
	}
}

// Every write gives a later date, even in the same second as the previous
// one: a date names one version of the note.
func TestUpdateDatesAlwaysMoveForward(t *testing.T) {
	store, _ := newStore(t)
	ctx := context.Background()
	note, err := store.Create(ctx, "One", "a\n")
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.Update(ctx, note.ID, ports.NoteUpdate{Append: pointerTo("b")})
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Update(ctx, note.ID, ports.NoteUpdate{Append: pointerTo("c")})
	if err != nil {
		t.Fatal(err)
	}
	if !first.Updated.Equal(clock.Add(time.Second)) || !second.Updated.Equal(clock.Add(2*time.Second)) {
		t.Fatalf("updated %v then %v, want a second apart after %v", first.Updated, second.Updated, clock)
	}
	if later(clock.Add(time.Hour), clock) != clock.Add(time.Hour) {
		t.Fatal("a later clock is the date")
	}
}

func TestConditionalUpdate(t *testing.T) {
	store, directory := newStore(t)
	ctx := context.Background()
	note, err := store.Create(ctx, "One", "a\n")
	if err != nil {
		t.Fatal(err)
	}
	stale := note.Updated.Add(-time.Minute)
	if _, err := store.Update(ctx, note.ID, ports.NoteUpdate{Body: pointerTo("b\n"), IfUpdated: &stale}); !errors.Is(err, ports.ErrNoteConflict) {
		t.Fatalf("stale base: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(directory, "one.md"))
	if err != nil || !strings.HasSuffix(string(data), "---\na\n") {
		t.Fatalf("the file changed: %q, %v", data, err)
	}
	// The base as the interface sends it back: another time zone, same instant.
	base := note.Updated.In(time.FixedZone("CET", 3600))
	got, err := store.Update(ctx, note.ID, ports.NoteUpdate{Body: pointerTo("b\n"), IfUpdated: &base})
	if err != nil || got.Body != "b\n" {
		t.Fatalf("current base: %+v, %v", got, err)
	}
}

// A note written while projects existed (ADR 0086) keeps the project key
// of its front matter, like any key the adapter does not own: nothing
// reads it, and a rewrite of the file does not drop it.
func TestUpdateKeepsTheProjectKeyOfTheFrontMatter(t *testing.T) {
	store, directory := newStore(t)
	ctx := context.Background()
	write(t, directory, "plan.md", "---\nid: n1\ntitle: Plan\nproject: 4f2a9c0b11d2\ntags: [work]\n---\nfirst\n")
	if _, err := store.Update(ctx, "n1", ports.NoteUpdate{Title: pointerTo("The plan"), Append: pointerTo("second")}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(directory, "plan.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, kept := range []string{"project: 4f2a9c0b11d2\n", "tags: [work]\n", "title: The plan\n"} {
		if !strings.Contains(string(data), kept) {
			t.Errorf("the file lost %q:\n%s", kept, data)
		}
	}
}
