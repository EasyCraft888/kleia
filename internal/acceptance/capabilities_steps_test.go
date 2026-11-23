package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/ports"
)

// Capability steps (E17-3): the real catalog, settings file parser, session
// manager, agent loop and OpenAI-compatible adapter, against an in-memory
// HTTP server (httptest, loopback only) that answers the discovery requests
// with the hand-written fixtures of
// internal/modules/providers/openai/testdata/discovery/ and the generation
// with a recorded LM Studio stream.

const discoveryFixtures = "../modules/providers/openai/testdata/discovery"

// capServers maps a server name of the scenarios to its provider id.
var capServers = map[string]string{
	"LM Studio": "lmstudio", "Ollama": "ollama", "OpenRouter": "openrouter", "OpenAI": "openai",
}

type capWorld struct {
	server   *httptest.Server
	kind     string // provider id of the fake server
	provider string // provider id in the settings
	pkind    string // anthropic, openai
	models   []string
	native   string // native_attachments YAML value; "" when absent

	settings ports.Settings
	catalog  *catalog.Catalog
	store    *sqlite.Store
	manager  *session.Manager
	listed   []wails.ModelEntry

	mu       sync.Mutex
	requests []map[string]any // chat requests received
	notices  []agent.Notice

	conv *ports.Conversation
	err  error
}

func (w *capWorld) yaml() string {
	var b strings.Builder
	fmt.Fprintf(&b, "providers:\n  - id: %s\n    kind: %s\n", w.provider, w.pkind)
	if w.pkind == "anthropic" {
		b.WriteString("    api_key: provider/anthropic\n")
	} else {
		fmt.Fprintf(&b, "    base_url: %s/v1\n", w.server.URL)
	}
	fmt.Fprintf(&b, "    models: [%s]\n", strings.Join(w.models, ", "))
	if w.native != "" {
		fmt.Fprintf(&b, "    native_attachments: %s\n", w.native)
	}
	return b.String()
}

// load parses the settings file and builds the catalog and the session
// manager on it.
func (w *capWorld) load(ctx context.Context) error {
	if w.catalog != nil {
		return nil
	}
	s, problems := yamlconfig.Parse([]byte(w.yaml()))
	if len(problems) > 0 {
		return fmt.Errorf("settings refused: %v", problems)
	}
	w.settings = s
	w.catalog = catalog.New(func() ports.Settings { return w.settings }, fakeSecrets{})
	store, err := openStore(ctx, ":memory:")
	if err != nil {
		return err
	}
	w.store = store
	w.manager, err = session.New(session.Deps{
		Store: store, Models: w.catalog,
		Sink: func(_ ports.ConversationID, e agent.Event) {
			if n, ok := e.(agent.Notice); ok {
				w.mu.Lock()
				w.notices = append(w.notices, n)
				w.mu.Unlock()
			}
		},
	})
	return err
}

