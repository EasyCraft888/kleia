package acceptance_test

// Helpers that keep the suite fast. initScenario registers every domain for
// every scenario, so whatever a step registration or a Before hook costs is
// paid ~800 times: compile each step expression once, and migrate the
// database schema once.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"sync/atomic"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
)

var stepExprs sync.Map // expression → *regexp.Regexp

// step registers a step as sc.Step does, but compiles its expression once for
// the whole run instead of once per scenario.
func step(sc *godog.ScenarioContext, expr string, fn any) {
	re, ok := stepExprs.Load(expr)
	if !ok {
		re, _ = stepExprs.LoadOrStore(expr, regexp.MustCompile(expr))
	}
	sc.Step(re.(*regexp.Regexp), fn)
}

var (
	scratchOnce sync.Once
	scratchDir  string
	templateDB  string
	scratchErr  error
	memoryDBs   atomic.Int64
)

// scratch creates, once, the run's directory and in it a database migrated to
// the current schema, copied by openStore.
func scratch() (string, error) {
	scratchOnce.Do(func() {
		if scratchDir, scratchErr = os.MkdirTemp("", "kleia-acceptance-run-"); scratchErr != nil {
			return
		}
		templateDB = filepath.Join(scratchDir, "template.db")
		s, err := sqlite.Open(context.Background(), templateDB)
		if err != nil {
			scratchErr = err
			return
		}
		// Closing the last connection checkpoints the WAL into the file.
		scratchErr = s.Close()
	})
	return scratchDir, scratchErr
}

// removeScratch deletes the run's directory, if it was created.
func removeScratch() {
	if scratchDir != "" {
		_ = os.RemoveAll(scratchDir)
	}
}

// openStore opens the conversation store at path as sqlite.Open does. A path
// that does not exist yet starts from a copy of the migrated template, which
// the migrator then finds up to date; an existing file is opened as it is, so
// scenarios about migrating or reopening a database still exercise them.
// ":memory:" gets a fresh file of its own in the run's directory.
func openStore(ctx context.Context, path string) (*sqlite.Store, error) {
	dir, err := scratch()
	if err != nil {
		return nil, fmt.Errorf("acceptance: template database: %w", err)
	}
	if path == ":memory:" {
		path = filepath.Join(dir, fmt.Sprintf("memory-%d.db", memoryDBs.Add(1)))
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if err := copyFile(templateDB, path); err != nil {
			return nil, fmt.Errorf("acceptance: copying the template database: %w", err)
		}
	}
	return sqlite.Open(ctx, path) //nolint:wrapcheck // the adapter's own errors
}

func copyFile(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	dst, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		return err
	}
	return dst.Close()
}
