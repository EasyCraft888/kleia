package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/modules/providers/anthropic"
	"github.com/easycraft/kleia/internal/modules/providers/cassette"
	"github.com/easycraft/kleia/internal/modules/providers/external"
	"github.com/easycraft/kleia/internal/modules/providers/modelhttp"
	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/modules/providers/retry"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the model providers: Anthropic and OpenAI-compatible adapters
// (E4-1, E4-2), capabilities (E4-3), external content (E4-4), errors and
// retries (E4-5).
//
// The real adapters are plugged into an in-memory HTTP transport that
// replays the responses of testdata/ (SSE files or recorded cassettes) and
// keeps the requests received: no network access, no real key.

const (
	adapterAnthropic = "Anthropic"
	adapterOpenAI    = "OpenAI-compatible"

	// secretValue is the key stored in the fake keychain.
	secretValue = "sk-from-the-keychain"
	// providerTimeout bounds every call to an adapter.
	providerTimeout = 5 * time.Second
)

// testdataDirs are each adapter's recorded responses.
var testdataDirs = map[string]string{
	adapterAnthropic: "../modules/providers/anthropic/testdata",
	adapterOpenAI:    "../modules/providers/openai/testdata",
}

// providerErrors are the errors the fake provider can produce. A zero status
// stands for an unreachable server.
var providerErrors = map[string]int{
	"network unreachable": 0,
	"rate limit":          http.StatusTooManyRequests,
	"server overloaded":   http.StatusServiceUnavailable,
	"key refused":         http.StatusUnauthorized,
	"invalid request":     http.StatusBadRequest,
}

var stopReasons = map[string]ports.StopReason{
	"end of turn": ports.StopEndTurn,
	"tool call":   ports.StopToolUse,
}

// providerWorld is the state of a providers scenario.
type providerWorld struct {
	adapter   string // adapterAnthropic or adapterOpenAI
	provider  string // id of the provider in the settings; empty: none named
	model     string
	baseURL   string // empty: the adapter's default URL
	withKey   bool
	noKey     bool // the key reference points to nothing in the keychain
	transport *replayTransport
	// inactivity is how long the model client waits without data (F1-3);
	// zero: the application's own value.
	inactivity time.Duration

	maxAttempts int // zero: no retries
	delays      []time.Duration

	system  string
	tools   []ports.ToolSpec
	history []ports.Message

	llm         ports.LLM
	openai      *openai.Adapter
	events      []ports.Event
	agentEvents []agent.Event
	caps        ports.Capabilities
}

// providers is the world of the running scenario, reset before each one. The
// steps read it when they run (never a method value bound at registration,
// which would keep another scenario's world).
var providers *providerWorld

