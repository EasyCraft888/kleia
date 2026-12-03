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
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/codetest"
)

func TestLoadReadsAWholeFileAsFilesReadDoes(t *testing.T) {
	fixture := newFixture(t)
	path := fixture.write(t, "Downloads/prices.csv", "item,price\x00binary")
	fixture.deps.Downloaded = DownloadDetector(filepath.Join(fixture.root, "Downloads"))
	loaded, err := fixture.deps.Load(context.Background(), "Downloads/prices.csv", 1024)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Path != path || string(loaded.Data) != "item,price\x00binary" || !loaded.Downloaded || loaded.Sources != nil {
		t.Fatalf("loaded %+v", loaded)
	}
}

func TestLoadAsksTheOriginOfAnArtifactWithWhatItRead(t *testing.T) {
	fixture := newFixture(t)
	page := fixture.write(t, "Kleia/budget.html", "<h1>Budget</h1>")
	origins := &fakeOrigins{contaminating: map[string]bool{page: true}}
	fixture.deps.Origins = origins
	loaded, err := fixture.deps.Load(context.Background(), page, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(loaded.Sources, []ports.TaintSource{ports.SourceArtifact}) || loaded.Downloaded {
		t.Fatalf("loaded %+v", loaded)
	}
	if origins.read[page] != "<h1>Budget</h1>" {
		t.Fatalf("the origin read %q", origins.read[page])
	}
}

func TestLoadRefusesWhatFilesReadRefuses(t *testing.T) {
	fixture := newFixture(t)
	fixture.write(t, "folder/inside.txt", "x")
	fixture.write(t, "big.csv", "0123456789")
	outside := filepath.Join(t.TempDir(), "secret.csv")
	if err := os.WriteFile(outside, []byte("salaries"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.deps.Load(context.Background(), outside, 1024); !errors.Is(err, ErrRefused) {
		t.Fatalf("outside: %v", err)
	}
	if _, err := fixture.deps.Load(context.Background(), "folder", 1024); !errors.Is(err, ErrNotText) {
		t.Fatalf("a folder: %v", err)
	}
	if _, err := fixture.deps.Load(context.Background(), "missing.csv", 1024); err == nil {
		t.Fatal("a missing file was loaded")
	}
	if _, err := fixture.deps.Load(context.Background(), "big.csv", 9); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("over the limit: %v", err)
	}
	if loaded, err := fixture.deps.Load(context.Background(), "big.csv", 10); err != nil || len(loaded.Data) != 10 {
		t.Fatalf("at the limit: %v", err)
	}
}

func TestReadTargetsAreTheResolvedPaths(t *testing.T) {
	fixture := newFixture(t)
	targets := fixture.deps.ReadTargets([]string{"a/sales.csv"})
	if !slices.Equal(targets.Folders, []string{filepath.Join(fixture.root, "a", "sales.csv")}) {
		t.Fatalf("targets %+v", targets)
	}
}

func createIn(t *testing.T, fixture *fixture, conversation ports.ConversationID, args string) command.Result {
	t.Helper()
	env := commandtest.NewEnv(t, command.Deps{}, "files.*", "auto")
	result, err := env.Wrap(t, &Create{deps: fixture.deps}).
		Execute(context.Background(), command.Invocation{Conversation: conversation}, json.RawMessage(args))
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestCreateWritesAStagedFileOfItsConversation(t *testing.T) {
	fixture := newFixture(t)
	staged := &codetest.Staged{}
	staged.Put("chat", "run:r1/summary.xlsx", ports.CodeFile{Name: "summary.xlsx", Data: []byte("PK\x03\x04")})
	fixture.deps.Staged = staged
	result := createIn(t, fixture, "chat", `{"path":"summary.xlsx","from":"run:r1/summary.xlsx"}`)
	if result.Status != command.StatusSuccess {
		t.Fatalf("result %+v", result)
	}
	data, err := os.ReadFile(filepath.Join(fixture.root, "summary.xlsx"))
	if err != nil || string(data) != "PK\x03\x04" {
		t.Fatalf("written %q, %v", data, err)
	}
	// The handle is valid only in the conversation of its run.
	result = createIn(t, fixture, "other", `{"path":"other.xlsx","from":"run:r1/summary.xlsx"}`)
	if result.Error == nil || result.Error.Code != errcode.CodeStagedNotFound || result.Error.Params["handle"] != "run:r1/summary.xlsx" {
		t.Fatalf("another conversation: %+v", result)
	}
	if _, err := os.Stat(filepath.Join(fixture.root, "other.xlsx")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a file was written from another conversation's handle: %v", err)
	}
}

func TestCreateTakesEitherContentOrFrom(t *testing.T) {
	fixture := newFixture(t)
	for _, args := range []string{`{"path":"a.txt"}`, `{"path":"a.txt","content":"x","from":"run:r1/a.txt"}`} {
		if result := createIn(t, fixture, "chat", args); result.Status == command.StatusSuccess {
			t.Fatalf("%s: %+v", args, result)
		}
	}
	// Without a store of staged files, no handle is known.
	if result := createIn(t, fixture, "chat", `{"path":"a.txt","from":"run:r1/a.txt"}`); result.Error == nil ||
		result.Error.Code != errcode.CodeStagedNotFound {
		t.Fatalf("no store: %+v", result)
	}
	if result := createIn(t, fixture, "chat", `{"path":"empty.txt","content":""}`); result.Status != command.StatusSuccess {
		t.Fatalf("an empty text file: %+v", result)
	}
}
