// Command llamacheck checks the llama-server embedded in a build (E16-9):
// it is the smallest program that embeds the runtime of its target, so it
// cross-compiles to the six targets without the desktop toolchain.
//
//	llamacheck -info                    prints the embedded manifest
//	llamacheck -model granite.gguf      installs the runtime, starts the
//	                                    server and embeds two sentences
//	llamacheck -models DIR              the same with the pinned default
//	                                    model, downloaded into DIR if needed
//
// It never ships; CI runs it on each available system.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/adapters/embedmodel"
	"github.com/easycraft/kleia/internal/adapters/llamaserver"
	"github.com/easycraft/kleia/internal/adapters/procsup"
)

func main() {
	// The executable supervises the server it starts, as Kleia does.
	procsup.RunSupervisorIfAsked()
	info := flag.Bool("info", false, "print the embedded manifest and exit")
	model := flag.String("model", "", "GGUF embedding model to run")
	models := flag.String("models", "", "folder where the pinned default model is downloaded and kept")
	dir := flag.String("dir", "", "folder of the extracted runtime (default: a temporary folder)")
	flag.Parse()
	if *models != "" && *model == "" {
		path, err := embedmodel.New(*models, nil).Ensure(context.Background(), embedmodel.Granite, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, "llamacheck:", err)
			os.Exit(1)
		}
		*model = path
	}
	if err := run(*info, *model, *dir); err != nil {
		fmt.Fprintln(os.Stderr, err) // already prefixed
		os.Exit(1)
	}
}

func run(info bool, model, dir string) error {
	m, err := llamaserver.ReadManifest(llamaserver.Payload())
	if err != nil {
		return fmt.Errorf("llamacheck: %w", err)
	}
	if info {
		out, _ := json.MarshalIndent(m, "", "  ")
		fmt.Println(string(out))
		return nil
	}
	if model == "" {
		return errors.New("-model or -models is required")
	}
	if dir == "" {
		tmp, err := os.MkdirTemp("", "llamacheck-")
		if err != nil {
			return fmt.Errorf("llamacheck: %w", err)
		}
		defer func() { _ = os.RemoveAll(tmp) }()
		dir = tmp
	}
	start := time.Now()
	exe, err := llamaserver.Install(llamaserver.Payload(), filepath.Join(dir, "runtime"))
	if err != nil {
		return fmt.Errorf("llamacheck: %w", err)
	}
	fmt.Printf("%s %s: extracted in %s\n", m.Target, m.Build, time.Since(start).Round(time.Millisecond))
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("llamacheck: %w", err)
	}
	s := llamaserver.New(llamaserver.Options{
		Executable: func() (string, error) { return exe, nil },
		Args:       []string{"--model", model, "--ctx-size", "8192", "--batch-size", "2048", "--ubatch-size", "2048"},
		Supervisor: self,
	})
	defer func() { _ = s.Close() }()
	start = time.Now()
	ep, release, err := s.Acquire(context.Background())
	if err != nil {
		return fmt.Errorf("llamacheck: %w", err)
	}
	defer release()
	fmt.Printf("ready in %s\n", time.Since(start).Round(time.Millisecond))
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, ep.BaseURL+"/v1/embeddings",
		strings.NewReader(`{"input":["Le comité se réunit lundi","The committee meets on Monday"]}`))
	if err != nil {
		return fmt.Errorf("llamacheck: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+ep.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("llamacheck: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return fmt.Errorf("llamacheck: %w", err)
	}
	if resp.StatusCode != http.StatusOK || len(out.Data) != 2 || len(out.Data[0].Embedding) == 0 {
		return fmt.Errorf("embedding: status %d, %d vectors", resp.StatusCode, len(out.Data))
	}
	fmt.Printf("2 sentences embedded, %d dimensions\n", len(out.Data[0].Embedding))
	return nil
}
