package openai_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/modules/providers/cassette"
	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/ports"
)

// modelSentinels are the named causes of a model failure.
var modelSentinels = []error{
	ports.ErrModelUnauthorized, ports.ErrModelUnreachable, ports.ErrModelRateLimited,
	ports.ErrModelContextTooLong, ports.ErrModelNotFound,
}

// failureOf has the adapter of a provider replay a cassette of
// testdata/errors/ and returns the failure its stream ends on.
func failureOf(t *testing.T, provider, name string) ports.Failure {
	t.Helper()
	adapter, err := openai.New(secrets{"provider/key": "key"}, openai.Config{
		ProviderID: provider, BaseURL: "http://provider.invalid/v1", APIKey: "provider/key", Model: "model",
		HTTPClient: &http.Client{Transport: &cassette.Transport{Path: filepath.Join("testdata", "errors", name+".cassette")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range collect(t, adapter, ports.Request{Messages: []ports.Message{user("Hi")}}) {
		if failure, ok := event.(ports.Failure); ok {
			return failure
		}
	}
	t.Fatalf("%s: no failure", name)
	return ports.Failure{}
}

// The documented error responses of the OpenAI-compatible servers name
// their cause (F1-2). Written by hand from:
//
//   - OpenAI: https://platform.openai.com/docs/guides/error-codes
//   - OpenRouter: https://openrouter.ai/docs/api-reference/errors
//   - LM Studio: https://lmstudio.ai/docs/app/api/endpoints/openai
//   - Ollama: https://github.com/ollama/ollama/blob/main/docs/openai.md
func TestErrorFixtures(t *testing.T) {
	if cassette.Recording() {
		t.Skip("hand-written error responses: nothing to record")
	}
	cases := map[string]struct {
		sentinel  error // nil: no named cause
		retryable bool
	}{
		"openai_unauthorized":         {ports.ErrModelUnauthorized, false},
		"openai_not_found":            {ports.ErrModelNotFound, false},
		"openai_rate_limited":         {ports.ErrModelRateLimited, true},
		"openai_context_too_long":     {ports.ErrModelContextTooLong, false},
		"openai_quota":                {nil, true},
		"openrouter_unauthorized":     {ports.ErrModelUnauthorized, false},
		"openrouter_not_found":        {ports.ErrModelNotFound, false},
		"openrouter_invalid_model":    {ports.ErrModelNotFound, false},
		"openrouter_rate_limited":     {ports.ErrModelRateLimited, true},
		"openrouter_context_too_long": {ports.ErrModelContextTooLong, false},
		"openrouter_credits":          {nil, false},
		"openrouter_moderation":       {nil, false},
		"lmstudio_unauthorized":       {ports.ErrModelUnauthorized, false},
		"lmstudio_not_found":          {ports.ErrModelNotFound, false},
		"lmstudio_context_too_long":   {ports.ErrModelContextTooLong, false},
		"ollama_not_found":            {ports.ErrModelNotFound, false},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			provider, _, _ := strings.Cut(name, "_")
			failure := failureOf(t, provider, name)
			var named *ports.ModelError
			if !errors.As(failure.Err, &named) || named.Provider != provider {
				t.Fatalf("failure %v does not name %q", failure.Err, provider)
			}
			for _, sentinel := range modelSentinels {
				if got, want := errors.Is(failure.Err, sentinel), errors.Is(test.sentinel, sentinel); got != want {
					t.Errorf("errors.Is(%v) = %v, expected %v", sentinel, got, want)
				}
			}
			if failure.Retryable != test.retryable {
				t.Errorf("retryable = %v, expected %v", failure.Retryable, test.retryable)
			}
			// None of them asks for a delay; the status stays in the chain.
			var hint ports.RetryHint
			if errors.As(failure.Err, &hint) {
				if delay, ok := hint.RetryAfter(); ok {
					t.Errorf("delay asked for: %v", delay)
				}
			}
			var status *openai.StatusError
			if !errors.As(failure.Err, &status) {
				t.Errorf("the status is lost from %v", failure.Err)
			}
		})
	}
}

// The body classifier reads both error shapes: an object, and a plain
// string some local servers send.
func TestErrorBodyShapes(t *testing.T) {
	cases := map[string]struct {
		status   int
		body     string
		sentinel error
	}{
		"string, context":     {400, `{"error":"the prompt is too long for the context length of 4096"}`, ports.ErrModelContextTooLong},
		"string, other":       {500, `{"error":"model crashed"}`, nil},
		"string, 404":         {404, `{"error":"model 'x' not found"}`, ports.ErrModelNotFound},
		"numeric code":        {400, `{"error":{"message":"x is not a valid model ID","code":400}}`, ports.ErrModelNotFound},
		"not json":            {502, `<html>Bad gateway</html>`, nil},
		"no error field":      {400, `{"detail":"bad"}`, nil},
		"quota is no limit":   {429, `{"error":{"message":"quota","code":"insufficient_quota"}}`, nil},
		"prompt too long":     {413, `{"error":{"message":"Prompt is too long"}}`, ports.ErrModelContextTooLong},
		"unauthorized first":  {401, `{"error":{"message":"context length","code":"model_not_found"}}`, ports.ErrModelUnauthorized},
		"context, bare error": {400, `{"error":{"code":"context_length_exceeded"}}`, ports.ErrModelContextTooLong},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			server := newServer(t, test.status, test.body)
			adapter, err := openai.New(nil, openai.Config{ProviderID: "lmstudio", BaseURL: server.URL})
			if err != nil {
				t.Fatal(err)
			}
			events := collect(t, adapter, ports.Request{Messages: []ports.Message{user("Hi")}})
			failure, ok := events[len(events)-1].(ports.Failure)
			if !ok {
				t.Fatalf("events %+v end without a failure", events)
			}
			for _, sentinel := range modelSentinels {
				if got, want := errors.Is(failure.Err, sentinel), errors.Is(test.sentinel, sentinel); got != want {
					t.Errorf("errors.Is(%v) = %v, expected %v (%v)", sentinel, got, want, failure.Err)
				}
			}
		})
	}
}

