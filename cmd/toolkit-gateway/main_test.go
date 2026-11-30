package main

import (
	"context"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/gateway"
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
