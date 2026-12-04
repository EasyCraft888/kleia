package artifact_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/artifact"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/codetest"
	"github.com/easycraft/kleia/internal/ports/incognitotest"
)

// records is an ArtifactStore in memory; failing, it refuses every save.
type records struct {
	mu      sync.Mutex
	saved   []ports.Artifact
	failing bool
}

func (store *records) SaveArtifact(_ context.Context, record ports.Artifact) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.failing {
		return errors.New("disk full")
	}
	store.saved = append(store.saved, record)
	return nil
}

func (store *records) UpdateArtifact(_ context.Context, record ports.Artifact) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.failing {
		return errors.New("disk full")
	}
	for index := range store.saved {
		if store.saved[index].ID == record.ID {
			store.saved[index].Hash, store.saved[index].Contaminated = record.Hash, record.Contaminated
			store.saved[index].UpdatedAt = record.UpdatedAt
			return nil
		}
	}
	return ports.ErrArtifactNotFound
}

func (store *records) Artifact(_ context.Context, id string) (ports.Artifact, error) {
	return store.find(func(record ports.Artifact) bool { return record.ID == id })
}

func (store *records) ArtifactByPath(_ context.Context, path string) (ports.Artifact, error) {
	return store.find(func(record ports.Artifact) bool { return record.Path == path })
}

func (store *records) find(match func(ports.Artifact) bool) (ports.Artifact, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	for _, record := range store.saved {
		if match(record) {
			return record, nil
		}
	}
	return ports.Artifact{}, ports.ErrArtifactNotFound
}

type fixture struct {
	folder    string // the artifacts folder, not created yet
	allowed   string
	store     *records
	incognito *incognitotest.Incognito
	staged    *codetest.Staged
	handler   command.Handler
	// update is artifact.update; changed, the paths it told it rewrote.
	update  command.Handler
	changed []string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	world := &fixture{
		folder:    filepath.Join(root, "Documents", "Kleia"),
		allowed:   filepath.Join(root, "Projects"),
		store:     &records{},
		incognito: incognitotest.New(),
		staged:    &codetest.Staged{},
	}
	if err := os.MkdirAll(world.allowed, 0o700); err != nil {
		t.Fatal(err)
	}
	settings := ports.Settings{AllowedFolders: []string{world.allowed}, ArtifactsFolder: world.folder}
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	handlers := artifact.Handlers(artifact.Deps{
		Settings:  func() ports.Settings { return settings },
		Store:     world.store,
		Incognito: world.incognito,
		Now:       func() time.Time { return now },
		Changed:   func(path string) { world.changed = append(world.changed, path) },
		Staged:    world.staged,
	})
	world.handler, world.update = handlers[0], handlers[1]
	return world
}

func (world *fixture) create(t *testing.T, args map[string]string) (command.Output, error) {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return world.handler.Run(context.Background(), raw)
}

