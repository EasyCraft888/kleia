//go:build llamareal

package llamaserver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/llamaserver"
)

// TestRealServer runs the embedded llama-server of this build (task
// llama:fetch first) with the model of KLEIA_TEST_MODEL: it must start and
// answer an embedding request. Run with -tags llamareal; never in the
// default suite.
func TestRealServer(t *testing.T) {
	model := os.Getenv("KLEIA_TEST_MODEL")
	if model == "" {
		t.Skip("KLEIA_TEST_MODEL names no GGUF model")
	}
	root := t.TempDir()
	start := time.Now()
	exe, err := llamaserver.Install(llamaserver.Payload(), filepath.Join(root, "runtime"))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("extracted in %s", time.Since(start))
	self, _ := os.Executable()
	s := llamaserver.New(llamaserver.Options{
		Executable: func() (string, error) { return exe, nil },
		Args:       []string{"--model", model},
		Supervisor: supervisorFor(self),
	})
	defer func() { _ = s.Close() }()
	start = time.Now()
	ep, release, err := s.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	t.Logf("cold start (process + model load + /health) in %s", time.Since(start))

	for _, batch := range [][]string{{"Quarterly budget review"}, {
		"Le comité se réunit lundi", "The committee meets on Monday", "Holiday photos from Lyon",
		"Facture d'électricité de novembre", "Electricity bill for November", "Notes de la réunion budget",
		"Meeting notes about the budget", "Recette de la tarte aux pommes",
	}} {
		start = time.Now()
		body, _ := json.Marshal(map[string]any{"input": batch})
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, ep.BaseURL+"/v1/embeddings", strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer "+ep.APIKey)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			Data []struct {
				Embedding []float32 `json:"embedding"`
			} `json:"data"`
		}
		err = json.NewDecoder(resp.Body).Decode(&out)
		_ = resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK || len(out.Data) != len(batch) {
			t.Fatalf("status %d, %d vectors, %v", resp.StatusCode, len(out.Data), err)
		}
		t.Logf("%d texts embedded in %s, %d dimensions", len(batch), time.Since(start), len(out.Data[0].Embedding))
	}
}