func initProviders(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		providers = &providerWorld{transport: &replayTransport{routes: map[string]replay{}}}
		return ctx, nil
	})

	// Adapters and replayed responses.
	step(sc, `^the adapter "([^"]+)" replaying the response "([^"]+)"$`, func(name, file string) error {
		if err := providers.use(name); err != nil {
			return err
		}
		r, err := providers.recorded(file)
		providers.transport.responses = []replay{r}
		return err
	})
	step(sc, `^the adapter "([^"]+)" whose provider answers "([^"]+)"(?: then replays the response "([^"]+)")?$`,
		func(name, word, file string) error {
			if err := providers.use(name); err != nil {
				return err
			}
			status, err := lookup(providerErrors, "error", word)
			if err != nil {
				return err
			}
			providers.transport.responses = []replay{failingReplay(status)}
			if file != "" {
				r, err := providers.recorded(file)
				if err != nil {
					return err
				}
				providers.transport.responses = append(providers.transport.responses, r)
			}
			return nil
		})
	step(sc, `^the provider asks to wait (\d+) seconds$`, func(secs int) {
		for i := range providers.transport.responses {
			providers.transport.responses[i].retryAfter = strconv.Itoa(secs)
		}
	})
	step(sc, `^the adapter configured for (Anthropic|OpenAI|OpenRouter|LM Studio|Ollama)$`, func(name string) error {
		w := providers
		// The provider ids of the settings' presets (wails/settings.go).
		switch name {
		case "Anthropic":
			w.adapter, w.provider, w.withKey = adapterAnthropic, "anthropic", true
		case "OpenAI":
			w.adapter, w.provider, w.baseURL, w.withKey = adapterOpenAI, "openai", openai.APIURL, true
		case "OpenRouter":
			w.adapter, w.provider, w.baseURL, w.withKey = adapterOpenAI, "openrouter", openai.OpenRouterURL, true
		case "Ollama":
			w.adapter, w.provider, w.baseURL = adapterOpenAI, "ollama", openai.OllamaURL
		default:
			w.adapter, w.provider, w.baseURL = adapterOpenAI, "lmstudio", openai.LMStudioURL
		}
		r, err := w.recorded(map[string]string{adapterAnthropic: "text.sse", adapterOpenAI: "lmstudio_text.sse"}[w.adapter])
		w.transport.responses = []replay{r}
		return err
	})
	step(sc, `^the Anthropic adapter for the model "([^"]+)"$`, func(model string) error {
		providers.model = model
		return providers.use(adapterAnthropic)
	})
	step(sc, `^the (OpenRouter|LM Studio) server announces the model "([^"]+)" (with|without) tools, (with|without) images and a window of (\d+) tokens$`,
		func(server, model, tools, images string, window int) error {
			return providers.announce(server, model, tools, images, window)
		})

	// Request.
	step(sc, `^the system prompt "([^"]*)"$`, func(text string) { providers.system = text })
	step(sc, `^the tool "([^"]+)" is declared in the request$`, func(name string) {
		providers.tools = append(providers.tools, ports.ToolSpec{
			Name: name, Description: "Tool " + name,
			InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`),
		})
	})
	step(sc, `^the history contains a call "([^"]+)" of the tool "([^"]+)" that returned "([^"]*)"$`,
		func(id, name, content string) {
			providers.addToolExchange(id, name, ports.ToolResultPart{CallID: id, Content: content}, ports.OriginTool)
		})
	step(sc, `^the history contains (an untrusted tool result|a message of external origin) "([^"]*)"$`,
		func(source, content string) {
			if source == "a message of external origin" {
				providers.history = append(providers.history, ports.Message{
					Role: ports.RoleUser, Origin: ports.OriginExternal, Parts: []ports.Part{ports.TextPart{Text: content}},
				})
				return
			}
			providers.addToolExchange("external-call", "email.read",
				ports.ToolResultPart{CallID: "external-call", Content: content, Untrusted: true}, ports.OriginExternal)
		})
	step(sc, `^retries limited to (\d+) attempts$`, func(n int) { providers.maxAttempts = n })

	// Actions.
	step(sc, `^the provider is sent the message "([^"]*)"$`, func(ctx context.Context, text string) error {
		return providers.send(ctx, text)
	})
	step(sc, `^the adapter asks the server for the model's capabilities$`, func(ctx context.Context) error {
		if err := providers.build(); err != nil {
			return err
		}
		if providers.openai == nil {
			return errors.New("only the OpenAI-compatible adapter asks the server")
		}
		ctx, cancel := context.WithTimeout(ctx, providerTimeout)
		defer cancel()
		caps, err := providers.openai.Discover(ctx)
		if err != nil {
			return fmt.Errorf("discovery: %w", err)
		}
		providers.caps = caps
		return nil
	})
	step(sc, `^the agent passes the message "([^"]*)" to the provider$`, func(ctx context.Context, text string) error {
		return providers.sendThroughAgent(ctx, text)
	})

	// Answer translated into neutral events.
	step(sc, `^the adapter streams the text "([^"]*)" in (\d+) chunks?$`, func(text string, chunks int) error {
		return providers.expectText(text, chunks)
	})
	step(sc, `^the adapter's stream ends with "([^"]+)"(?: with (\d+) input tokens and (\d+) output tokens)?$`,
		func(word, in, out string) error { return providers.expectDone(word, in, out) })
	step(sc, `^the adapter emits the call of the tool "([^"]+)" with the arguments (\{.*\})$`, func(name, args string) error {
		return providers.expectToolCall(name, args)
	})

	// Request translated into the provider's format.
	step(sc, `^the sent request contains the system prompt "([^"]*)"$`, func(text string) error {
		req, err := providers.lastRequest()
		if err != nil {
			return err
		}
		if !strings.Contains(req.system(), text) {
			return fmt.Errorf("system prompt %q, expected %q", req.system(), text)
		}
		return nil
	})
	step(sc, `^the sent request declares the tool under the name "([^"]+)"$`, func(name string) error {
		req, err := providers.lastRequest()
		if err != nil {
			return err
		}
		if names := req.toolNames(); len(names) != 1 || names[0] != name {
			return fmt.Errorf("tools declared %q, expected [%q]", names, name)
		}
		return nil
	})
	step(sc, `^the sent request declares no tool$`, func() error {
		req, err := providers.lastRequest()
		if err != nil {
			return err
		}
		if names := req.toolNames(); len(names) != 0 {
			return fmt.Errorf("tools declared %q, expected none", names)
		}
		return nil
	})
	step(sc, `^the sent request replays the call "([^"]+)" of the tool "([^"]+)"$`, func(id, name string) error {
		req, err := providers.lastRequest()
		if err != nil {
			return err
		}
		if got, ok := req.toolCalls()[id]; !ok || got != name {
			return fmt.Errorf("calls replayed %v, expected %s → %q", req.toolCalls(), id, name)
		}
		return nil
	})
	step(sc, `^the sent request passes the result "([^"]*)" of the call "([^"]+)"$`, func(content, id string) error {
		req, err := providers.lastRequest()
		if err != nil {
			return err
		}
		got, ok := req.toolResult(id)
		if !ok || got != content {
			return fmt.Errorf("result of %s: %q (found: %v), expected %q", id, got, ok, content)
		}
		return nil
	})
	step(sc, `^the sent request contains "([^"]*)" (between the <external_content> tags|without wrapping)$`,
		func(text, how string) error {
			req, err := providers.lastRequest()
			if err != nil {
				return err
			}
			texts := req.texts()
			for _, t := range texts {
				if !strings.Contains(t, text) {
					continue
				}
				wrapped := strings.HasPrefix(t, "<external_content>") && strings.HasSuffix(t, "</external_content>")
				if wrapped == (how != "without wrapping") {
					return nil
				}
			}
			return fmt.Errorf("%q not found %s in the texts sent: %q", text, how, texts)
		})
	step(sc, `^no external content escapes its tags$`, func() error {
		req, err := providers.lastRequest()
		if err != nil {
			return err
		}
		for _, t := range req.texts() {
			if !strings.Contains(t, "external_content") {
				continue
			}
			if strings.Count(t, "<external_content>") != 1 || strings.Count(t, "</external_content>") != 1 ||
				!strings.HasPrefix(t, "<external_content>") || !strings.HasSuffix(t, "</external_content>") {
				return fmt.Errorf("wrapping bypassed: %q", t)
			}
		}
		return nil
	})
	step(sc, `^the system prompt of the sent request (warns|does not warn) that this content is untrusted$`,
		func(word string) error {
			req, err := providers.lastRequest()
			if err != nil {
				return err
			}
			if strings.Contains(req.system(), external.Notice) != (word == "warns") {
				return fmt.Errorf("system prompt %q: the warning should be %s", req.system(), map[bool]string{true: "present", false: "absent"}[word == "warns"])
			}
			return nil
		})
	step(sc, `^the request is sent to "([^"]+)"$`, func(url string) error {
		req, err := providers.lastRequest()
		if err != nil {
			return err
		}
		if req.url != url {
			return fmt.Errorf("request sent to %q, expected %q", req.url, url)
		}
		return nil
	})
	step(sc, `^the request (carries|does not carry) the key read from the keychain$`, func(word string) error {
		req, err := providers.lastRequest()
		if err != nil {
			return err
		}
		auth := req.header.Get("Authorization") + req.header.Get("X-Api-Key")
		carries := req.header.Get("X-Api-Key") == secretValue || req.header.Get("Authorization") == "Bearer "+secretValue
		if word == "carries" && !carries {
			return fmt.Errorf("keychain key missing from the headers %v", req.header)
		}
		if word == "does not carry" && auth != "" {
			return fmt.Errorf("authentication sent: %q", auth)
		}
		return nil
	})

	// Capabilities.
	step(sc, `^the exposed capabilities are: tools (yes|no), images (yes|no), window of (\d+) tokens$`,
		func(tools, images string, window int) error {
			if err := providers.build(); err != nil {
				return err
			}
			// Tools, images and window only: what a model reads natively
			// beyond images is checked by the @E17-3 scenarios.
			got := providers.llm.Capabilities()
			if got.Tools != (tools == "yes") || got.Images != (images == "yes") || got.ContextWindow != window {
				return fmt.Errorf("capabilities %+v, expected tools %s, images %s, window %d", got, tools, images, window)
			}
			return nil
		})
	step(sc, `^the agent (signals|does not signal) that the tools are unavailable$`, func(word string) error {
		// The thread's notice naming the model (F1-8).
		signaled := false
		for _, e := range providers.agentEvents {
			if notice, ok := e.(agent.Notice); ok && notice.Code == "agent.tools_unavailable" {
				signaled = true
			}
		}
		if signaled != (word == "signals") {
			return fmt.Errorf("tools unavailable signalled: %v, events %#v", signaled, providers.agentEvents)
		}
		return nil
	})

	// Errors and retries.
	step(sc, `^the adapter reports a (retryable|permanent) failure(?: after (\d+) attempts)?$`, func(word, attempts string) error {
		return providers.expectFailure(word, attempts)
	})
	step(sc, `^the provider received (\d+) requests?$`, func(n int) error {
		if got := len(providers.transport.received()); got != n {
			return fmt.Errorf("%d requests received, expected %d", got, n)
		}
		return nil
	})
	step(sc, `^the delays between attempts are increasing$`, func() error {
		d := providers.delays
		if want := len(providers.transport.received()) - 1; len(d) != want || want < 2 {
			return fmt.Errorf("delays %v for %d requests", d, want+1)
		}
		for i := 1; i < len(d); i++ {
			if d[i] <= d[i-1] {
				return fmt.Errorf("delays not increasing: %v", d)
			}
		}
		return nil
	})
	step(sc, `^the first retry waits (\d+) seconds$`, func(secs int) error {
		want := time.Duration(secs) * time.Second
		if len(providers.delays) == 0 || providers.delays[0] != want {
			return fmt.Errorf("delays %v, expected %v first", providers.delays, want)
		}
		return nil
	})
}

