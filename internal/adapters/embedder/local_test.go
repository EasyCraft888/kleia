package embedder_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/embedmodel"
	"github.com/easycraft/kleia/internal/adapters/embedmodel/embedmodeltest"
	"github.com/easycraft/kleia/internal/adapters/llamaserver"
	"github.com/easycraft/kleia/internal/adapters/llamaserver/llamaservertest"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

type localEnv struct {
	models *embedmodeltest.Server
	spec   embedmodel.Spec
	opts   embedder.LocalOptions
	dir    string
}

func newLocalEnv(t *testing.T) *localEnv {
	t.Helper()
	exe, err := llamaservertest.Build()
	if err != nil {
		t.Fatal(err)
	}
	models := embedmodeltest.New(bytes.Repeat([]byte("GGUF"), 1000))
	t.Cleanup(models.Close)
	dir := t.TempDir()
	spec := models.Spec()
	return &localEnv{models: models, spec: spec, dir: dir, opts: embedder.LocalOptions{
		Model:        spec,
		Models:       embedmodel.New(filepath.Join(dir, "models"), nil),
		Runtime:      func() (string, error) { return exe, nil },
		IdleTimeout:  time.Minute,
		StartTimeout: 10 * time.Second,
		Env:          []string{"FAKE_ARGS_FILE=" + filepath.Join(dir, "args"), "FAKE_INPUTS_FILE=" + filepath.Join(dir, "inputs")},
	}}
}

func TestLocalDownloadsStartsAndEmbeds(t *testing.T) {
	env := newLocalEnv(t)
	var progress []embedmodel.Progress
	env.opts.Progress = func(p embedmodel.Progress) { progress = append(progress, p) }
	env.opts.Model.QueryPrefix, env.opts.Model.DocumentPrefix, env.opts.Model.Pooling = "query: ", "passage: ", "cls"
	l := embedder.NewLocal(env.opts)
	defer func() { _ = l.Close() }()
	if l.Model() != (ports.EmbeddingModel{ID: "test-model", Dimensions: 64}) {
		t.Fatalf("model %+v", l.Model())
	}
	if v, err := l.Embed(context.Background(), ports.EmbedQuery, nil); err != nil || v != nil || l.Running() {
		t.Fatal("an empty batch started something")
	}
	docs, err := l.Embed(context.Background(), ports.EmbedDocument, []string{"Quarterly budget", "Holiday photos"})
	if err != nil {
		t.Fatal(err)
	}
	q, err := l.Embed(context.Background(), ports.EmbedQuery, []string{"budget"})
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != 2 || len(q[0]) != 64 || !l.Running() {
		t.Fatalf("vectors %d, running %v", len(docs), l.Running())
	}
	// The fake embeds the prefixed text.
	if want := embeddertest.Vector("passage: Quarterly budget", 64); embeddertest.Cosine(docs[0], want) < 0.999 {
		t.Error("the document prefix was not added")
	}
	inputs, _ := os.ReadFile(filepath.Join(env.dir, "inputs"))
	if string(inputs) != "passage: Quarterly budget\npassage: Holiday photos\nquery: budget\n" {
		t.Errorf("inputs %q", inputs)
	}
	args, _ := os.ReadFile(filepath.Join(env.dir, "args"))
	if !strings.Contains(string(args), "--model\n"+filepath.Join(env.dir, "models", env.spec.File)) || !strings.Contains(string(args), "--pooling\ncls") {
		t.Errorf("args:\n%s", args)
	}
	if len(progress) == 0 || progress[len(progress)-1].Done != env.spec.Size {
		t.Errorf("progress %v", progress)
	}
	if len(env.models.Ranges()) != 1 {
		t.Errorf("model downloaded %d times", len(env.models.Ranges()))
	}
	_ = l.Close()
	if l.Running() {
		t.Error("running after Close")
	}
}

func TestLocalDefaultsToGranite(t *testing.T) {
	l := embedder.NewLocal(embedder.LocalOptions{})
	if l.Model() != (ports.EmbeddingModel{ID: embedmodel.Granite.ID, Dimensions: 768}) {
		t.Errorf("model %+v", l.Model())
	}
	if err := l.Close(); err != nil {
		t.Error(err)
	}
}

