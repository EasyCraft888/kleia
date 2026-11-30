package embedder_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/providers/cassette"
	"github.com/easycraft/kleia/internal/ports"
)

// The probe replays the hand-written answers of testdata/handwritten (see
// its README): they follow the documented API shapes, they are not
// recordings.

// sentRequest keeps the probe request before the cassette answers it.
type sentRequest struct {
	next http.RoundTripper
	url  string
	auth string
	body map[string]any
}

func (sent *sentRequest) RoundTrip(request *http.Request) (*http.Response, error) {
	sent.url, sent.auth = request.URL.String(), request.Header.Get("Authorization")
	raw, _ := io.ReadAll(request.Body)
	_ = json.Unmarshal(raw, &sent.body)
	return sent.next.RoundTrip(request) //nolint:wrapcheck // the cassette's answer, as it comes
}

type keys map[ports.SecretRef]string

func (keys keys) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if value, ok := keys[ref]; ok {
		return value, nil
	}
	return "", errors.New("no such secret")
}

func probeCassette(t *testing.T, name string, provider ports.ProviderConfig, model string, secrets ports.Secrets) (int, *sentRequest, error) {
	t.Helper()
	t.Setenv(cassette.RecordEnv, "")
	sent := &sentRequest{next: &cassette.Transport{Path: filepath.Join("testdata", "handwritten", name+".cassette")}}
	dimensions, err := embedder.Probe(context.Background(), embedder.ProbeOptions{
		Provider: provider, Model: model, Secrets: secrets,
		Client: &embedder.Client{HTTP: &http.Client{Transport: sent}},
	})
	return dimensions, sent, err
}

func TestProbeReportsTheSizeOfEachProvider(t *testing.T) {
	for _, testCase := range []struct {
		cassette   string
		provider   ports.ProviderConfig
		model      string
		dimensions int
	}{
		{"openai_embeddings", ports.ProviderConfig{ID: "openai", Kind: "openai", BaseURL: "https://api.openai.com/v1", APIKey: "provider/openai"}, "text-embedding-3-small", 1536},
		{"mistral_embeddings", ports.ProviderConfig{ID: "mistral", Kind: "openai", BaseURL: "https://api.mistral.ai/v1", APIKey: "provider/mistral"}, "mistral-embed", 1024},
		{"compatible_embeddings", ports.ProviderConfig{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1", Local: true}, "text-embedding-nomic-embed-text-v1.5", 768},
	} {
		t.Run(testCase.cassette, func(t *testing.T) {
			secrets := keys{"provider/openai": "sk-openai", "provider/mistral": "mistral-key"}
			dimensions, sent, err := probeCassette(t, testCase.cassette, testCase.provider, testCase.model, secrets)
			if err != nil || dimensions != testCase.dimensions {
				t.Fatalf("probe: %d %v, want %d", dimensions, err, testCase.dimensions)
			}
			if sent.url != testCase.provider.BaseURL+"/embeddings" || sent.body["model"] != testCase.model {
				t.Errorf("sent %s %v", sent.url, sent.body)
			}
			if input, _ := sent.body["input"].([]any); len(input) != 1 {
				t.Errorf("the probe sends one text, not %v", sent.body["input"])
			}
			if want := secrets[testCase.provider.APIKey]; (want == "" && sent.auth != "") || (want != "" && sent.auth != "Bearer "+want) {
				t.Errorf("authorization %q", sent.auth)
			}
		})
	}
}

func TestProbeWithoutAVector(t *testing.T) {
	provider := ports.ProviderConfig{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1", Local: true}
	_, _, err := probeCassette(t, "compatible_no_vector", provider, "qwen2.5-7b-instruct", nil)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.KnowledgeEmbedderNoVector {
		t.Fatalf("no vector: %v", err)
	}
}

func TestProbeRefusals(t *testing.T) {
	ctx := context.Background()
	if _, err := embedder.Probe(ctx, embedder.ProbeOptions{Provider: ports.ProviderConfig{ID: "claude", Kind: "anthropic"}}); !errors.Is(err, embedder.ErrUnsupportedProvider) ||
		!errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Errorf("anthropic: %v", err)
	}
	keyed := ports.ProviderConfig{ID: "openai", Kind: "openai", BaseURL: "https://api.openai.com/v1", APIKey: "provider/openai"}
	for name, secrets := range map[string]ports.Secrets{"no keychain": nil, "no key": keys{}} {
		if _, err := embedder.Probe(ctx, embedder.ProbeOptions{Provider: keyed, Model: "m", Secrets: secrets}); !errors.Is(err, ports.ErrEmbeddingUnauthorized) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Nothing answers: the failure is the port's, not a vector size.
	unreachable := ports.ProviderConfig{ID: "x", Kind: "openai", BaseURL: "http://unreachable.invalid/v1"}
	down := &embedder.Client{HTTP: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("connection refused")
	})}}
	_, err := embedder.Probe(ctx, embedder.ProbeOptions{Provider: unreachable, Model: "m", Client: down})
	if !errors.Is(err, ports.ErrEmbeddingUnavailable) || strings.Contains(err.Error(), string(errcode.KnowledgeEmbedderNoVector)) {
		t.Errorf("unreachable: %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (roundTrip roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTrip(request)
}

// captureLog records the application log as JSON lines for one test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buffer bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buffer, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &buffer
}

func failureLines(t *testing.T, buffer *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(buffer.String()), "\n") {
		var record map[string]any
		if line != "" && json.Unmarshal([]byte(line), &record) == nil && record["msg"] == "provider call failed" {
			out = append(out, record)
		}
	}
	return out
}