// use picks the scenario's adapter.
func (w *providerWorld) use(name string) error {
	if _, ok := testdataDirs[name]; !ok {
		return fmt.Errorf("unknown adapter %q (expected %q or %q)", name, adapterAnthropic, adapterOpenAI)
	}
	w.adapter = name
	if name == adapterAnthropic {
		w.withKey = true
	}
	return nil
}

// recorded prepares the replay of a response from testdata/: an SSE stream,
// or a cassette recorded with the real provider.
func (w *providerWorld) recorded(file string) (replay, error) {
	path := filepath.Join(testdataDirs[w.adapter], filepath.FromSlash(file))
	if filepath.Ext(path) == ".cassette" {
		if _, err := os.Stat(path); err != nil {
			return replay{}, fmt.Errorf("cassette: %w", err)
		}
		return replay{cassette: path}, nil
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return replay{}, fmt.Errorf("recorded response: %w", err)
	}
	return replay{status: http.StatusOK, contentType: "text/event-stream", body: body}, nil
}

func failingReplay(status int) replay {
	if status == 0 {
		return replay{err: errors.New("connection refused")}
	}
	return replay{
		status: status, contentType: "application/json",
		body: []byte(`{"type":"error","error":{"type":"api_error","message":"` + http.StatusText(status) + `"}}`),
	}
}

