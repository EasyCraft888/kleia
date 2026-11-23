package acceptance_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/embedmodel"
	"github.com/easycraft/kleia/internal/adapters/embedmodel/embedmodeltest"
	"github.com/easycraft/kleia/internal/appdirs"
)

// Model download steps (E16-4): the real embedmodel.Downloader into the
// models folder of a temporary data folder, against a local HTTP server
// (embedmodeltest), or Hugging Face under @network.

type modelWorld struct {
	dir      string
	dirs     appdirs.Dirs
	server   *embedmodeltest.Server
	spec     embedmodel.Spec
	progress []embedmodel.Progress
	err      error
}

var mdl *modelWorld

func initModel(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		mdl = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if mdl != nil {
			if mdl.server != nil {
				mdl.server.Close()
			}
			_ = os.RemoveAll(mdl.dir)
		}
		return ctx, nil
	})
	newWorld := func() error {
		dir, err := os.MkdirTemp("", "kleia-model-")
		if err != nil {
			return fmt.Errorf("temporary folder: %w", err)
		}
		mdl = &modelWorld{dir: dir, dirs: appdirs.In(filepath.Join(dir, "Kleia"))}
		return nil
	}
	world := func() (*modelWorld, error) {
		if mdl == nil {
			return nil, errors.New("no model: a Given step sets one")
		}
		return mdl, nil
	}

	step(sc, `^the default model is "([^"]+)", with (\d+) dimensions$`, func(id string, dims int) error {
		if g := embedmodel.Granite; g.ID != id || g.Dimensions != dims {
			return fmt.Errorf("default model %s, %d dimensions", g.ID, g.Dimensions)
		}
		return nil
	})
	step(sc, `^its address names a fixed revision and its SHA-256 is fixed$`, func() error {
		g := embedmodel.Granite
		if !regexp.MustCompile(`/resolve/[0-9a-f]{40}/`).MatchString(g.URL) {
			return fmt.Errorf("%s names no commit", g.URL)
		}
		if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(g.SHA256) || g.Size <= 0 {
			return fmt.Errorf("checksum %q, size %d", g.SHA256, g.Size)
		}
		return nil
	})
	step(sc, `^a model of (\d+) bytes served locally$`, func(n int) error {
		if err := newWorld(); err != nil {
			return err
		}
		content := bytes.Repeat([]byte("GGUF"), n/4+1)[:n]
		mdl.server = embedmodeltest.New(content)
		mdl.spec = mdl.server.Spec()
		return nil
	})
	step(sc, `^the pinned default model and an empty models folder$`, func() error {
		if err := newWorld(); err != nil {
			return err
		}
		mdl.spec = embedmodel.Granite
		return nil
	})
	step(sc, `^the connection drops after (\d+) bytes$`, func(n int64) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.server.CutAfter(n)
		return nil
	})
	step(sc, `^the checksum pinned for the model is wrong$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.spec.SHA256 = strings.Repeat("0", 64)
		return nil
	})
	step(sc, `^the model server answers (\d+)$`, func(status int) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.server.Fail(status)
		return nil
	})
	step(sc, `^a model file that does not match its checksum is in the models folder$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if err := os.MkdirAll(w.dirs.Models, 0o700); err != nil {
			return fmt.Errorf("models folder: %w", err)
		}
		return os.WriteFile(filepath.Join(w.dirs.Models, w.spec.File), []byte("tampered"), 0o600)
	})

	step(sc, `^Kleia needs the model$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.progress = nil
		// A new Downloader each time, as after a restart of Kleia.
		_, w.err = embedmodel.New(w.dirs.Models, nil).Ensure(ctx, w.spec, func(p embedmodel.Progress) {
			w.progress = append(w.progress, p)
		})
		return nil
	})

	step(sc, `^the model is in the models folder and matches its checksum$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("download failed: %w", w.err)
		}
		data, err := os.ReadFile(filepath.Join(w.dirs.Models, w.spec.File))
		if err != nil {
			return fmt.Errorf("model file: %w", err)
		}
		if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != w.spec.SHA256 {
			return errors.New("the model in place does not match its checksum")
		}
		return nil
	})
	step(sc, `^the model is not in the models folder$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(w.dirs.Models, w.spec.File)); !errors.Is(err, os.ErrNotExist) {
			return errors.New("a model file is in place")
		}
		return nil
	})
	step(sc, `^the progress went from 0 to (\d+) bytes of (\d+), never backwards$`, func(done, total int64) error {
		w, err := world()
		if err != nil {
			return err
		}
		p := w.progress
		if len(p) < 2 || p[0].Done != 0 || p[len(p)-1] != (embedmodel.Progress{Done: done, Total: total}) {
			return fmt.Errorf("progress %v", p)
		}
		for i := 1; i < len(p); i++ {
			if p[i].Done < p[i-1].Done || p[i].Total != total {
				return fmt.Errorf("progress goes back: %v", p)
			}
		}
		return nil
	})
	step(sc, `^no temporary file is left$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(w.dirs.Models, w.spec.File+".part")); !errors.Is(err, os.ErrNotExist) {
			return errors.New("a temporary file is left")
		}
		return nil
	})
	step(sc, `^the download asked for the bytes from (\d+) on$`, func(n int) error {
		w, err := world()
		if err != nil {
			return err
		}
		r := w.server.Ranges()
		if want := fmt.Sprintf("bytes=%d-", n); len(r) == 0 || r[len(r)-1] != want {
			return fmt.Errorf("ranges %q, want %s last", r, want)
		}
		return nil
	})
	step(sc, `^the download fails because the model is (corrupted|unavailable)$`, func(why string) error {
		w, err := world()
		if err != nil {
			return err
		}
		want := embedmodel.ErrCorrupted
		if why == "unavailable" {
			want = embedmodel.ErrUnavailable
		}
		if !errors.Is(w.err, want) {
			return fmt.Errorf("error %w, want %w", w.err, want)
		}
		return nil
	})
}
