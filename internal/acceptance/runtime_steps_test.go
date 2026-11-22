package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing/fstest"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/llamaserver"
	"github.com/easycraft/kleia/internal/adapters/llamaserver/llamaservertest"
	"github.com/easycraft/kleia/internal/appdirs"
)

// Embedded runtime steps (E16-3): the fake llama-server packed by
// llamaserver.Pack as the build packs the real one, installed into a
// temporary data folder and run by the real llamaserver.Server.

type runtimeWorld struct {
	dir      string
	dirs     appdirs.Dirs
	payload  fs.FS
	manifest llamaserver.Manifest
	env      []string
	idle     time.Duration
	server   *llamaserver.Server
	endpoint llamaserver.Endpoint
	release  func()
	err      error
	parent   *exec.Cmd
}

var rtw *runtimeWorld

func (w *runtimeWorld) sideFile(name string) string { return filepath.Join(w.dir, name) }

func (w *runtimeWorld) ensureServer() *llamaserver.Server {
	if w.server == nil {
		w.server = llamaserver.New(llamaserver.Options{
			Executable:   func() (string, error) { return llamaserver.Install(w.payload, filepath.Join(w.dirs.Data, "runtime")) },
			IdleTimeout:  w.idle,
			StartTimeout: 10 * time.Second,
			Env:          append(w.env, "FAKE_PID_FILE="+w.sideFile("pid"), "FAKE_ARGS_FILE="+w.sideFile("args")),
		})
	}
	return w.server
}

func (w *runtimeWorld) request(ctx context.Context) {
	if w.release != nil {
		w.release()
		w.release = nil
	}
	w.endpoint, w.release, w.err = w.ensureServer().Acquire(ctx)
}