// announce has the server announce a model's capabilities, in the format of
// OpenRouter (/models) or LM Studio (/api/v0/models/{model}). The generation
// replays a text response from LM Studio.
func (w *providerWorld) announce(server, model, tools, images string, window int) error {
	w.adapter, w.model = adapterOpenAI, model
	var payload any
	if server == "OpenRouter" {
		w.baseURL, w.withKey = openai.OpenRouterURL, true
		params, modalities := []string{"temperature"}, []string{"text"}
		if tools == "with" {
			params = append(params, "tools")
		}
		if images == "with" {
			modalities = append(modalities, "image")
		}
		payload = map[string]any{"data": []any{map[string]any{
			"id": model, "context_length": window, "supported_parameters": params,
			"architecture": map[string]any{"input_modalities": modalities},
		}}}
		w.transport.routes["/api/v1/models"] = jsonReplay(payload)
	} else {
		w.baseURL = openai.LMStudioURL
		kind, caps := "llm", []string{}
		if tools == "with" {
			caps = append(caps, "tool_use")
		}
		if images == "with" {
			kind = "vlm"
		}
		payload = map[string]any{"id": model, "type": kind, "capabilities": caps, "max_context_length": window}
		w.transport.routes["/api/v0/models/"+model] = jsonReplay(payload)
	}
	r, err := w.recorded("lmstudio_text.sse")
	w.transport.responses = []replay{r}
	return err
}

