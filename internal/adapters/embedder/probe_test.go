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

func (s *sentRequest) RoundTrip(r *http.Request) (*http.Response, error) {
	s.url, s.auth = r.URL.String(), r.Header.Get("Authorization")
	raw, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(raw, &s.body)
	return s.next.RoundTrip(r) //nolint:wrapcheck // the cassette's answer, as it comes
}

type keys map[ports.SecretRef]string

func (k keys) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if v, ok := k[ref]; ok {
		return v, nil
	}
	return "", errors.New("no such secret")
}

func probeCassette(t *testing.T, name string, p ports.ProviderConfig, model string, secrets ports.Secrets) (int, *sentRequest, error) {
	t.Helper()
	t.Setenv(cassette.RecordEnv, "")
	sent := &sentRequest{next: &cassette.Transport{Path: filepath.Join("testdata", "handwritten", name+".cassette")}}
	dims, err := embedder.Probe(context.Background(), embedder.ProbeOptions{
		Provider: p, Model: model, Secrets: secrets,
		Client: &embedder.Client{HTTP: &http.Client{Transport: sent}},
	})
	return dims, sent, err
}

func TestProbeReportsTheSizeOfEachProvider(t *testing.T) {
	for _, c := range []struct {
		cassette string
		provider ports.ProviderConfig
		model    string
		dims     int
	}{
		{"openai_embeddings", ports.ProviderConfig{ID: "openai", Kind: "openai", BaseURL: "https://api.openai.com/v1", APIKey: "provider/openai"}, "text-embedding-3-small", 1536},
		{"mistral_embeddings", ports.ProviderConfig{ID: "mistral", Kind: "openai", BaseURL: "https://api.mistral.ai/v1", APIKey: "provider/mistral"}, "mistral-embed", 1024},
		{"compatible_embeddings", ports.ProviderConfig{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1", Local: true}, "text-embedding-nomic-embed-text-v1.5", 768},
	} {
		t.Run(c.cassette, func(t *testing.T) {
			secrets := keys{"provider/openai": "sk-openai", "provider/mistral": "mistral-key"}
			dims, sent, err := probeCassette(t, c.cassette, c.provider, c.model, secrets)
			if err != nil || dims != c.dims {
				t.Fatalf("probe: %d %v, want %d", dims, err, c.dims)
			}
			if sent.url != c.provider.BaseURL+"/embeddings" || sent.body["model"] != c.model {
				t.Errorf("sent %s %v", sent.url, sent.body)
			}
			if input, _ := sent.body["input"].([]any); len(input) != 1 {
				t.Errorf("the probe sends one text, not %v", sent.body["input"])
			}
			if want := secrets[c.provider.APIKey]; (want == "" && sent.auth != "") || (want != "" && sent.auth != "Bearer "+want) {
				t.Errorf("authorization %q", sent.auth)
			}
		})
	}
}

func TestProbeWithoutAVector(t *testing.T) {
	p := ports.ProviderConfig{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1", Local: true}
	_, _, err := probeCassette(t, "compatible_no_vector", p, "qwen2.5-7b-instruct", nil)
	if c, ok := errcode.As(err); !ok || c.Code != errcode.KnowledgeEmbedderNoVector {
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

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// captureLog records the application log as JSON lines for one test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func failureLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		var r map[string]any
		if line != "" && json.Unmarshal([]byte(line), &r) == nil && r["msg"] == "provider call failed" {
			out = append(out, r)
		}
	}
	return out
}

// A failed probe and a failed embedding each write one line: the
// capability, the provider and the code, never the text nor the key.
func TestProviderFailuresAreLogged(t *testing.T) {
	buf := captureLog(t)
	p := ports.ProviderConfig{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1", Local: true}
	if _, _, err := probeCassette(t, "compatible_no_vector", p, "qwen2.5-7b-instruct", nil); err == nil {
		t.Fatal("no vector accepted")
	}
	keyed := ports.ProviderConfig{ID: "openai", Kind: "openai", BaseURL: "https://api.openai.com/v1", APIKey: "provider/openai"}
	refused := &embedder.Client{HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusUnauthorized, Status: "401 Unauthorized", Body: io.NopCloser(strings.NewReader("{}")), Request: r}, nil
	})}}
	e, err := embedder.NewProvider(embedder.ProviderOptions{
		Provider: keyed, Model: "text-embedding-3-small", Dimensions: 1536, Secrets: keys{"provider/openai": "sk-secret"}, Client: refused,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Embed(context.Background(), ports.EmbedDocument, []string{"private note"}); !errors.Is(err, ports.ErrEmbeddingUnauthorized) {
		t.Fatalf("refused key: %v", err)
	}
	lines := failureLines(t, buf)
	want := [][2]string{{"lmstudio", string(errcode.KnowledgeEmbedderNoVector)}, {"openai", string(errcode.KnowledgeEmbedderUnauthorized)}}
	if len(lines) != len(want) {
		t.Fatalf("%d failure lines, want %d: %s", len(lines), len(want), buf)
	}
	for i, w := range want {
		if lines[i]["capability"] != "embedding" || lines[i]["provider"] != w[0] || lines[i]["code"] != w[1] {
			t.Errorf("line %d: %v, want provider %s code %s", i, lines[i], w[0], w[1])
		}
	}
	for _, secret := range []string{"private note", "Kleia", "sk-secret"} {
		if strings.Contains(buf.String(), secret) {
			t.Errorf("the log holds %q: %s", secret, buf)
		}
	}
}

// With no deadline from its context or its client, the probe gives up on
// its own: the provider is unavailable.
func TestProbeTimesOut(t *testing.T) {
	defer embedder.SetProbeTimeout(20 * time.Millisecond)()
	hanging := &embedder.Client{HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}}
	p := ports.ProviderConfig{ID: "slow", Kind: "openai", BaseURL: "http://slow.invalid/v1"}
	_, err := embedder.Probe(context.Background(), embedder.ProbeOptions{Provider: p, Model: "m", Client: hanging})
	if !errors.Is(err, ports.ErrEmbeddingUnavailable) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("hanging provider: %v", err)
	}
}
