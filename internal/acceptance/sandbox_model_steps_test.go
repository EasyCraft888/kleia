package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/sandboxtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Steps of the sandboxed local model (E20-3): the real catalog, settings
// parser, session manager, agent loop, security core and sandboxed provider,
// against a fake sandbox (sandboxtest, nothing is spawned) and a fake
// llama-server that answers the OpenAI-compatible streaming format on a unix
// socket. Its two answers are recorded in
// internal/modules/providers/sandboxed/testdata/.

const sandboxedTestdata = "../modules/providers/sandboxed/testdata"

// What the recorded answers hold.
const (
	recordedToolName = "notes.search"
	recordedToolArgs = `{"q":"budget"}`
	recordedAnswer   = "Found it."
)

const sandboxModelConv = ports.ConversationID("c-sandboxed")

// socketSandbox is the sandboxtest fake whose runs are reachable at the unix
// socket of the fake llama-server.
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

type sandboxModelWorld struct {
	dir    string
	socket string

	providers []string // YAML of the providers
	handler   *commandtest.Handler
	sandbox   socketSandbox
	lmstudio  *httptest.Server

	// The fake llama-server: its script, and what it received.
	mu       sync.Mutex
	script   []string // recorded answers, in order
	every    string   // answer to every request once the script is spent
	requests []map[string]any
	headers  []http.Header
	server   *http.Server

	store   *sqlite.Store
	manager *session.Manager

	sendErr error
}

var sbm *sandboxModelWorld

func (w *sandboxModelWorld) serve(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
		http.NotFound(rw, r)
		return
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	w.mu.Lock()
	w.requests = append(w.requests, body)
	w.headers = append(w.headers, r.Header.Clone())
	file := w.every
	if len(w.script) > 0 {
		file, w.script = w.script[0], w.script[1:]
	}
	w.mu.Unlock()
	stream, err := os.ReadFile(filepath.Join(sandboxedTestdata, file))
	if err != nil {
		http.Error(rw, "no answer scripted", http.StatusInternalServerError)
		return
	}
	rw.Header().Set("Content-Type", "text/event-stream")
	_, _ = rw.Write(stream)
}

// build starts the fake llama-server, wires the settings, the catalog and the
// session manager, and saves the conversation.
func (w *sandboxModelWorld) build(ctx context.Context, provider, model string) error {
	// A unix socket path is short: the folder is created in the system's
	// temporary folder, not under the test's.
	dir, err := os.MkdirTemp("", "kl")
	if err != nil {
		return err
	}
	w.dir, w.socket = dir, filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", w.socket)
	if err != nil {
		return fmt.Errorf("fake llama-server: %w", err)
	}
	w.server = &http.Server{Handler: http.HandlerFunc(w.serve), ReadHeaderTimeout: providerTimeout}
	go func() { _ = w.server.Serve(ln) }()
	w.sandbox = socketSandbox{Sandbox: sandboxtest.New(), socket: w.socket}

	w.lmstudio = httptest.NewServer(http.NotFoundHandler())
	for i, p := range w.providers {
		w.providers[i] = strings.ReplaceAll(p, "{lmstudio}", w.lmstudio.URL)
	}
	settings, problems := yamlconfig.Parse([]byte("providers:\n" + strings.Join(w.providers, "")))
	if len(problems) > 0 {
		return fmt.Errorf("settings refused: %v", problems)
	}
	cat := catalog.New(func() ports.Settings { return settings }, fakeSecrets{},
		catalog.WithSandbox(w.sandbox, filepath.Join(dir, "scratch"), nil))

	w.store, err = sqlite.Open(ctx, ":memory:")
	if err != nil {
		return err
	}
	now := time.Now()
	if err := w.store.Save(ctx, ports.Conversation{ID: sandboxModelConv, Provider: provider, Model: model, CreatedAt: now, UpdatedAt: now}); err != nil {
		return err
	}
	core, err := command.NewCore(command.Deps{
		Policy:   mustPolicy(commandtest.Rules("*", "auto")),
		Approver: &commandtest.Approver{Log: &commandtest.Log{}},
		Journal:  &commandtest.Journal{Log: &commandtest.Log{}},
	})
	if err != nil {
		return err
	}
	cmd, err := core.Wrap(w.handler)
	if err != nil {
		return err
	}
	tools := registry.New()
	if err := tools.Register(cmd); err != nil {
		return err
	}
	w.manager, err = session.New(session.Deps{Store: w.store, Models: cat, Tools: tools})
	return err
}