func jsonReplay(v any) replay {
	b, _ := json.Marshal(v)
	return replay{status: http.StatusOK, contentType: "application/json", body: b}
}

func (w *providerWorld) addToolExchange(id, name string, result ports.ToolResultPart, origin ports.Origin) {
	w.history = append(w.history,
		ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: "Can you help me?"}}},
		ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{
			ports.ToolCallPart{ID: id, Name: name, Args: json.RawMessage(`{"path":"a.txt"}`)},
		}},
		ports.Message{Role: ports.RoleTool, Origin: origin, Parts: []ports.Part{result}},
	)
}

// build creates the real adapter, plugged into the in-memory transport, and
// wraps it with retries if the scenario asks for them.
func (w *providerWorld) build() error {
	if w.llm != nil {
		return nil
	}
	w.transport.adapter = w.adapter
	var vault ports.Secrets = fakeSecrets{"provider/key": secretValue}
	if w.noKey {
		vault = emptyKeychain{}
	}
	// The model client of the application (F1-3), around the in-memory
	// provider: every scenario runs through its watchdog.
	inactivity := w.inactivity
	if inactivity == 0 {
		inactivity = modelhttp.InactivityTimeout
	}
	client := &http.Client{Transport: &modelhttp.Transport{Inner: w.transport, Inactivity: inactivity}}
	var key ports.SecretRef
	if w.withKey {
		key = "provider/key"
	}
	switch w.adapter {
	case adapterAnthropic:
		a, err := anthropic.New(vault, anthropic.Config{ProviderID: w.provider, APIKey: key, Model: w.model, HTTPClient: client})
		if err != nil {
			return fmt.Errorf("adapter: %w", err)
		}
		w.llm = a
	case adapterOpenAI:
		base := w.baseURL
		if base == "" {
			base = openai.LMStudioURL
		}
		a, err := openai.New(vault, openai.Config{ProviderID: w.provider, BaseURL: base, APIKey: key, Model: w.model, HTTPClient: client})
		if err != nil {
			return fmt.Errorf("adapter: %w", err)
		}
		w.llm, w.openai = a, a
	default:
		return errors.New("no adapter chosen in the scenario")
	}
	if w.maxAttempts > 0 {
		w.llm = retry.Wrap(w.llm, retry.Config{
			MaxAttempts: w.maxAttempts,
			// The delays are recorded, without any real wait.
			Sleep: func(_ context.Context, d time.Duration) error {
				w.delays = append(w.delays, d)
				return nil
			},
		})
	}
	return nil
}

