package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/llamaserver"
)

// Six-target steps (E16-9): the real fetch tool and Go toolchain, run from
// the repository root, as `task llama:targets` and CI run them.

type targetsWorld struct {
	dir    string
	exe    string
	output string
	err    error
}

var tgw *targetsWorld

// repoRoot is the root of the repository: the acceptance tests run in
// internal/acceptance.
const repoRoot = "../.."

func goRun(ctx context.Context, env []string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = repoRoot
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("go %s: %w\n%s", strings.Join(args, " "), err, out)
	}
	return string(out), nil
}

func splitTarget(t string) (goos, goarch string, err error) {
	goos, goarch, ok := strings.Cut(t, "/")
	if !ok {
		return "", "", fmt.Errorf("target %q: want goos/goarch", t)
	}
	return goos, goarch, nil
}

func initTargets(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		tgw = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if tgw != nil {
			_ = os.RemoveAll(tgw.dir)
		}
		return ctx, nil
	})
	world := func() (*targetsWorld, error) {
		if tgw != nil {
			return tgw, nil
		}
		dir, err := os.MkdirTemp("", "kleia-targets-")
		if err != nil {
			return nil, fmt.Errorf("temporary folder: %w", err)
		}
		tgw = &targetsWorld{dir: dir}
		return tgw, nil
	}

	step(sc, `^a llama\.cpp archive is pinned, with its SHA-256, for exactly:$`, func(table *godog.Table) error {
		var want, got []string
		for _, row := range table.Rows {
			want = append(want, row.Cells[0].Value)
		}
		sha := regexp.MustCompile(`^[0-9a-f]{64}$`)
		for target, a := range llamaserver.Releases {
			if !sha.MatchString(a.SHA256) || !strings.Contains(a.URL, "/"+llamaserver.Build+"/") {
				return fmt.Errorf("%s: %+v", target, a)
			}
			got = append(got, target)
		}
		sort.Strings(got)
		if !slices.Equal(got, want) {
			return fmt.Errorf("pinned targets %v", got)
		}
		return nil
	})
	fetch := func(ctx context.Context, goos, goarch string) error {
		_, err := goRun(ctx, nil, "run", "./tools/fetchllama", "-goos", goos, "-goarch", goarch)
		return err
	}
	step(sc, `^the payload of "([^"]+)" is fetched$`, func(ctx context.Context, target string) error {
		goos, goarch, err := splitTarget(target)
		if err != nil {
			return err
		}
		return fetch(ctx, goos, goarch)
	})
	step(sc, `^the payload of this system is fetched$`, func(ctx context.Context) error {
		return fetch(ctx, runtime.GOOS, runtime.GOARCH)
	})
	step(sc, `^llamacheck is built for "([^"]+)"$`, func(ctx context.Context, target string) error {
		w, err := world()
		if err != nil {
			return err
		}
		goos, goarch, err := splitTarget(target)
		if err != nil {
			return err
		}
		w.exe, err = filepath.Abs(filepath.Join(w.dir, "llamacheck-"+goos+"_"+goarch))
		if err != nil {
			return fmt.Errorf("output: %w", err)
		}
		w.output, w.err = goRun(ctx, []string{"CGO_ENABLED=0", "GOOS=" + goos, "GOARCH=" + goarch},
			"build", "-o", w.exe, "./cmd/llamacheck")
		return nil
	})
	step(sc, `^the build succeeds$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return w.err
		}
		if _, err := os.Stat(w.exe); err != nil {
			return fmt.Errorf("no executable: %w", err)
		}
		return nil
	})
	step(sc, `^the executable embeds the payload of "([^"]+)" and no other$`, func(ctx context.Context, target string) error {
		w, err := world()
		if err != nil {
			return err
		}
		for _, other := range []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64", "windows/amd64", "windows/arm64"} {
			goos, goarch, _ := splitTarget(other)
			_, err := goRun(ctx, nil, "run", "./tools/fetchllama", "-goos", goos, "-goarch", goarch, "-verify", w.exe)
			switch {
			case other == target && err != nil:
				return err
			case other != target && err == nil:
				return fmt.Errorf("the executable for %s also embeds the payload of %s", target, other)
			}
		}
		return nil
	})
	step(sc, `^llamacheck runs with the pinned model$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		cache, err := os.UserCacheDir()
		if err != nil {
			return fmt.Errorf("cache folder: %w", err)
		}
		w.output, w.err = goRun(ctx, nil, "run", "./cmd/llamacheck", "-models", filepath.Join(cache, "kleia", "models"))
		return nil
	})
	step(sc, `^it reports (\d+) sentences embedded, in (\d+) dimensions$`, func(n, dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return w.err
		}
		if want := fmt.Sprintf("%d sentences embedded, %d dimensions", n, dims); !strings.Contains(w.output, want) {
			return errors.New("output:\n" + w.output)
		}
		return nil
	})
}