func fixture(name string, out any) error {
	data, err := os.ReadFile(filepath.Join(discoveryFixtures, name))
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

// serve answers as the server w.kind would.
func (w *capWorld) serve(rw http.ResponseWriter, r *http.Request) {
	reply := func(v any) {
		rw.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(rw).Encode(v)
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.mu.Lock()
		w.requests = append(w.requests, body)
		w.mu.Unlock()
		stream, err := os.ReadFile("../modules/providers/openai/testdata/lmstudio_text.sse")
		if err != nil {
			http.Error(rw, err.Error(), http.StatusInternalServerError)
			return
		}
		rw.Header().Set("Content-Type", "text/event-stream")
		_, _ = rw.Write(stream)
	case w.kind == "lmstudio" && strings.HasPrefix(r.URL.Path, "/api/v0/models/"):
		var list struct{ Data []map[string]any }
		_ = fixture("lmstudio_models.json", &list)
		for _, m := range list.Data {
			if m["id"] == strings.TrimPrefix(r.URL.Path, "/api/v0/models/") {
				reply(m)
				return
			}
		}
		http.NotFound(rw, r)
	case w.kind == "ollama" && r.Method == http.MethodPost && r.URL.Path == "/api/show":
		var req struct{ Model string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		var shows map[string]any
		_ = fixture("ollama_show.json", &shows)
		if m, ok := shows[req.Model]; ok {
			reply(m)
			return
		}
		http.NotFound(rw, r)
	case (w.kind == "openrouter" || w.kind == "openai") && r.URL.Path == "/v1/models":
		var list any
		_ = fixture(w.kind+"_models.json", &list)
		reply(list)
	default:
		_, _ = io.Copy(io.Discard, r.Body)
		http.NotFound(rw, r)
	}
}

func (w *capWorld) offer(server string, models ...string) error {
	id, err := lookup(capServers, "server", server)
	if err != nil {
		return err
	}
	w.kind, w.provider, w.pkind, w.models = id, id, "openai", models
	w.server = httptest.NewServer(http.HandlerFunc(w.serve))
	return nil
}

func (w *capWorld) entry(model string) (wails.ModelEntry, error) {
	for _, e := range w.listed {
		if e.Model == model {
			return e, nil
		}
	}
	return wails.ModelEntry{}, fmt.Errorf("model %s not listed: %+v", model, w.listed)
}

func kindsOf(list string) []string {
	out := []string{}
	for k := range strings.SplitSeq(list, ",") {
		if k = strings.TrimSpace(k); k != "" {
			out = append(out, k)
		}
	}
	return out
}

func (w *capWorld) lastRequest() (map[string]any, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.requests) == 0 {
		return nil, errors.New("the model received no request")
	}
	return w.requests[len(w.requests)-1], nil
}

// userParts lists the content parts of the user messages of a request.
func userParts(req map[string]any) []map[string]any {
	var out []map[string]any
	msgs, _ := req["messages"].([]any)
	for _, m := range msgs {
		msg, _ := m.(map[string]any)
		if msg["role"] != "user" {
			continue
		}
		switch c := msg["content"].(type) {
		case string:
			out = append(out, map[string]any{"type": "text", "text": c})
		case []any:
			for _, p := range c {
				if part, ok := p.(map[string]any); ok {
					out = append(out, part)
				}
			}
		}
	}
	return out
}

func (w *capWorld) requestHolds(kind, text string) (bool, error) {
	req, err := w.lastRequest()
	if err != nil {
		return false, err
	}
	for _, p := range userParts(req) {
		if t, _ := p["text"].(string); p["type"] == kind && (text == "" || slices.Contains(strings.Split(t, "\n"), text)) {
			return true, nil
		}
	}
	return false, nil
}

var capImage = []byte("\xff\xd8\xff\xe0\x00\x10JFIF kleia jpeg")

func capPart(kind, name string) (ports.Part, error) {
	switch kind {
	case "an inline image", "the inline image":
		return ports.ImagePart{MediaType: "image/jpeg", Data: capImage}, nil
	case "an image attachment", "the image attachment":
		return ports.AttachmentPart{ID: strings.Repeat("ab", 32), Name: name, MediaType: "image/jpeg", Size: int64(len(capImage)), Kind: ports.AttachmentImage}, nil
	}
	return nil, fmt.Errorf("unknown part %q", kind)
}

func (w *capWorld) wait(done <-chan error) error {
	select {
	case err := <-done:
		return err
	case <-time.After(providerTimeout):
		return errors.New("the request did not finish")
	}
}

func coded(err error, code string, table *godog.Table) error {
	c, ok := errcode.As(err)
	if !ok || string(c.Code) != code {
		return fmt.Errorf("error %w, want the code %s", err, code)
	}
	return sameParams(c.Params, table)
}

func sameParams(got map[string]string, table *godog.Table) error {
	want := map[string]string{}
	for _, row := range table.Rows {
		want[row.Cells[0].Value] = row.Cells[1].Value
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		return fmt.Errorf("parameters %v, want %v", got, want)
	}
	return nil
}

func initCapabilities(sc *godog.ScenarioContext) {
	var w *capWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &capWorld{}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
		if w.server != nil {
			w.server.Close()
		}
		if w.store != nil {
			_ = w.store.Close()
		}
		return ctx, err
	})

	step(sc, `^the provider "([^"]+)" of kind "([^"]+)" offers the model "([^"]+)"$`, func(id, kind, model string) {
		w.provider, w.pkind, w.models = id, kind, []string{model}
	})
	step(sc, `^the (LM Studio|Ollama|OpenRouter|OpenAI) server offers the model "([^"]+)"$`, func(server, model string) error {
		return w.offer(server, model)
	})
	step(sc, `^the (LM Studio|Ollama|OpenRouter|OpenAI) server offers the models "([^"]+)" and "([^"]+)"$`,
		func(server, a, b string) error { return w.offer(server, a, b) })
	step(sc, `^the settings file declares for that provider native_attachments: (.*)$`, func(value string) {
		w.native = value
	})

	step(sc, `^the interface lists the models$`, func(ctx context.Context) error {
		if err := w.load(ctx); err != nil {
			return err
		}
		w.listed = noErr(wails.NewModelService(w.manager, w.catalog, nil, func() ports.Settings { return w.settings }).List(ctx))
		return nil
	})
	step(sc, `^the model "([^"]+)" reads natively "([^"]*)"$`, func(model, kinds string) error {
		e, err := w.entry(model)
		if err != nil {
			return err
		}
		if want := kindsOf(kinds); !slices.Equal(e.Capabilities.Reads, want) {
			return fmt.Errorf("reads %v, want %v", e.Capabilities.Reads, want)
		}
		return nil
	})
	step(sc, `^the model "([^"]+)" takes images up to (\d+) bytes, (\d+) per request$`, func(model string, size int64, count int) error {
		e, err := w.entry(model)
		if err != nil {
			return err
		}
		if e.Capabilities.MaxImageBytes != size || e.Capabilities.MaxImages != count {
			return fmt.Errorf("limits %+v", e.Capabilities)
		}
		return nil
	})
	step(sc, `^the model "([^"]+)" has no known image limits$`, func(model string) error {
		e, err := w.entry(model)
		if err != nil {
			return err
		}
		if e.Capabilities.MaxImageBytes != 0 || e.Capabilities.MaxImages != 0 {
			return fmt.Errorf("limits %+v", e.Capabilities)
		}
		return nil
	})
	step(sc, `^the settings file is refused with a native_attachments problem naming the kind "([^"]+)"$`, func(kind string) error {
		_, problems := yamlconfig.Parse([]byte(w.yaml()))
		for _, p := range problems {
			if strings.Contains(p, "native_attachments") && strings.Contains(p, `"`+kind+`"`) {
				return nil
			}
		}
		return fmt.Errorf("problems %v", problems)
	})

	step(sc, `^the user sends "([^"]*)" with (an inline image|an image attachment) "([^"]+)" to that model$`,
		func(ctx context.Context, text, kind, name string) error {
			if err := w.load(ctx); err != nil {
				return err
			}
			part, err := capPart(kind, name)
			if err != nil {
				return err
			}
			model := w.models[0]
			w.catalog.Discover(ctx, session.Model{Provider: w.provider, Model: model})
			llm, err := w.catalog.LLM(w.provider, model)
			if err != nil {
				return err
			}
			a, err := agent.New(llm, nil, agent.Config{Model: model})
			if err != nil {
				return err
			}
			w.conv = &ports.Conversation{ID: "c"}
			w.err = a.Send(ctx, w.conv, text, part)
			return nil
		})
	step(sc, `^the message is refused with the code "([^"]+)" and the parameters:$`, func(code string, table *godog.Table) error {
		return coded(w.err, code, table)
	})
	step(sc, `^the model received no request$`, func() error {
		if n := len(w.requests); n != 0 {
			return fmt.Errorf("the model received %d requests", n)
		}
		return nil
	})
	step(sc, `^the conversation holds no message$`, func() error {
		if n := len(w.conv.Messages); n != 0 {
			return fmt.Errorf("the conversation holds %d messages", n)
		}
		return nil
	})
	step(sc, `^the request sent to the model holds the image$`, func() error {
		if w.err != nil {
			return w.err
		}
		if ok, err := w.requestHolds("image_url", ""); err != nil || !ok {
			return fmt.Errorf("no image in the request (%w)", err)
		}
		return nil
	})
	step(sc, `^the request sent to the model holds no image$`, func() error {
		if ok, err := w.requestHolds("image_url", ""); err != nil || ok {
			return fmt.Errorf("an image in the request (%w)", err)
		}
		return nil
	})
	step(sc, `^the request sent to the model holds the text "([^"]+)"$`, func(text string) error {
		if ok, err := w.requestHolds("text", text); err != nil || !ok {
			req, _ := w.lastRequest()
			return fmt.Errorf("no text %q in the request %v (%w)", text, userParts(req), err)
		}
		return nil
	})

	step(sc, `^the conversation "([^"]+)" with "([^"]+)" holds the image attachment "([^"]+)" and an inline image$`,
		func(ctx context.Context, id, model, name string) error {
			if err := w.load(ctx); err != nil {
				return err
			}
			att, _ := capPart("an image attachment", name)
			img, _ := capPart("an inline image", "")
			now := time.Now()
			return w.store.Save(ctx, ports.Conversation{
				ID: ports.ConversationID(id), Title: id, Provider: w.provider, Model: model, CreatedAt: now, UpdatedAt: now,
				Messages: []ports.Message{
					{Role: ports.RoleUser, Origin: ports.OriginUser, At: now, Parts: []ports.Part{ports.TextPart{Text: "Look"}, att, img}},
					{Role: ports.RoleAssistant, Origin: ports.OriginModel, At: now, Parts: []ports.Part{ports.TextPart{Text: "Nice beach."}}},
				},
			})
		})
	step(sc, `^the user switches the conversation "([^"]+)" to "([^"]+)"$`, func(ctx context.Context, id, model string) error {
		return w.manager.SetModel(ctx, ports.ConversationID(id), session.Model{Provider: w.provider, Model: model})
	})
	step(sc, `^the user is told with the code "([^"]+)" and the parameters:$`, func(code string, table *godog.Table) error {
		w.mu.Lock()
		defer w.mu.Unlock()
		if len(w.notices) == 0 || string(w.notices[0].Code) != code {
			return fmt.Errorf("notices %+v, want the code %s", w.notices, code)
		}
		return sameParams(w.notices[0].Params, table)
	})
	step(sc, `^the user was told (\d+) times?$`, func(n int) error {
		w.mu.Lock()
		defer w.mu.Unlock()
		if len(w.notices) != n {
			return fmt.Errorf("told %d times: %+v", len(w.notices), w.notices)
		}
		return nil
	})
	step(sc, `^the user sends "([^"]*)" in the conversation "([^"]+)"$`, func(ctx context.Context, text, id string) error {
		done, err := w.manager.Start(ctx, ports.ConversationID(id), text)
		if err != nil {
			return err
		}
		return w.wait(done)
	})
	step(sc, `^the conversation "([^"]+)" still holds the image attachment "([^"]+)" and the inline image$`,
		func(ctx context.Context, id, name string) error {
			conv, err := w.store.Load(ctx, ports.ConversationID(id))
			if err != nil {
				return err
			}
			var named, inline bool
			for _, p := range conv.Messages[0].Parts {
				switch p := p.(type) {
				case ports.AttachmentPart:
					named = named || p.Name == name
				case ports.ImagePart:
					inline = true
				}
			}
			if !named || !inline {
				return fmt.Errorf("first message %+v", conv.Messages[0].Parts)
			}
			return nil
		})
}
