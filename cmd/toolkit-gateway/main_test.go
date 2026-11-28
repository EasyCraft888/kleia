package main

import (
	"context"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/gateway"
)

// Redis absent, the gateway does not start: its jobs have nowhere to live.
func TestTheGatewayRefusesToStartWithoutRedis(t *testing.T) {
	cfg, err := gateway.LoadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	cfg.UploadDir = t.TempDir()
	if _, _, err := jobStores(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "KLEIA_TOOLKIT_REDIS_URL") {
		t.Errorf("started without Redis: %v", err)
	}
}

func TestTheUpstreamsFollowTheEnvironment(t *testing.T) {
	cfg := gateway.Config{DoclingURL: "http://docling:5001", PandocURL: "http://pandoc:3030"}
	up, err := upstreams(cfg)
	if err != nil || up.Documents == nil || up.Books == nil || up.Embedder != nil {
		t.Errorf("upstreams %+v, %v", up, err)
	}
}

// speaches configured, the gateway transcribes on its model, the toolkit's
// by default.
func TestTheTranscriptionUpstreamFollowsTheEnvironment(t *testing.T) {
	up, err := upstreams(gateway.Config{SpeachesURL: "http://speaches:8000"})
	if err != nil || up.Transcriber == nil || up.TranscriptionModel != "" {
		t.Errorf("upstreams %+v, %v", up, err)
	}
	up, err = upstreams(gateway.Config{SpeachesURL: "http://speaches:8000", TranscriptionModel: "large-v3"})
	if err != nil || up.TranscriptionModel != "large-v3" {
		t.Errorf("upstreams %+v, %v", up, err)
	}
	if up, _ := upstreams(gateway.Config{}); up.Transcriber != nil {
		t.Error("a transcriber without speaches")
	}
}
