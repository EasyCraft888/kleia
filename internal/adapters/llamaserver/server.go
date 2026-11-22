package llamaserver

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/adapters/procsup"
)

// Default delays of the server.
const (
	// DefaultIdleTimeout: the server stops after a minute without request.
	// An indexing chains thousands of requests and a few searches in a row
	// would otherwise pay the model's load each time.
	DefaultIdleTimeout = time.Minute
	// DefaultStartTimeout bounds the start, the model's load included.
	DefaultStartTimeout = 2 * time.Minute
	// stopGrace is how long a stopped server has to exit before it is
	// killed.
	stopGrace = 5 * time.Second
)

// Failures of the server.
var (
	// ErrStartFailed: the server did not answer /health in time, or exited
	// while starting.
	ErrStartFailed = errors.New("llamaserver: the server did not start")
	// ErrClosed: the server was closed (Kleia is shutting down).
	ErrClosed = errors.New("llamaserver: closed")
)

// Options configure a Server.
type Options struct {
	// Executable returns the path of a verified llama-server; it runs
	// before each start (Install checks every file against the manifest).
	Executable func() (string, error)
	// Args are added to the command line: the model and the embedding
	// options.
	Args []string
	// IdleTimeout: the delay without request before the server stops;
	// zero is DefaultIdleTimeout.
	IdleTimeout time.Duration
	// StartTimeout bounds a start; zero is DefaultStartTimeout.
	StartTimeout time.Duration
	// Supervisor is the executable re-run as a supervisor (Kleia's own,
	// os.Executable), which kills the server as soon as Kleia is gone,
	// crash included. Empty on Windows, where a job object does the same.
	Supervisor string
	// Env is added to the server's environment (tests).
	Env []string
}

// Endpoint is how to reach a running server.
type Endpoint struct {
	BaseURL string // http://127.0.0.1:<port>
	APIKey  string // random, new at each start
}

// Server runs llama-server while it is needed: Acquire starts it on the
// first request, the last Release arms the idle delay, and the idle delay
// stops it. A crash is noticed on the next Acquire, which starts it again.
type Server struct {
	opts Options

	mu     sync.Mutex
	proc   *process
	refs   int
	idle   *time.Timer
	closed bool
	starts int
}

// New returns a stopped server.
func New(opts Options) *Server {
	if opts.IdleTimeout <= 0 {
		opts.IdleTimeout = DefaultIdleTimeout
	}
	if opts.StartTimeout <= 0 {
		opts.StartTimeout = DefaultStartTimeout
	}
	return &Server{opts: opts}
}

// Acquire returns the endpoint of a running server, starting it if needed.
// The caller calls release once its requests are done; the server stops
// after the idle delay that follows the last release.
func (s *Server) Acquire(ctx context.Context) (ep Endpoint, release func(), err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return Endpoint{}, nil, ErrClosed
	}
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
	if s.proc != nil && s.proc.exited() {
		s.proc.cleanup() // what the platform attached (a job handle) goes with it
		s.proc = nil     // crashed, or stopped by the idle delay: start again
	}
	if s.proc == nil {
		p, err := s.start(ctx)
		if err != nil {
			s.armIdle()
			return Endpoint{}, nil, err
		}
		s.proc = p
		s.starts++
	}
	s.refs++
	var once sync.Once
	return s.proc.endpoint, func() { once.Do(s.release) }, nil
}

func (s *Server) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refs--
	if s.refs == 0 {
		s.armIdle()
	}
}

// armIdle stops the current process after the idle delay, unless a request
// comes first. Called with s.mu held.
func (s *Server) armIdle() {
	p := s.proc
	if p == nil {
		return
	}
	s.idle = time.AfterFunc(s.opts.IdleTimeout, func() {
		s.mu.Lock()
		if s.proc != p || s.refs > 0 {
			s.mu.Unlock()
			return
		}
		s.proc = nil
		s.mu.Unlock()
		p.stop()
	})
}