// A server out of reach, or a stream cut, names the cause; a key missing
// from the vault is a refused key, and nothing is sent.
func TestUnreachableAndMissingKey(t *testing.T) {
	adapter, err := openai.New(secrets{}, openai.Config{
		ProviderID: "ollama", BaseURL: "http://provider.invalid/v1", Model: "model",
		HTTPClient: &http.Client{Transport: refusing{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	events := collect(t, adapter, ports.Request{Messages: []ports.Message{user("Hi")}})
	failure, ok := events[len(events)-1].(ports.Failure)
	if !ok || !failure.Retryable || !errors.Is(failure.Err, ports.ErrModelUnreachable) {
		t.Errorf("connection refused: %+v", events)
	}

	cut, _ := openai.New(nil, openai.Config{ProviderID: "lmstudio", BaseURL: "http://provider.invalid/v1", HTTPClient: &http.Client{Transport: cutting{}}})
	events = collect(t, cut, ports.Request{Messages: []ports.Message{user("Hi")}})
	if failure, ok := events[len(events)-1].(ports.Failure); !ok || !failure.Retryable || !errors.Is(failure.Err, ports.ErrModelUnreachable) {
		t.Errorf("stream cut: %+v", events)
	}

	// Never reached: the key is read before anything is sent.
	const nowhere = "http://provider.invalid/v1"
	keyless, err := openai.New(missingKey{}, openai.Config{ProviderID: "openai", BaseURL: nowhere, APIKey: "provider/key", HTTPClient: &http.Client{Transport: refusing{}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = keyless.Complete(context.Background(), ports.Request{})
	var named *ports.ModelError
	if !errors.As(err, &named) || named.Provider != "openai" || !errors.Is(err, ports.ErrModelUnauthorized) {
		t.Errorf("missing key: %v", err)
	}
	locked, _ := openai.New(secrets{}, openai.Config{ProviderID: "openai", BaseURL: nowhere, APIKey: "provider/key", HTTPClient: &http.Client{Transport: refusing{}}})
	if _, err := locked.Complete(context.Background(), ports.Request{}); !errors.As(err, &named) || errors.Is(err, ports.ErrModelUnauthorized) {
		t.Errorf("vault failure: %v", err)
	}
	// An empty key is a refused key too: no "Bearer " header goes out.
	transport := &counting{}
	empty, _ := openai.New(secrets{"provider/key": ""}, openai.Config{ProviderID: "openrouter", BaseURL: nowhere, APIKey: "provider/key", HTTPClient: &http.Client{Transport: transport}})
	if _, err := empty.Complete(context.Background(), ports.Request{}); !errors.As(err, &named) || named.Provider != "openrouter" || !errors.Is(err, ports.ErrModelUnauthorized) {
		t.Errorf("empty key: %v", err)
	}
	if transport.requests != 0 {
		t.Errorf("empty key: %d requests sent, want none", transport.requests)
	}
}

// counting is a transport that counts the requests it is given and refuses them.
type counting struct{ requests int }

func (transport *counting) RoundTrip(*http.Request) (*http.Response, error) {
	transport.requests++
	return nil, errors.New("dial tcp: connection refused")
}

// refusing is a transport whose server refuses the connection.
type refusing struct{}

func (refusing) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("dial tcp: connection refused")
}

// cutting is a transport whose stream is cut after a first chunk.
type cutting struct{}

func (cutting) RoundTrip(request *http.Request) (*http.Response, error) {
	body := io.MultiReader(strings.NewReader("data: {\"choices\":[{\"delta\":{\"content\":\"Hel\"}}]}\n"), failingReader{})
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(body), Request: request}, nil
}

// failingReader fails as a connection lost mid-stream.
type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("connection reset by peer") }

// missingKey is a vault that holds no key.
type missingKey struct{}

func (missingKey) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	return "", fmt.Errorf("secret %q: %w", ref, ports.ErrSecretNotFound)
}