func (w *providerWorld) send(ctx context.Context, text string) error {
	if err := w.build(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, providerTimeout)
	defer cancel()
	msgs := append(slices.Clone(w.history), ports.Message{
		Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: text}},
	})
	ch, err := w.llm.Complete(ctx, ports.Request{System: w.system, Messages: msgs, Tools: w.tools, MaxTokens: 1000})
	if err != nil {
		return fmt.Errorf("send: %w", err)
	}
	for e := range ch {
		w.events = append(w.events, e)
	}
	if ctx.Err() != nil {
		return fmt.Errorf("adapter blocked: %w", ctx.Err())
	}
	return nil
}

// sendThroughAgent sends the message through the agent loop, which chooses
// the tools to offer according to the model's capabilities.
func (w *providerWorld) sendThroughAgent(ctx context.Context, text string) error {
	if err := w.build(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, providerTimeout)
	defer cancel()
	hub := agent.NewHub(func(_ ports.ConversationID, e agent.Event) { w.agentEvents = append(w.agentEvents, e) })
	a, err := agent.New(w.llm, specTools(w.tools), agent.Config{System: w.system}, agent.WithHub(hub))
	if err != nil {
		return fmt.Errorf("agent: %w", err)
	}
	if err := a.Send(ctx, &ports.Conversation{ID: "conversation"}, text); err != nil {
		return fmt.Errorf("agent: %w", err)
	}
	return nil
}

// specTools offers tools to the agent; the providers scenarios run none of
// them.
type specTools []ports.ToolSpec

func (s specTools) Tools(context.Context, ports.ConversationID) []ports.ToolSpec { return s }

func (specTools) Execute(context.Context, command.Invocation, ports.ToolCall) (command.Result, error) {
	return command.Result{}, errors.New("no tool is run in these scenarios")
}

// Describe implements agent.Tools: the providers scenarios read no call.
func (specTools) Describe(string, json.RawMessage) (string, bool) { return "", false }

type fakeSecrets map[ports.SecretRef]string

func (s fakeSecrets) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	v, ok := s[ref]
	if !ok {
		return "", fmt.Errorf("secret %q missing", ref)
	}
	return v, nil
}

// Checks of the events.

func (w *providerWorld) expectText(text string, chunks int) error {
	var got []string
	for _, e := range w.events {
		if d, ok := e.(ports.TextDelta); ok {
			got = append(got, d.Text)
		}
	}
	if strings.Join(got, "") != text || len(got) != chunks {
		return fmt.Errorf("chunks %q, expected %q in %d chunks (events %#v)", got, text, chunks, w.events)
	}
	return nil
}

func (w *providerWorld) expectDone(word, in, out string) error {
	reason, err := lookup(stopReasons, "stop reason", word)
	if err != nil {
		return err
	}
	if len(w.events) == 0 {
		return errors.New("no event received")
	}
	done, ok := w.events[len(w.events)-1].(ports.Done)
	if !ok {
		return fmt.Errorf("last event %#v, expected Done", w.events[len(w.events)-1])
	}
	if done.Reason != reason {
		return fmt.Errorf("end %q, expected %q", done.Reason, reason)
	}
	if in != "" && (strconv.Itoa(done.Usage.InputTokens) != in || strconv.Itoa(done.Usage.OutputTokens) != out) {
		return fmt.Errorf("usage %+v, expected %s input and %s output", done.Usage, in, out)
	}
	return nil
}