// Running tells whether a server process is alive.
func (s *Server) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.proc != nil && !s.proc.exited()
}

// Starts is the number of starts so far (a restart after a crash counts).
func (s *Server) Starts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.starts
}

// Close stops the server for good.
func (s *Server) Close() error {
	s.mu.Lock()
	s.closed = true
	if s.idle != nil {
		s.idle.Stop()
	}
	p := s.proc
	s.proc = nil
	s.mu.Unlock()
	if p != nil {
		p.stop()
	}
	return nil
}

// process is a running server.
type process struct {
	cmd      *exec.Cmd
	done     chan struct{} // closed once the process exited
	endpoint Endpoint
	output   *tail
	cleanup  func() // releases what the platform attached (a job object)
}

func (p *process) exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// stop asks the process to exit, then kills it after stopGrace.
func (p *process) stop() {
	if !p.exited() {
		procsup.Terminate(p.cmd)
		select {
		case <-p.done:
		case <-time.After(stopGrace):
			procsup.Kill(p.cmd)
			<-p.done
		}
	}
	p.cleanup()
}

func (s *Server) start(ctx context.Context) (*process, error) {
	exe, err := s.opts.Executable()
	if err != nil {
		return nil, err
	}
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	key, err := randomKey()
	if err != nil {
		return nil, err
	}
	args := append([]string{
		"--host", "127.0.0.1", "--port", strconv.Itoa(port),
		"--offline", "--embeddings", "--no-webui",
	}, s.opts.Args...)
	env := append(baseEnv(), "LLAMA_API_KEY="+key)
	env = append(env, s.opts.Env...)

	cmd := procsup.Command(exe, args, env, s.opts.Supervisor)
	out := &tail{}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrStartFailed, err)
	}
	cleanup, err := procsup.Attach(cmd)
	if err != nil {
		procsup.Kill(cmd)
		_ = cmd.Wait()
		return nil, fmt.Errorf("%w: %w", ErrStartFailed, err)
	}
	p := &process{
		cmd: cmd, done: make(chan struct{}), output: out, cleanup: cleanup,
		endpoint: Endpoint{BaseURL: "http://127.0.0.1:" + strconv.Itoa(port), APIKey: key},
	}
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()
	if err := s.waitHealthy(ctx, p); err != nil {
		p.stop()
		return nil, err
	}
	return p, nil
}

// waitHealthy polls /health until it answers 200 (llama-server answers 503
// while it loads the model).
func (s *Server) waitHealthy(ctx context.Context, p *process) error {
	ctx, cancel := context.WithTimeout(ctx, s.opts.StartTimeout)
	defer cancel()
	client := &http.Client{Timeout: time.Second}
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.endpoint.BaseURL+"/health", nil)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrStartFailed, err)
		}
		req.Header.Set("Authorization", "Bearer "+p.endpoint.APIKey)
		if resp, err := client.Do(req); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-p.done:
			return fmt.Errorf("%w: the server exited: %s", ErrStartFailed, p.output.String())
		case <-ctx.Done():
			return fmt.Errorf("%w: %w", ErrStartFailed, ctx.Err())
		case <-tick.C:
		}
	}
}

func freePort() (int, error) {
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("llamaserver: free port: %w", err)
	}
	defer func() { _ = l.Close() }()
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("llamaserver: free port: not a TCP address")
	}
	return addr.Port, nil
}

func randomKey() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("llamaserver: key: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// baseEnv is the few variables a program needs to run, never the rest of
// Kleia's environment (which may hold KLEIA_SECRET_… or provider keys).
func baseEnv() []string {
	var env []string
	for _, k := range []string{"PATH", "HOME", "USERPROFILE", "SystemRoot", "TMPDIR", "TEMP", "TMP", "LANG", "LC_ALL"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// tail keeps the last bytes the server wrote, to explain a failed start.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

const tailSize = 4096

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if len(t.buf) > tailSize {
		t.buf = t.buf[len(t.buf)-tailSize:]
	}
	return len(b), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