func (w *sandboxModelWorld) send(ctx context.Context, text string) (<-chan error, error) {
	return w.manager.Start(ctx, sandboxModelConv, text)
}

func (w *sandboxModelWorld) sendAndWait(ctx context.Context, text string) error {
	done, err := w.send(ctx, text)
	if err != nil {
		return fmt.Errorf("the message was refused: %w", err)
	}
	select {
	case err := <-done:
		return err
	case <-time.After(providerTimeout):
		return errors.New("the request did not finish")
	}
}

func (w *sandboxModelWorld) received() []map[string]any {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]map[string]any(nil), w.requests...)
}

func initSandboxModel(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		sbm = &sandboxModelWorld{handler: commandtest.NewHandler(recordedToolName)}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if sbm.manager != nil {
			sbm.manager.Cancel(sandboxModelConv)
		}
		if sbm.server != nil {
			_ = sbm.server.Close()
		}
		if sbm.lmstudio != nil {
			sbm.lmstudio.Close()
		}
		if sbm.store != nil {
			_ = sbm.store.Close()
		}
		if sbm.dir != "" {
			_ = os.RemoveAll(sbm.dir)
		}
		return ctx, nil
	})

	sc.Step(`^a sandboxed provider "([^"]+)" with the model file "([^"]+)" and the executable "([^"]+)"$`,
		func(id, model, exe string) {
			sbm.providers = append(sbm.providers, fmt.Sprintf(
				"  - id: %s\n    kind: sandboxed\n    model_path: %s\n    executable_path: %s\n", id, model, exe))
		})
	sc.Step(`^a provider "([^"]+)" of kind "openai" offering the model "([^"]+)"$`, func(id, model string) {
		sbm.providers = append(sbm.providers, fmt.Sprintf(
			"  - id: %s\n    kind: openai\n    base_url: {lmstudio}/v1\n    models: [%s]\n", id, model))
	})
	sc.Step(`^the host tool "([^"]+)" answering "([^"]*)"$`, func(name, text string) error {
		if name != recordedToolName {
			return fmt.Errorf("the recorded answers ask for %s, not %s", recordedToolName, name)
		}
		sbm.handler.Text = text
		return nil
	})
	sc.Step(`^a conversation on the model "([^"]+)" of the provider "([^"]+)"$`, func(ctx context.Context, model, provider string) error {
		return sbm.build(ctx, provider, model)
	})

	sc.Step(`^the sandboxed model asks for the tool "([^"]+)" with the arguments (.+), then answers "([^"]*)"$`,
		func(name, args, answer string) error {
			if name != recordedToolName || args != recordedToolArgs || answer != recordedAnswer {
				return fmt.Errorf("the recorded answers are %s %s then %q", recordedToolName, recordedToolArgs, recordedAnswer)
			}
			sbm.mu.Lock()
			defer sbm.mu.Unlock()
			sbm.script = []string{"llama_tool.sse", "llama_text.sse"}
			return nil
		})
	sc.Step(`^the sandboxed model answers "([^"]*)" to every message$`, func(answer string) error {
		if answer != recordedAnswer {
			return fmt.Errorf("the recorded answer is %q", recordedAnswer)
		}
		sbm.mu.Lock()
		defer sbm.mu.Unlock()
		sbm.every = "llama_text.sse"
		return nil
	})
	sc.Step(`^the sandbox refuses to start with the error code "([^"]+)"$`, func(code string) {
		sbm.sandbox.Fail(errcode.New(errcode.Code(code)))
	})

	sc.Step(`^the user sends "([^"]*)" and waits for the answer$`, func(ctx context.Context, text string) error {
		return sbm.sendAndWait(ctx, text)
	})
	sc.Step(`^the user sent "([^"]*)" and waited for the answer$`, func(ctx context.Context, text string) error {
		return sbm.sendAndWait(ctx, text)
	})
	sc.Step(`^the user tries to send "([^"]*)"$`, func(ctx context.Context, text string) {
		_, sbm.sendErr = sbm.send(ctx, text)
	})
	sc.Step(`^the user switches the conversation to the model "([^"]+)" of the provider "([^"]+)"$`,
		func(ctx context.Context, model, provider string) error {
			return sbm.manager.SetModel(ctx, sandboxModelConv, session.Model{Provider: provider, Model: model})
		})

	sc.Step(`^the host ran the tool "([^"]+)" with the arguments (.+)$`, func(name, args string) error {
		calls := sbm.handler.Calls()
		if name != recordedToolName || len(calls) != 1 || string(calls[0]) != args {
			return fmt.Errorf("the host ran %s %v, want one call with %s", name, calls, args)
		}
		return nil
	})
	sc.Step(`^the model's last request carries the tool result "([^"]*)"$`, func(text string) error {
		reqs := sbm.received()
		if len(reqs) < 2 {
			return fmt.Errorf("the model received %d requests, want a second one with the result", len(reqs))
		}
		msgs, _ := reqs[len(reqs)-1]["messages"].([]any)
		for _, m := range msgs {
			if msg, _ := m.(map[string]any); msg["role"] == "tool" && msg["content"] == text {
				return nil
			}
		}
		return fmt.Errorf("no tool message %q in %v", text, msgs)
	})
	sc.Step(`^the conversation ends with the answer "([^"]*)"$`, func(ctx context.Context, text string) error {
		conv, err := sbm.store.Load(ctx, sandboxModelConv)
		if err != nil || len(conv.Messages) == 0 {
			return fmt.Errorf("conversation: %v, %w", conv.Messages, err)
		}
		last := conv.Messages[len(conv.Messages)-1]
		var got strings.Builder
		for _, p := range last.Parts {
			if t, ok := p.(ports.TextPart); ok {
				got.WriteString(t.Text)
			}
		}
		if last.Role != ports.RoleAssistant || got.String() != text {
			return fmt.Errorf("last message %s %q, want the answer %q", last.Role, got.String(), text)
		}
		return nil
	})
	sc.Step(`^the model answered (\d+) requests$`, func(n int) error {
		if got := len(sbm.received()); got != n {
			return fmt.Errorf("the model received %d requests, want %d", got, n)
		}
		return nil
	})
	sc.Step(`^no request reached the model$`, func() error {
		if got := len(sbm.received()); got != 0 {
			return fmt.Errorf("the model received %d requests", got)
		}
		return nil
	})
	sc.Step(`^the sandbox recorded (\d+) starts?$`, func(n int) error {
		if got := len(sbm.sandbox.Starts()); got != n {
			return fmt.Errorf("the sandbox recorded %d starts, want %d", got, n)
		}
		return nil
	})
	sc.Step(`^the sandbox recorded (\d+) stops?$`, func(n int) error {
		if got := sbm.sandbox.Stops(); got != n {
			return fmt.Errorf("the sandbox recorded %d stops, want %d", got, n)
		}
		return nil
	})
	sc.Step(`^the recorded start runs the executable "([^"]+)" with the model "([^"]+)"$`, func(exe, model string) error {
		starts := sbm.sandbox.Starts()
		if len(starts) == 0 {
			return errors.New("no start recorded")
		}
		if starts[0].Executable != exe || starts[0].ModelPath != model {
			return fmt.Errorf("started %+v", starts[0])
		}
		return nil
	})
	sc.Step(`^the send is refused with the error code "([^"]+)"$`, func(code string) error {
		c, ok := errcode.As(sbm.sendErr)
		if !ok || string(c.Code) != code {
			return fmt.Errorf("the send gave %w, want the code %s", sbm.sendErr, code)
		}
		return nil
	})
	sc.Step(`^the sandboxed conversation holds no message$`, func(ctx context.Context) error {
		conv, err := sbm.store.Load(ctx, sandboxModelConv)
		if err != nil {
			return err
		}
		if len(conv.Messages) != 0 {
			return fmt.Errorf("the conversation holds %d messages", len(conv.Messages))
		}
		return nil
	})
}