// A failed probe and a failed embedding each write one line: the
// capability, the provider and the code, never the text nor the key.
func TestProviderFailuresAreLogged(t *testing.T) {
	buffer := captureLog(t)
	providerConfig := ports.ProviderConfig{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1", Local: true}
	if _, _, err := probeCassette(t, "compatible_no_vector", providerConfig, "qwen2.5-7b-instruct", nil); err == nil {
		t.Fatal("no vector accepted")
	}
	keyed := ports.ProviderConfig{ID: "openai", Kind: "openai", BaseURL: "https://api.openai.com/v1", APIKey: "provider/openai"}
	refused := &embedder.Client{HTTP: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusUnauthorized, Status: "401 Unauthorized", Body: io.NopCloser(strings.NewReader("{}")), Request: request}, nil
	})}}
	provider, err := embedder.NewProvider(embedder.ProviderOptions{
		Provider: keyed, Model: "text-embedding-3-small", Dimensions: 1536, Secrets: keys{"provider/openai": "sk-secret"}, Client: refused,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Embed(context.Background(), ports.EmbedDocument, []string{"private note"}); !errors.Is(err, ports.ErrEmbeddingUnauthorized) {
		t.Fatalf("refused key: %v", err)
	}
	lines := failureLines(t, buffer)
	want := [][2]string{{"lmstudio", string(errcode.KnowledgeEmbedderNoVector)}, {"openai", string(errcode.KnowledgeEmbedderUnauthorized)}}
	if len(lines) != len(want) {
		t.Fatalf("%d failure lines, want %d: %s", len(lines), len(want), buffer)
	}
	for i, expected := range want {
		if lines[i]["capability"] != "embedding" || lines[i]["provider"] != expected[0] || lines[i]["code"] != expected[1] {
			t.Errorf("line %d: %v, want provider %s code %s", i, lines[i], expected[0], expected[1])
		}
	}
	for _, secret := range []string{"private note", "Kleia", "sk-secret"} {
		if strings.Contains(buffer.String(), secret) {
			t.Errorf("the log holds %q: %s", secret, buffer)
		}
	}
}

// With no deadline from its context or its client, the probe gives up on
// its own: the provider is unavailable.
func TestProbeTimesOut(t *testing.T) {
	defer embedder.SetProbeTimeout(20 * time.Millisecond)()
	hanging := &embedder.Client{HTTP: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		<-request.Context().Done()
		return nil, request.Context().Err()
	})}}
	provider := ports.ProviderConfig{ID: "slow", Kind: "openai", BaseURL: "http://slow.invalid/v1"}
	_, err := embedder.Probe(context.Background(), embedder.ProbeOptions{Provider: provider, Model: "m", Client: hanging})
	if !errors.Is(err, ports.ErrEmbeddingUnavailable) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("hanging provider: %v", err)
	}
}