func TestLocalFailures(t *testing.T) {
	env := newLocalEnv(t)
	env.opts.Runtime = func() (string, error) { return "", llamaserver.ErrRuntimeMissing }
	l := embedder.NewLocal(env.opts)
	_, err := l.Embed(context.Background(), ports.EmbedDocument, []string{"x"})
	if !errors.Is(err, embedder.ErrRuntimeMissing) || !errors.Is(err, ports.ErrEmbeddingUnavailable) || embedder.Code(err) != errcode.KnowledgeRuntimeMissing {
		t.Fatalf("missing runtime: %v", err)
	}

	env = newLocalEnv(t)
	env.opts.Env = append(env.opts.Env, "FAKE_EXIT=1")
	l = embedder.NewLocal(env.opts)
	if _, err := l.Embed(context.Background(), ports.EmbedDocument, []string{"x"}); !errors.Is(err, ports.ErrEmbeddingUnavailable) ||
		embedder.Code(err) != errcode.KnowledgeEmbedderUnavailable {
		t.Fatalf("server that does not start: %v", err)
	}

	env = newLocalEnv(t)
	env.models.Fail(503)
	l = embedder.NewLocal(env.opts)
	if _, err := l.Embed(context.Background(), ports.EmbedDocument, []string{"x"}); !errors.Is(err, embedder.ErrModelDownload) ||
		embedder.Code(err) != errcode.KnowledgeModelDownloadFailed {
		t.Fatalf("model download: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := l.Embed(ctx, ports.EmbedDocument, []string{"x"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
}

// promptly fails the test if call takes longer than a second.
func promptly(t *testing.T, what string, call func() error) error {
	t.Helper()
	got := make(chan error, 1)
	go func() { got <- call() }()
	select {
	case err := <-got:
		return err
	case <-time.After(time.Second):
		t.Fatalf("%s: still waiting after a second", what)
		return nil
	}
}

// downloading starts an Embed whose model download stalls, and returns its
// result once it ends.
func downloading(t *testing.T, env *localEnv, l *embedder.Local) <-chan error {
	t.Helper()
	env.models.StallAfter(1000)
	done := make(chan error, 1)
	go func() {
		_, err := l.Embed(context.Background(), ports.EmbedDocument, []string{"x"})
		done <- err
	}()
	part := filepath.Join(env.dir, "models", env.spec.File+".part")
	deadline := time.Now().Add(5 * time.Second)
	for {
		if info, err := os.Stat(part); err == nil && info.Size() == 1000 {
			return done
		}
		if time.Now().After(deadline) {
			t.Fatal("the download did not start")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestLocalCallersDoNotWaitForTheDownloadOfOthers(t *testing.T) {
	env := newLocalEnv(t)
	l := embedder.NewLocal(env.opts)
	defer func() { _ = l.Close() }()
	first := downloading(t, env, l)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := promptly(t, "cancelled search", func() error {
		_, err := l.Embed(ctx, ports.EmbedQuery, []string{"budget"})
		return err
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled search: %v", err)
	}
	if running := l.Running(); running {
		t.Fatal("running during the download")
	}
	env.models.Resume()
	if err := <-first; err != nil {
		t.Fatal(err)
	}
}

func TestLocalCloseDoesNotWaitForTheDownload(t *testing.T) {
	env := newLocalEnv(t)
	l := embedder.NewLocal(env.opts)
	pending := downloading(t, env, l)
	if err := promptly(t, "Close", l.Close); err != nil {
		t.Fatal(err)
	}
	// The call that waited for the download stops with Kleia.
	if err := promptly(t, "pending Embed", func() error { return <-pending }); !errors.Is(err, llamaserver.ErrClosed) ||
		!errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Fatalf("pending Embed: %v", err)
	}
	if _, err := l.Embed(context.Background(), ports.EmbedDocument, []string{"x"}); !errors.Is(err, llamaserver.ErrClosed) {
		t.Fatalf("Embed after Close: %v", err)
	}
	if l.Running() {
		t.Error("running after Close")
	}
}
