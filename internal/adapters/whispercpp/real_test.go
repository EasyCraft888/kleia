//go:build whisperreal

package whispercpp_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/whispercpp"
	"github.com/easycraft/kleia/internal/ports"
)

// TestRealRuntime downloads the pinned runtime and model (the network, a
// gigabyte: @network) and transcribes the file named by KLEIA_REAL_AUDIO. Run
// it with -tags whisperreal once tools/pinwhisper has filled the pins.
func TestRealRuntime(t *testing.T) {
	audio := os.Getenv("KLEIA_REAL_AUDIO")
	if audio == "" {
		t.Skip("KLEIA_REAL_AUDIO names no file")
	}
	tr := whispercpp.New(whispercpp.Options{
		Root: t.TempDir(), ModelsDir: t.TempDir(),
		Settings: func() ports.TranscriptionSettings { return ports.TranscriptionSettings{ModelSize: "base"} },
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	if err := tr.Download(ctx, nil); err != nil {
		t.Skipf("the pins are not filled in yet, or the network is down: %v", err)
	}
	data, err := os.ReadFile(audio) //nolint:gosec // the file the developer names
	if err != nil {
		t.Fatal(err)
	}
	got, err := tr.Transcribe(ctx, ports.TranscribeRequest{Data: data}, nil)
	if err != nil || len(got.Segments) == 0 {
		t.Fatalf("%+v %v", got, err)
	}
}