func card(t *testing.T, output command.Output) artifact.Card {
	t.Helper()
	var result artifact.Card
	if err := json.Unmarshal(output.Data, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestCreateWritesAPageInTheArtifactsFolderAndItsRecord(t *testing.T) {
	world := newFixture(t)
	output, err := world.create(t, map[string]string{"name": " budget ", "content": "<h1>Budget</h1>"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(world.folder, "budget.html")
	got := card(t, output)
	if got.Path != path || got.Name != "budget.html" || got.Kind != ports.ArtifactPage || got.Size != 15 || got.ID == "" {
		t.Fatalf("card %+v", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	folder, err := os.Stat(world.folder)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && (info.Mode().Perm() != 0o600 || folder.Mode().Perm() != 0o750) {
		t.Errorf("modes %v %v", info.Mode(), folder.Mode())
	}
	if len(world.store.saved) != 1 || world.store.saved[0].ID != got.ID || world.store.saved[0].Path != path || world.store.saved[0].CreatedAt.IsZero() {
		t.Errorf("records %+v", world.store.saved)
	}
	if len(output.Journal) != 4 || output.Journal["size"] != "15" || len(output.Journal["hash"]) != 64 {
		t.Errorf("journal %v", output.Journal)
	}
	entries, err := os.ReadDir(world.folder)
	if err != nil || len(entries) != 1 {
		t.Errorf("the folder holds %v (no temporary file left), %v", entries, err)
	}
}

// Calls racing for one name each take their own: the name is claimed by an
// exclusive creation, never checked then written.
func TestConcurrentPagesNeverShareAName(t *testing.T) {
	world := newFixture(t)
	const calls = 12
	var wg sync.WaitGroup
	errs := make(chan error, calls)
	for range calls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			raw, _ := json.Marshal(map[string]string{"name": "report.html", "content": "<p>x</p>"})
			_, err := world.handler.Run(context.Background(), raw)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(world.folder)
	if err != nil || len(entries) != calls {
		t.Fatalf("%d files, %v", len(entries), err)
	}
	for _, entry := range entries {
		if data, err := os.ReadFile(filepath.Join(world.folder, entry.Name())); err != nil || string(data) != "<p>x</p>" {
			t.Errorf("%s: %q %v", entry.Name(), data, err)
		}
	}
	if _, err := os.Stat(filepath.Join(world.folder, "report (12).html")); err != nil {
		t.Errorf("the last suffix: %v", err)
	}
}

func TestCreateRefusals(t *testing.T) {
	world := newFixture(t)
	for _, name := range []string{"", "..", "sub/page.html", `sub\page.html`, "/etc/page.html"} {
		if _, err := world.create(t, map[string]string{"name": name, "content": "x"}); !errors.Is(err, command.ErrInvalidArgs) {
			t.Errorf("name %q: %v", name, err)
		}
	}
	if _, err := world.handler.Run(context.Background(), json.RawMessage(`[`)); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("broken arguments: %v", err)
	}
	_, err := world.create(t, map[string]string{"name": "notes.txt", "content": "x"})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.ArtifactUnsupportedKind || coded.Params["name"] != "notes.txt" {
		t.Errorf("unsupported kind: %v", err)
	}
	_, err = world.create(t, map[string]string{"name": "a.html", "content": `<img src="https://example.com/a.png">`})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.ArtifactExternalReference || coded.Params["reference"] != "https://example.com/a.png" {
		t.Errorf("external reference: %v", err)
	}
	if _, err := os.Stat(world.folder); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused call created the folder: %v", err)
	}
}

func TestARecordThatCannotBeKeptLeavesNoFile(t *testing.T) {
	world := newFixture(t)
	world.store.failing = true
	if _, err := world.create(t, map[string]string{"name": "a.html", "content": "<p>a</p>"}); err == nil {
		t.Fatal("the call succeeded without its record")
	}
	if _, err := os.Stat(filepath.Join(world.folder, "a.html")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file stayed: %v", err)
	}
}

func TestIncognitoWritesNoRecord(t *testing.T) {
	world := newFixture(t)
	world.incognito.Set(true, ports.IncognitoSettings{})
	output, err := world.create(t, map[string]string{"name": "private.html", "content": "<p>p</p>"})
	if err != nil {
		t.Fatal(err)
	}
	if got := card(t, output); got.ID != "" || len(world.store.saved) != 0 {
		t.Errorf("card %+v, records %+v", got, world.store.saved)
	}
}

func TestNoArtifactsFolder(t *testing.T) {
	handler := artifact.Handlers(artifact.Deps{})[0]
	if _, err := handler.Run(context.Background(), json.RawMessage(`{"name":"a.html","content":"x"}`)); err == nil {
		t.Fatal("written with no artifacts folder")
	}
}

func TestTargetsAreTheFolderWritten(t *testing.T) {
	world := newFixture(t)
	targeter, ok := world.handler.(command.Targeter)
	if !ok || len(targeter.TargetKinds()) != 1 || targeter.TargetKinds()[0] != command.TargetFolders {
		t.Fatal("artifact.create is not bounded by folders")
	}
	// Marshalled, not concatenated: a Windows path's backslashes are not
	// valid JSON escapes.
	withFolder, err := json.Marshal(map[string]string{"name": "a.html", "content": "", "folder": world.allowed})
	if err != nil {
		t.Fatal(err)
	}
	for args, want := range map[string]string{
		`{"name":"a.html","content":""}`: world.folder,
		string(withFolder):               world.allowed,
	} {
		targets, err := targeter.Targets(context.Background(), json.RawMessage(args))
		if err != nil || len(targets.Folders) != 1 || targets.Folders[0] != want {
			t.Errorf("%s: %+v, %v", args, targets, err)
		}
	}
	if _, err := targeter.Targets(context.Background(), json.RawMessage(`[`)); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("broken arguments: %v", err)
	}
}

func TestSpecAndDefaults(t *testing.T) {
	world := newFixture(t)
	if world.handler.Spec().Name != artifact.CreateName || world.handler.Effects().Impact != command.SideEffect ||
		world.handler.Effects().Output != command.Trusted {
		t.Errorf("spec %+v, effects %+v", world.handler.Spec(), world.handler.Effects())
	}
	defaults := artifact.Defaults()
	if len(defaults) != 3 || defaults[0].Pattern != artifact.CreateName || defaults[1].Pattern != artifact.UpdateName ||
		defaults[2].Pattern != artifact.FetchName {
		t.Fatalf("defaults %+v", defaults)
	}
	for _, rule := range defaults {
		if rule.Level != ports.LevelAuto {
			t.Errorf("default %+v", rule)
		}
	}
}