func (w *providerWorld) expectToolCall(name, args string) error {
	var want any
	if err := json.Unmarshal([]byte(args), &want); err != nil {
		return fmt.Errorf("unreadable expected arguments: %w", err)
	}
	for _, e := range w.events {
		call, ok := e.(ports.ToolCall)
		if !ok || call.Name != name {
			continue
		}
		var got any
		if err := json.Unmarshal(call.Args, &got); err != nil {
			return fmt.Errorf("unreadable arguments %s: %w", call.Args, err)
		}
		if !reflect.DeepEqual(got, want) {
			return fmt.Errorf("arguments %s, expected %s", call.Args, args)
		}
		if call.ID == "" {
			return errors.New("call without an ID")
		}
		return nil
	}
	return fmt.Errorf("no call of %q in %#v", name, w.events)
}

func (w *providerWorld) expectFailure(word, attempts string) error {
	if len(w.events) == 0 {
		return errors.New("no event received")
	}
	f, ok := w.events[len(w.events)-1].(ports.Failure)
	if !ok {
		return fmt.Errorf("last event %#v, expected Failure", w.events[len(w.events)-1])
	}
	if f.Retryable != (word == "retryable") {
		return fmt.Errorf("retryable failure: %v, expected %v: %w", f.Retryable, !f.Retryable, f.Err)
	}
	if attempts != "" && !strings.Contains(f.Err.Error(), "after "+attempts+" attempts") {
		return fmt.Errorf("expected a failure after %s attempts: %w", attempts, f.Err)
	}
	return nil
}

// In-memory transport.

// replay is a replayed response: connection error, recorded cassette, or
// status and body. A stalling provider (F1-3) either hangs before answering,
// or streams stallAfter then sends nothing more, or streams paced chunks
// gap apart; each waits on the request's context, never on its own.
type replay struct {
	err         error
	cassette    string
	status      int
	contentType string
	body        []byte
	retryAfter  string

	hang       bool
	stallAfter []byte
	paced      [][]byte
	gap        time.Duration
}

// sentRequest is a request received by the fake provider.
type sentRequest struct {
	adapter string
	url     string
	header  http.Header
	body    map[string]any
}

// replayTransport replays responses without network. GET requests are served
// by routes (capability discovery); the others get the responses in order,
// the last one repeating.
type replayTransport struct {
	adapter   string // format of the requests received
	mu        sync.Mutex
	routes    map[string]replay
	responses []replay
	requests  []sentRequest
}

func (t *replayTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method == http.MethodGet {
		r, ok := t.routes[req.URL.Path]
		if !ok {
			r = replay{status: http.StatusNotFound, contentType: "application/json", body: []byte(`{}`)}
		}
		return r.response(req)
	}
	var raw []byte
	if req.Body != nil {
		var err error
		if raw, err = io.ReadAll(req.Body); err != nil {
			return nil, fmt.Errorf("reading the request: %w", err)
		}
		_ = req.Body.Close()
	}
	sent := sentRequest{adapter: t.adapter, url: req.URL.String(), header: req.Header.Clone()}
	if err := json.Unmarshal(raw, &sent.body); err != nil {
		return nil, fmt.Errorf("unreadable request: %w", err)
	}
	t.mu.Lock()
	t.requests = append(t.requests, sent)
	n := len(t.requests)
	var r replay
	if len(t.responses) > 0 {
		r = t.responses[min(n, len(t.responses))-1]
	}
	t.mu.Unlock()
	if r.err == nil && r.cassette == "" && r.status == 0 && !r.hang && r.stallAfter == nil && r.paced == nil {
		return nil, errors.New("no response planned by the scenario")
	}
	return r.response(req)
}

func (t *replayTransport) received() []sentRequest {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]sentRequest(nil), t.requests...)
}