func (w *runtimeWorld) embed(key string) (int, error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, w.endpoint.BaseURL+"/v1/embeddings",
		strings.NewReader(`{"input":["hello"]}`))
	if err != nil {
		return 0, fmt.Errorf("request: %w", err)
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("request: %w", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

func waitFor(d time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
	return true
}

func initRuntime(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		rtw = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if rtw != nil {
			if rtw.release != nil {
				rtw.release()
			}
			if rtw.server != nil {
				_ = rtw.server.Close()
			}
			if rtw.parent != nil {
				_ = rtw.parent.Process.Kill()
				_ = rtw.parent.Wait()
			}
			_ = os.RemoveAll(rtw.dir)
		}
		return ctx, nil
	})
	world := func() (*runtimeWorld, error) {
		if rtw == nil {
			return nil, errors.New("no runtime: the Background embeds one")
		}
		return rtw, nil
	}

	sc.Step(`^the build embeds a llama-server runtime$`, func() error {
		exe, err := llamaservertest.Build()
		if err != nil {
			return err
		}
		archive, err := llamaservertest.OfficialArchive(exe)
		if err != nil {
			return err
		}
		dir, err := os.MkdirTemp("", "kleia-runtime-")
		if err != nil {
			return fmt.Errorf("temporary folder: %w", err)
		}
		payload := filepath.Join(dir, "payload")
		m, err := llamaserver.Pack(archive, llamaserver.TarGz, llamaserver.Target, payload)
		if err != nil {
			return err
		}
		rtw = &runtimeWorld{dir: dir, dirs: appdirs.In(filepath.Join(dir, "Kleia")), payload: os.DirFS(payload), manifest: m}
		return nil
	})
	sc.Step(`^the build embeds no llama-server runtime$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.payload = fstest.MapFS{}
		return nil
	})
	sc.Step(`^the server takes (\d+) milliseconds to load its model$`, func(ms int) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.env = append(w.env, fmt.Sprintf("FAKE_LOAD_DELAY=%dms", ms))
		return nil
	})
	sc.Step(`^an idle delay of (\d+) milliseconds$`, func(ms int) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.idle = time.Duration(ms) * time.Millisecond
		return nil
	})
	sc.Step(`^the server crashes after its first embedding$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.env = append(w.env, "FAKE_CRASH_AFTER=1")
		return nil
	})
	sc.Step(`^the runtime was extracted and its server executable was modified since$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		exe, err := llamaserver.Install(w.payload, filepath.Join(w.dirs.Data, "runtime"))
		if err != nil {
			return err
		}
		return os.WriteFile(exe, []byte("#!/bin/sh\nexit 0\n"), 0o700) //nolint:gosec // the test's own runtime
	})

	sc.Step(`^an embedding request needs the server$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.request(ctx)
		return nil
	})
	sc.Step(`^no request comes for (\d+) milliseconds$`, func(ms int) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.release != nil {
			w.release()
			w.release = nil
		}
		time.Sleep(time.Duration(ms) * time.Millisecond)
		return nil
	})
	sc.Step(`^the server crashes$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if code, err := w.embed(w.endpoint.APIKey); err != nil || code != http.StatusOK {
			return fmt.Errorf("embedding before the crash: %d %w", code, err)
		}
		if !waitFor(5*time.Second, func() bool { return !w.server.Running() }) {
			return errors.New("the server did not crash")
		}
		return nil
	})

	sc.Step(`^the runtime is extracted into the data folder, in a folder named after its build$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("request failed: %w", w.err)
		}
		exe := filepath.Join(w.dirs.Data, "runtime", llamaserver.Build, w.manifest.Executable)
		if _, err := os.Stat(exe); err != nil {
			return fmt.Errorf("no runtime at %s: %w", exe, err)
		}
		return nil
	})
	sc.Step(`^every file of the runtime matches its manifest$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		return llamaserver.Verify(filepath.Join(w.dirs.Data, "runtime", llamaserver.Build), w.manifest)
	})
	sc.Step(`^the server answers the embedding request$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("request failed: %w", w.err)
		}
		code, err := w.embed(w.endpoint.APIKey)
		if err != nil || code != http.StatusOK {
			return fmt.Errorf("embedding: %d %w", code, err)
		}
		return nil
	})
	sc.Step(`^no server is running$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.server != nil && w.server.Running() {
			return errors.New("a server is running")
		}
		return nil
	})
	sc.Step(`^the server was started (\d+) times?$`, func(n int) error {
		w, err := world()
		if err != nil {
			return err
		}
		if got := w.server.Starts(); got != n {
			return fmt.Errorf("started %d times", got)
		}
		return nil
	})
	sc.Step(`^the server listens on 127\.0\.0\.1$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("request failed: %w", w.err)
		}
		u, err := url.Parse(w.endpoint.BaseURL)
		if err != nil || u.Hostname() != "127.0.0.1" {
			return fmt.Errorf("endpoint %s", w.endpoint.BaseURL)
		}
		return nil
	})
	sc.Step(`^a request without the key is refused$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if code, err := w.embed(""); err != nil || code != http.StatusUnauthorized {
			return fmt.Errorf("without the key: %d %w", code, err)
		}
		return nil
	})
	sc.Step(`^the server runs with "([^"]+)" and "([^"]+)"$`, func(a, b string) error {
		w, err := world()
		if err != nil {
			return err
		}
		args, err := os.ReadFile(w.sideFile("args"))
		if err != nil {
			return fmt.Errorf("arguments: %w", err)
		}
		for _, f := range []string{a, b} {
			if !strings.Contains("\n"+string(args)+"\n", "\n"+f+"\n") {
				return fmt.Errorf("no %s in:\n%s", f, args)
			}
		}
		return nil
	})
	sc.Step(`^the key is not on the server's command line$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		args, err := os.ReadFile(w.sideFile("args"))
		if err != nil {
			return fmt.Errorf("arguments: %w", err)
		}
		if w.endpoint.APIKey == "" || strings.Contains(string(args), w.endpoint.APIKey) {
			return errors.New("the key is on the command line")
		}
		return nil
	})
	sc.Step(`^Kleia runs the server through its supervisor$`, func() error {
		if runtime.GOOS == "windows" {
			return godog.ErrSkip // a job object, killed by the system, replaces the supervisor
		}
		w, err := world()
		if err != nil {
			return err
		}
		w.parent, err = llamaservertest.StartParent(w.sideFile("pid"))
		return err
	})
	sc.Step(`^Kleia crashes$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if err := w.parent.Process.Kill(); err != nil {
			return fmt.Errorf("killing Kleia: %w", err)
		}
		_ = w.parent.Wait()
		w.parent = nil
		return nil
	})
	sc.Step(`^the server is gone within (\d+) seconds$`, func(s int) error {
		w, err := world()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(w.sideFile("pid"))
		if err != nil {
			return fmt.Errorf("server pid: %w", err)
		}
		pid, err := strconv.Atoi(string(data))
		if err != nil {
			return fmt.Errorf("server pid: %w", err)
		}
		if !waitFor(time.Duration(s)*time.Second, func() bool { return !processAlive(pid) }) {
			return fmt.Errorf("the server %d survives Kleia", pid)
		}
		return nil
	})
	sc.Step(`^the request fails because the runtime is missing$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if !errors.Is(w.err, llamaserver.ErrRuntimeMissing) {
			return fmt.Errorf("error %w, want a missing runtime", w.err)
		}
		return nil
	})
}
