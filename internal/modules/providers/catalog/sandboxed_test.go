package catalog_test

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/sandboxtest"
)

// The sandboxed provider (E20-3). The catalog owns the process: Acquire(ctx,
// conversation, provider) starts it for the first conversation and
// Release(ctx, conversation, provider) stops it when the last one leaves;
// Close(ctx) stops it at shutdown.

const (
	scratch    = "/scratch/kleia"
	executable = "/opt/llama/llama-server"
	modelPath  = "/models/qwen3.gguf"
)

// socketSandbox is the sandboxtest fake whose runs are reachable at a unix
// socket.
type socketSandbox struct {
	*sandboxtest.Sandbox
	socket string
}

func (s socketSandbox) Start(ctx context.Context, spec ports.SandboxSpec) (ports.SandboxRun, error) {
	run, err := s.Sandbox.Start(ctx, spec)
	if err == nil {
		run.Endpoint = s.socket
	}
	return run, err
}

func sandboxedSettings() ports.Settings {
	return ports.Settings{Providers: []ports.ProviderConfig{
		{ID: "local", Kind: "sandboxed", ModelPath: modelPath, ExecutablePath: executable, Local: true},
		{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1", Models: []string{"qwen3-32b"}},
	}}
}

func sandboxedCatalog(sb ports.Sandbox) *catalog.Catalog {
	return catalog.New(sandboxedSettings, noSecrets{},
		catalog.WithSandbox(sb, scratch, nil))
}

// The first test of the ticket: the process starts on the first Acquire of a
// conversation, not on the second.
func TestFirstAcquireStartsTheProcessAndTheSecondDoesNot(t *testing.T) {
	fake := sandboxtest.New()
	c := sandboxedCatalog(fake)
	ctx := context.Background()

	if err := c.Acquire(ctx, "c1", "local"); err != nil {
		t.Fatal(err)
	}
	if err := c.Acquire(ctx, "c1", "local"); err != nil {
		t.Fatal(err)
	}
	starts := fake.Starts()
	if len(starts) != 1 {
		t.Fatalf("%d starts, want 1", len(starts))
	}
	// The paths are the ones the user saved, not constants of the composition.
	if starts[0].Executable != executable || starts[0].ModelPath != modelPath || starts[0].ScratchDir != filepath.Join(scratch, "local") {
		t.Errorf("spec %+v", starts[0])
	}
}

func TestTheProcessStopsWhenTheLastConversationLeaves(t *testing.T) {
	fake := sandboxtest.New()
	c := sandboxedCatalog(fake)
	ctx := context.Background()
	for _, id := range []ports.ConversationID{"c1", "c2"} {
		if err := c.Acquire(ctx, id, "local"); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(fake.Starts()); got != 1 {
		t.Fatalf("%d starts for two conversations", got)
	}
	// c1 sent twice, then leaves once: it holds the process once, not twice.
	_ = c.Acquire(ctx, "c1", "local")
	if err := c.Release(ctx, "c1", "local"); err != nil {
		t.Fatal(err)
	}
	if fake.Stops() != 0 {
		t.Fatal("stopped while c2 still holds the process")
	}
	if err := c.Release(ctx, "c2", "local"); err != nil {
		t.Fatal(err)
	}
	if fake.Stops() != 1 {
		t.Fatalf("%d stops, want 1", fake.Stops())
	}
	// A conversation coming back starts a new process.
	if err := c.Acquire(ctx, "c1", "local"); err != nil {
		t.Fatal(err)
	}
	if got := len(fake.Starts()); got != 2 {
		t.Errorf("%d starts, want 2", got)
	}
}

func TestReleasingWhatWasNotAcquiredChangesNothing(t *testing.T) {
	fake := sandboxtest.New()
	c := sandboxedCatalog(fake)
	ctx := context.Background()
	if err := c.Release(ctx, "c1", "local"); err != nil {
		t.Fatal(err)
	}
	_ = c.Acquire(ctx, "c1", "local")
	_ = c.Release(ctx, "c2", "local")
	if fake.Stops() != 0 {
		t.Error("a conversation that never acquired stopped the process")
	}
}

func TestOtherKindsAndUnknownProvidersAreIgnored(t *testing.T) {
	fake := sandboxtest.New()
	c := sandboxedCatalog(fake)
	ctx := context.Background()
	for _, id := range []string{"lmstudio", "nope"} {
		if err := c.Acquire(ctx, "c1", id); err != nil {
			t.Errorf("Acquire(%s): %v", id, err)
		}
		if err := c.Release(ctx, "c1", id); err != nil {
			t.Errorf("Release(%s): %v", id, err)
		}
	}
	if len(fake.Starts()) != 0 || fake.Stops() != 0 {
		t.Errorf("%d starts, %d stops", len(fake.Starts()), fake.Stops())
	}
}

// The sandbox's refusal is returned as its own code, and a conversation that
// failed to start holds nothing: the next try starts the process.
func TestAFailedStartIsReturnedAsIsAndHoldsNothing(t *testing.T) {
	fake := sandboxtest.New()
	c := sandboxedCatalog(fake)
	ctx := context.Background()

	fake.Fail(errcode.New(errcode.SandboxExecutableMissing))
	err := c.Acquire(ctx, "c1", "local")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SandboxExecutableMissing {
		t.Fatalf("error %v, want the code %s", err, errcode.SandboxExecutableMissing)
	}

	fake.Fail(nil)
	if err := c.Acquire(ctx, "c1", "local"); err != nil {
		t.Fatal(err)
	}
	if got := len(fake.Starts()); got != 2 {
		t.Errorf("%d starts, want the failed one and the retry", got)
	}
	if err := c.Release(ctx, "c1", "local"); err != nil {
		t.Fatal(err)
	}
	if fake.Stops() != 1 {
		t.Errorf("%d stops, want 1", fake.Stops())
	}
}

func TestConversationsAcquiringTogetherStartOneProcess(t *testing.T) {
	fake := sandboxtest.New()
	c := sandboxedCatalog(fake)
	var wg sync.WaitGroup
	for _, id := range []ports.ConversationID{"c1", "c2", "c3", "c4", "c5", "c6"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := c.Acquire(context.Background(), id, "local"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got := len(fake.Starts()); got != 1 {
		t.Errorf("%d starts, want 1", got)
	}
}

func TestCloseStopsTheProcess(t *testing.T) {
	fake := sandboxtest.New()
	c := sandboxedCatalog(fake)
	ctx := context.Background()
	_ = c.Acquire(ctx, "c1", "local")
	_ = c.Acquire(ctx, "c2", "local")
	if err := c.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if fake.Stops() != 1 {
		t.Errorf("%d stops, want 1", fake.Stops())
	}
	if err := c.Close(ctx); err != nil || fake.Stops() != 1 {
		t.Errorf("a second Close: %v, %d stops", err, fake.Stops())
	}
}

// The model is the GGUF file name; it is local, so its cost is zero.
func TestTheSandboxedModelIsNamedAfterItsFileAndIsLocal(t *testing.T) {
	root := t.TempDir()
	program := writeFile(t, filepath.Join(root, "llama-server"), 0o755)
	model := writeFile(t, filepath.Join(root, "qwen3.gguf"), 0o600)
	settings := func() ports.Settings {
		return ports.Settings{Providers: []ports.ProviderConfig{
			{ID: "local", Kind: "sandboxed", ModelPath: model, ExecutablePath: program, Local: true},
		}}
	}
	c := catalog.New(settings, noSecrets{}, catalog.WithSandbox(sandboxtest.New(), scratch, nil))
	var found bool
	for _, m := range c.Available() {
		if m.Provider == "local" {
			found = true
			if m.Model.Model != "qwen3.gguf" || !m.Local || !m.Capabilities.Tools {
				t.Errorf("model %+v", m)
			}
		}
	}
	if !found {
		t.Fatalf("not listed: %+v", c.Available())
	}
	if !cost.IsLocal(sandboxedSettings().Providers[0]) {
		t.Error("the sandboxed provider is priced")
	}
}

// llama is a fake llama-server on a unix socket in a short folder.
type llama struct {
	socket   string
	requests atomic.Int32
	headers  atomic.Value // http.Header of the last request
	status   int
}

func newLlama(t *testing.T, status int) *llama {
	t.Helper()
	dir, err := os.MkdirTemp("", "kl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	l := &llama{socket: filepath.Join(dir, "s.sock"), status: status}
	ln, err := net.Listen("unix", l.socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.requests.Add(1)
		l.headers.Store(r.Header.Clone())
		if l.status != 0 {
			http.Error(w, "unavailable", l.status)
			return
		}
		data, err := os.ReadFile("../sandboxed/testdata/llama_text.sse")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write(data)
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return l
}

func drainEvents(t *testing.T, llm ports.LLM) []ports.Event {
	t.Helper()
	ch, err := llm.Complete(context.Background(), ports.Request{
		Model:    "qwen3.gguf",
		Messages: []ports.Message{{Role: ports.RoleUser, Parts: []ports.Part{ports.TextPart{Text: "hi"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var out []ports.Event
	for e := range ch {
		out = append(out, e)
	}
	return out
}

// The adapter of the catalog dials the socket of the process the catalog
// started; it reads neither a base URL nor an API key (the settings here hold
// both, and the secrets fail on any read).
func TestTheAdapterDialsTheStartedSocketWithoutURLOrKey(t *testing.T) {
	srv := newLlama(t, 0)
	fake := socketSandbox{Sandbox: sandboxtest.New(), socket: srv.socket}
	settings := ports.Settings{Providers: []ports.ProviderConfig{{
		ID: "local", Kind: "sandboxed", ModelPath: modelPath, ExecutablePath: executable, Local: true,
		BaseURL: "http://unreachable.invalid/v1", APIKey: "provider/local",
	}}}
	c := catalog.New(func() ports.Settings { return settings }, noSecrets{}, catalog.WithSandbox(fake, scratch, nil))
	if err := c.Acquire(context.Background(), "c1", "local"); err != nil {
		t.Fatal(err)
	}
	llm, err := c.LLM("local", "qwen3.gguf")
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, e := range drainEvents(t, llm) {
		switch e := e.(type) {
		case ports.TextDelta:
			text.WriteString(e.Text)
		case ports.Failure:
			t.Fatalf("failure: %v", e.Err)
		}
	}
	if text.String() != "Found it." {
		t.Errorf("text %q", text.String())
	}
	if h, _ := srv.headers.Load().(http.Header); h.Get("Authorization") != "" {
		t.Errorf("Authorization %q", h.Get("Authorization"))
	}
	if got := len(fake.Starts()); got != 1 {
		t.Errorf("Complete started a process: %d starts", got)
	}
}

// There is no retry: a refusal of the local server is returned once. The
// process is not a service that comes and goes.
func TestTheSandboxedAdapterIsNotRetried(t *testing.T) {
	srv := newLlama(t, http.StatusServiceUnavailable)
	fake := socketSandbox{Sandbox: sandboxtest.New(), socket: srv.socket}
	c := sandboxedCatalog(fake)
	if err := c.Acquire(context.Background(), "c1", "local"); err != nil {
		t.Fatal(err)
	}
	llm, err := c.LLM("local", "qwen3.gguf")
	if err != nil {
		t.Fatal(err)
	}
	var failed bool
	for _, e := range drainEvents(t, llm) {
		if _, ok := e.(ports.Failure); ok {
			failed = true
		}
	}
	if !failed {
		t.Error("the refusal was not reported")
	}
	if got := srv.requests.Load(); got != 1 {
		t.Errorf("%d requests, want 1", got)
	}
}
