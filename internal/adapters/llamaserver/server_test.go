package llamaserver_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/llamaserver"
	"github.com/easycraft/kleia/internal/adapters/llamaserver/llamaservertest"
)

// fakeServer returns options that start the fake server, and the folder of
// its side files (pid, args).
func fakeServer(t *testing.T, env ...string) (llamaserver.Options, string) {
	t.Helper()
	exe, err := llamaservertest.Build()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	env = append(env,
		"FAKE_PID_FILE="+filepath.Join(dir, "pid"),
		"FAKE_ARGS_FILE="+filepath.Join(dir, "args"))
	return llamaserver.Options{
		Executable:   func() (string, error) { return exe, nil },
		Args:         []string{"--model", "/models/m.gguf"},
		IdleTimeout:  time.Hour,
		StartTimeout: 10 * time.Second,
		Env:          env,
	}, dir
}

func embed(t *testing.T, ep llamaserver.Endpoint, key string) int {
	t.Helper()
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, ep.BaseURL+"/v1/embeddings",
		strings.NewReader(`{"input":["hello"]}`))
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode
}

func readPid(t *testing.T, dir string) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(string(data))
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("still not %s after 5 s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestServerStartsOnDemandLocallyWithAKey(t *testing.T) {
	opts, dir := fakeServer(t, "FAKE_LOAD_DELAY=150ms")
	s := llamaserver.New(opts)
	defer func() { _ = s.Close() }()
	if s.Running() {
		t.Fatal("running before the first request")
	}
	ep, release, err := s.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if !strings.HasPrefix(ep.BaseURL, "http://127.0.0.1:") || len(ep.APIKey) != 64 {
		t.Fatalf("endpoint %+v", ep)
	}
	if code := embed(t, ep, ep.APIKey); code != http.StatusOK {
		t.Fatalf("embedding: %d", code)
	}
	if code := embed(t, ep, "wrong"); code != http.StatusUnauthorized {
		t.Fatalf("a wrong key got %d", code)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	for _, want := range []string{"--offline", "--embeddings", "--host\n127.0.0.1", "--model\n/models/m.gguf"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("args lack %q:\n%s", want, args)
		}
	}
	if strings.Contains(string(args), ep.APIKey) {
		t.Error("the key is on the command line")
	}
	// A second request reuses the running server.
	ep2, release2, err := s.Acquire(context.Background())
	if err != nil || ep2 != ep || s.Starts() != 1 {
		t.Fatalf("second acquire: %+v %v, %d starts", ep2, err, s.Starts())
	}
	release2()
	release2() // idempotent
}

func TestServerStopsAfterTheIdleDelay(t *testing.T) {
	opts, dir := fakeServer(t)
	opts.IdleTimeout = 100 * time.Millisecond
	s := llamaserver.New(opts)
	defer func() { _ = s.Close() }()
	_, release, err := s.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	pid := readPid(t, dir)
	time.Sleep(250 * time.Millisecond)
	if !s.Running() {
		t.Fatal("stopped while a request holds it")
	}
	release()
	eventually(t, "stopped", func() bool { return !s.Running() })
	eventually(t, "gone", func() bool { return !alive(pid) })
	// The next request starts it again.
	if _, release, err = s.Acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	release()
	if s.Starts() != 2 {
		t.Errorf("%d starts", s.Starts())
	}
}

func TestServerIsRestartedAfterACrash(t *testing.T) {
	opts, _ := fakeServer(t, "FAKE_CRASH_AFTER=1")
	s := llamaserver.New(opts)
	defer func() { _ = s.Close() }()
	ep, release, err := s.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if code := embed(t, ep, ep.APIKey); code != http.StatusOK {
		t.Fatalf("embedding: %d", code)
	}
	release()
	eventually(t, "crashed", func() bool { return !s.Running() })
	ep2, release, err := s.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if ep2 == ep || s.Starts() != 2 {
		t.Fatalf("not restarted: %+v, %d starts", ep2, s.Starts())
	}
	if code := embed(t, ep2, ep2.APIKey); code != http.StatusOK {
		t.Fatalf("embedding after the restart: %d", code)
	}
}

func TestServerStartFailures(t *testing.T) {
	opts, _ := fakeServer(t, "FAKE_EXIT=1")
	s := llamaserver.New(opts)
	_, _, err := s.Acquire(context.Background())
	if !errors.Is(err, llamaserver.ErrStartFailed) || !strings.Contains(err.Error(), "asked to exit") {
		t.Fatalf("exiting server: %v", err)
	}

	opts, _ = fakeServer(t, "FAKE_LOAD_DELAY=1h")
	opts.StartTimeout = 300 * time.Millisecond
	s = llamaserver.New(opts)
	if _, _, err := s.Acquire(context.Background()); !errors.Is(err, llamaserver.ErrStartFailed) {
		t.Fatalf("slow server: %v", err)
	}
	if s.Running() {
		t.Error("a server that failed to start is still running")
	}

	opts.Executable = func() (string, error) { return "", llamaserver.ErrRuntimeMissing }
	if _, _, err := llamaserver.New(opts).Acquire(context.Background()); !errors.Is(err, llamaserver.ErrRuntimeMissing) {
		t.Fatalf("missing runtime: %v", err)
	}
	opts.Executable = func() (string, error) { return filepath.Join(t.TempDir(), "none"), nil }
	if _, _, err := llamaserver.New(opts).Acquire(context.Background()); !errors.Is(err, llamaserver.ErrStartFailed) {
		t.Fatalf("missing executable: %v", err)
	}
}

func TestServerClose(t *testing.T) {
	opts, dir := fakeServer(t)
	s := llamaserver.New(opts)
	_, release, err := s.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	pid := readPid(t, dir)
	_ = s.Close()
	release()
	if alive(pid) {
		t.Fatal("the server survives Close")
	}
	if _, _, err := s.Acquire(context.Background()); !errors.Is(err, llamaserver.ErrClosed) {
		t.Fatalf("acquire after close: %v", err)
	}
}

func TestServerConcurrentAcquire(t *testing.T) {
	opts, _ := fakeServer(t, "FAKE_LOAD_DELAY=100ms")
	s := llamaserver.New(opts)
	defer func() { _ = s.Close() }()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			ep, release, err := s.Acquire(context.Background())
			if err != nil {
				t.Error(err)
				return
			}
			defer release()
			if code := embed(t, ep, ep.APIKey); code != http.StatusOK {
				t.Errorf("embedding: %d", code)
			}
		})
	}
	wg.Wait()
	if s.Starts() != 1 {
		t.Errorf("%d starts for concurrent requests", s.Starts())
	}
}