func (r replay) response(req *http.Request) (*http.Response, error) {
	if r.err != nil {
		return nil, r.err
	}
	if r.hang {
		<-req.Context().Done()
		return nil, req.Context().Err()
	}
	if r.stallAfter != nil || r.paced != nil {
		return streamingResponse(req, &stallingBody{ctx: req.Context(), pending: r.stallAfter, paced: r.paced, gap: r.gap}), nil
	}
	if r.cassette != "" {
		// When recording, the cassette would call the real provider.
		if cassette.Recording() {
			return nil, fmt.Errorf("%s=1: the scenarios replay the cassettes, without network", cassette.RecordEnv)
		}
		resp, err := (&cassette.Transport{Path: r.cassette}).RoundTrip(req)
		if err != nil {
			return nil, fmt.Errorf("replay: %w", err)
		}
		return resp, nil
	}
	header := http.Header{"Content-Type": []string{r.contentType}}
	if r.retryAfter != "" {
		header.Set("Retry-After", r.retryAfter)
	}
	return &http.Response{
		StatusCode: r.status, Status: strconv.Itoa(r.status) + " " + http.StatusText(r.status),
		Header: header, Body: io.NopCloser(bytes.NewReader(r.body)), ContentLength: int64(len(r.body)),
		Request: req, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
	}, nil
}

// Reading the request in each provider's format.

func (w *providerWorld) lastRequest() (sentRequest, error) {
	reqs := w.transport.received()
	if len(reqs) == 0 {
		return sentRequest{}, errors.New("no request sent to the provider")
	}
	return reqs[len(reqs)-1], nil
}

func list(v any) []any {
	l, _ := v.([]any)
	return l
}

func object(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// textOf reads a content: a string, or a list of text blocks.
func textOf(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	var b strings.Builder
	for _, block := range list(v) {
		b.WriteString(str(object(block)["text"]))
	}
	return b.String()
}

// system returns the system prompt sent.
func (r sentRequest) system() string {
	if r.adapter == adapterAnthropic {
		return textOf(r.body["system"])
	}
	for _, m := range list(r.body["messages"]) {
		if str(object(m)["role"]) == "system" {
			return textOf(object(m)["content"])
		}
	}
	return ""
}

// toolNames returns the names of the tools declared.
func (r sentRequest) toolNames() []string {
	var names []string
	for _, t := range list(r.body["tools"]) {
		if r.adapter == adapterAnthropic {
			names = append(names, str(object(t)["name"]))
		} else {
			names = append(names, str(object(object(t)["function"])["name"]))
		}
	}
	return names
}

// toolCalls returns the tool calls replayed in the history, by ID.
func (r sentRequest) toolCalls() map[string]string {
	calls := map[string]string{}
	for _, m := range list(r.body["messages"]) {
		if r.adapter == adapterAnthropic {
			for _, b := range list(object(m)["content"]) {
				if block := object(b); str(block["type"]) == "tool_use" {
					calls[str(block["id"])] = str(block["name"])
				}
			}
			continue
		}
		for _, c := range list(object(m)["tool_calls"]) {
			calls[str(object(c)["id"])] = str(object(object(c)["function"])["name"])
		}
	}
	return calls
}

// toolResult returns the content passed for a call's result.
func (r sentRequest) toolResult(id string) (string, bool) {
	for _, m := range list(r.body["messages"]) {
		msg := object(m)
		if r.adapter == adapterAnthropic {
			for _, b := range list(msg["content"]) {
				if block := object(b); str(block["type"]) == "tool_result" && str(block["tool_use_id"]) == id {
					return textOf(block["content"]), true
				}
			}
			continue
		}
		if str(msg["role"]) == "tool" && str(msg["tool_call_id"]) == id {
			return textOf(msg["content"]), true
		}
	}
	return "", false
}

// texts returns every text passed in the messages (system prompt excluded):
// messages, text parts and tool results.
func (r sentRequest) texts() []string {
	var out []string
	for _, m := range list(r.body["messages"]) {
		msg := object(m)
		if str(msg["role"]) == "system" {
			continue
		}
		if s, ok := msg["content"].(string); ok {
			out = append(out, s)
			continue
		}
		for _, b := range list(msg["content"]) {
			block := object(b)
			switch str(block["type"]) {
			case "text":
				out = append(out, str(block["text"]))
			case "tool_result":
				out = append(out, textOf(block["content"]))
			}
		}
	}
	return out
}
