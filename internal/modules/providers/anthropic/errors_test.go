package anthropic_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	sdk "github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/easycraft/kleia/internal/modules/providers/anthropic"
	"github.com/easycraft/kleia/internal/modules/providers/cassette"
	"github.com/easycraft/kleia/internal/ports"
)

// failureOf replays a cassette of testdata/errors/ and returns the failure
// the adapter ends its stream on.
func failureOf(t *testing.T, name string) ports.Failure {
	t.Helper()
	adapter, err := anthropic.New(secrets{"anthropic": "key"}, anthropic.Config{
		ProviderID: "anthropic", APIKey: "anthropic",
		HTTPClient: &http.Client{Transport: &cassette.Transport{Path: filepath.Join("testdata", "errors", name+".cassette")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range collect(t, adapter, ports.Request{Messages: []ports.Message{userText("Hi")}}) {
		if failure, ok := event.(ports.Failure); ok {
			return failure
		}
	}
	t.Fatalf("%s: no failure", name)
	return ports.Failure{}
}

// The documented error responses of the Messages API name their cause
// (F1-2), written by hand from https://docs.claude.com/en/api/errors.
func TestErrorFixtures(t *testing.T) {
	if cassette.Recording() {
		t.Skip("hand-written error responses: nothing to record")
	}
	cases := map[string]struct {
		sentinel  error // nil: no named cause
		retryable bool
		delay     time.Duration
	}{
		"unauthorized":     {ports.ErrModelUnauthorized, false, 0},
		"permission":       {ports.ErrModelUnauthorized, false, 0},
		"not_found":        {ports.ErrModelNotFound, false, 0},
		"rate_limited":     {ports.ErrModelRateLimited, true, 30 * time.Second},
		"context_too_long": {ports.ErrModelContextTooLong, false, 0},
		"overloaded":       {nil, true, 0},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			failure := failureOf(t, name)
			var named *ports.ModelError
			if !errors.As(failure.Err, &named) || named.Provider != "anthropic" {
				t.Fatalf("failure %v names no provider", failure.Err)
			}
			for _, sentinel := range []error{
				ports.ErrModelUnauthorized, ports.ErrModelUnreachable, ports.ErrModelRateLimited,
				ports.ErrModelContextTooLong, ports.ErrModelNotFound,
			} {
				if got, want := errors.Is(failure.Err, sentinel), errors.Is(test.sentinel, sentinel); got != want {
					t.Errorf("errors.Is(%v) = %v, expected %v", sentinel, got, want)
				}
			}
			if failure.Retryable != test.retryable {
				t.Errorf("retryable = %v, expected %v", failure.Retryable, test.retryable)
			}
			var hint ports.RetryHint
			delay := time.Duration(0)
			if errors.As(failure.Err, &hint) {
				delay, _ = hint.RetryAfter()
			}
			if delay != test.delay {
				t.Errorf("delay asked for = %v, expected %v", delay, test.delay)
			}
			// The SDK's error stays in the chain.
			var apiErr *sdk.Error
			if !errors.As(failure.Err, &apiErr) {
				t.Errorf("the SDK error is lost from %v", failure.Err)
			}
		})
	}
}

// A stream the API ends with an error event names its cause by the error's
// type: the event has no status.
func TestStreamErrorEventNamesItsCause(t *testing.T) {
	stream := "event: message_start\n" +
		`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"stop_reason":null,"usage":{"input_tokens":1,"output_tokens":0}}}` + "\n\n" +
		"event: error\n" +
		`data: {"type":"error","error":{"type":"rate_limit_error","message":"Rate limited"}}` + "\n\n"
	server := newServer(t, http.StatusOK, stream)
	failure, ok := lastFailure(collect(t, newAdapter(t, server, anthropic.Config{ProviderID: "anthropic"}), ports.Request{Messages: []ports.Message{userText("Hi")}}))
	if !ok || !errors.Is(failure.Err, ports.ErrModelRateLimited) {
		t.Fatalf("failure %+v, expected a rate limit", failure)
	}
}

// A key missing from the vault, or empty, is a refused key, and nothing is
// sent; another vault failure has no named cause.
func TestMissingKeyIsUnauthorized(t *testing.T) {
	server := newServer(t, http.StatusOK, "")
	cases := map[string]struct {
		vault    ports.Secrets
		sentinel error
	}{
		"missing": {missingKey{}, ports.ErrModelUnauthorized},
		"empty":   {secrets{"anthropic": ""}, ports.ErrModelUnauthorized},
		"locked":  {secrets{}, nil},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			adapter, err := anthropic.New(test.vault, anthropic.Config{
				ProviderID: "anthropic", APIKey: "anthropic", BaseURL: server.URL, HTTPClient: server.Client(),
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, call := range []func() error{
				func() error { _, err := adapter.Complete(context.Background(), ports.Request{}); return err },
				func() error { _, err := adapter.ListModels(context.Background()); return err },
			} {
				err := call()
				var named *ports.ModelError
				if !errors.As(err, &named) || named.Provider != "anthropic" {
					t.Fatalf("error %v names no provider", err)
				}
				if got := errors.Is(err, ports.ErrModelUnauthorized); got != (test.sentinel != nil) {
					t.Errorf("unauthorized = %v for %v", got, err)
				}
			}
		})
	}
	server.mu.Lock()
	defer server.mu.Unlock()
	if server.headers != nil {
		t.Error("a request was sent without a key")
	}
}

// missingKey is a vault that holds no key.
type missingKey struct{}

func (missingKey) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	return "", fmt.Errorf("secret %q: %w", ref, ports.ErrSecretNotFound)
}

func lastFailure(events []ports.Event) (ports.Failure, bool) {
	for index := len(events) - 1; index >= 0; index-- {
		if failure, ok := events[index].(ports.Failure); ok {
			return failure, true
		}
	}
	return ports.Failure{}, false
}
