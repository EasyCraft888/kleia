package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
)

// Redis absent, the gateway does not start: its jobs have nowhere to live.
func TestTheGatewayRefusesToStartWithoutRedis(t *testing.T) {
	config, err := gateway.LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	config.UploadDirectory = t.TempDir()
	if _, _, err := jobStores(context.Background(), config); err == nil || !strings.Contains(err.Error(), "KLEIA_TOOLKIT_REDIS_URL") {
		t.Errorf("started without Redis: %v", err)
	}
}

func TestTheUpstreamsFollowTheEnvironment(t *testing.T) {
	config := gateway.Config{DoclingURL: "http://docling:5001", PandocURL: "http://pandoc:3030"}
	upstreams, err := buildUpstreams(config)
	if err != nil || upstreams.Documents == nil || upstreams.Books == nil || upstreams.Embedder != nil {
		t.Errorf("upstreams %+v, %v", upstreams, err)
	}
}

// speaches configured, the gateway transcribes on its model, the toolkit's
// by default.
func TestTheTranscriptionUpstreamFollowsTheEnvironment(t *testing.T) {
	upstreams, err := buildUpstreams(gateway.Config{SpeachesURL: "http://speaches:8000"})
	if err != nil || upstreams.Transcriber == nil || upstreams.TranscriptionModel != "" {
		t.Errorf("upstreams %+v, %v", upstreams, err)
	}
	upstreams, err = buildUpstreams(gateway.Config{SpeachesURL: "http://speaches:8000", TranscriptionModel: "large-v3"})
	if err != nil || upstreams.TranscriptionModel != "large-v3" {
		t.Errorf("upstreams %+v, %v", upstreams, err)
	}
	if upstreams, _ := buildUpstreams(gateway.Config{}); upstreams.Transcriber != nil {
		t.Error("a transcriber without speaches")
	}
}

// The light model's upstream is llama-server's chat API, named by its
// alias, thinking off, the answer capped, a reasoning block dropped.
func TestTheLightModelUpstreamFollowsTheEnvironment(t *testing.T) {
	var received map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/v1/chat/completions" {
			http.NotFound(writer, request)
			return
		}
		_ = json.NewDecoder(request.Body).Decode(&received)
		writer.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(writer, `data: {"choices":[{"index":0,"delta":{"content":"<think>\n\n</think>\n\nA title"}}]}`+"\n\n"+
			`data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"completion_tokens":3}}`+"\n\n"+
			"data: [DONE]\n\n")
	}))
	defer upstream.Close()
	upstreams, err := buildUpstreams(gateway.Config{LightModelURL: upstream.URL})
	if err != nil || upstreams.LightModel == nil || upstreams.LightModelName != ports.ToolkitLightModel {
		t.Fatalf("upstreams %+v, %v", upstreams, err)
	}
	toolkitGateway := gateway.New(gateway.Dependencies{Upstreams: upstreams})
	answer, err := toolkitGateway.CompleteLight(context.Background(), gateway.LightRequest{
		System: "Write a title.", Messages: []gateway.LightMessage{{Role: ports.RoleUser, Text: "hello"}}, MaxTokens: 999,
	})
	if err != nil || answer != (gateway.LightAnswer{Text: "A title", InputTokens: 12, OutputTokens: 3}) {
		t.Fatalf("answer %+v, %v", answer, err)
	}
	messages, _ := received["messages"].([]any)
	system, _ := messages[0].(map[string]any)
	content, _ := system["content"].(string)
	if received["model"] != ports.ToolkitLightModel || received["max_tokens"] != float64(ports.LightModelMaxAnswerTokens) ||
		received["tools"] != nil || system["role"] != "system" || !strings.HasPrefix(content, "/no_think") {
		t.Errorf("request %v", received)
	}
	if upstreams, _ := buildUpstreams(gateway.Config{}); upstreams.LightModel != nil {
		t.Error("a light model without its URL")
	}
}
