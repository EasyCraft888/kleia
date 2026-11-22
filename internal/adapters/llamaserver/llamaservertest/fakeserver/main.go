// Command fakeserver stands in for llama-server in the tests: same flags,
// same /health and /v1/embeddings, vectors of the fake embedder
// (embeddertest). It is never shipped.
//
// It refuses to start without --host 127.0.0.1, --offline and --embeddings,
// so the tests check the command line Kleia builds. Its behaviour is set by
// the environment:
//
//	FAKE_LOAD_DELAY   time before /health answers 200 (503 before), e.g. 200ms
//	FAKE_DIMS         size of the vectors (64)
//	FAKE_PID_FILE     file where it writes its pid
//	FAKE_ARGS_FILE    file where it writes its arguments, one per line
//	FAKE_INPUTS_FILE  file where it appends every text it embeds, one per line
//	FAKE_CRASH_AFTER  exits with status 3 after this many embedding requests
//	FAKE_EXIT         exits at once with this status, before listening
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

func main() {
	if code := os.Getenv("FAKE_EXIT"); code != "" {
		n, _ := strconv.Atoi(code)
		fmt.Fprintln(os.Stderr, "fakeserver: asked to exit")
		os.Exit(n)
	}
	host := flag.String("host", "", "")
	port := flag.Int("port", 0, "")
	offline := flag.Bool("offline", false, "")
	embeddings := flag.Bool("embeddings", false, "")
	_ = flag.Bool("no-webui", false, "")
	_ = flag.String("model", "", "")
	_ = flag.String("m", "", "")
	_ = flag.String("pooling", "", "")
	_ = flag.Int("ctx-size", 0, "")
	_ = flag.Int("batch-size", 0, "")
	_ = flag.Int("ubatch-size", 0, "")
	_ = flag.Int("embd-normalize", 2, "")
	flag.Parse()
	if *host != "127.0.0.1" || !*offline || !*embeddings {
		fmt.Fprintln(os.Stderr, "fakeserver: needs --host 127.0.0.1 --offline --embeddings")
		os.Exit(2)
	}
	write("FAKE_PID_FILE", strconv.Itoa(os.Getpid()))
	write("FAKE_ARGS_FILE", strings.Join(os.Args[1:], "\n"))

	key := os.Getenv("LLAMA_API_KEY")
	dims := 64
	if d, err := strconv.Atoi(os.Getenv("FAKE_DIMS")); err == nil {
		dims = d
	}
	delay, _ := time.ParseDuration(os.Getenv("FAKE_LOAD_DELAY"))
	ready := time.Now().Add(delay)
	crashAfter, _ := strconv.Atoi(os.Getenv("FAKE_CRASH_AFTER"))

	var mu sync.Mutex
	requests := 0
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		if time.Now().Before(ready) {
			http.Error(w, `{"error":{"code":503,"message":"Loading model"}}`, http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("POST /v1/embeddings", func(w http.ResponseWriter, r *http.Request) {
		if key != "" && r.Header.Get("Authorization") != "Bearer "+key {
			http.Error(w, `{"error":{"code":401,"message":"Invalid API Key","type":"authentication_error"}}`, http.StatusUnauthorized)
			return
		}
		var req struct {
			Input json.RawMessage `json:"input"`
			Model string          `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":{"code":400,"message":"bad request"}}`, http.StatusBadRequest)
			return
		}
		var inputs []string
		if err := json.Unmarshal(req.Input, &inputs); err != nil {
			var one string
			if err := json.Unmarshal(req.Input, &one); err != nil {
				http.Error(w, `{"error":{"code":400,"message":"bad input"}}`, http.StatusBadRequest)
				return
			}
			inputs = []string{one}
		}
		appendLines("FAKE_INPUTS_FILE", inputs)
		type item struct {
			Object    string    `json:"object"`
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		}
		resp := struct {
			Object string `json:"object"`
			Model  string `json:"model"`
			Data   []item `json:"data"`
		}{Object: "list", Model: req.Model}
		for i, t := range inputs {
			resp.Data = append(resp.Data, item{Object: "embedding", Index: i, Embedding: embeddertest.Vector(t, dims)})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
		mu.Lock()
		requests++
		crash := crashAfter > 0 && requests >= crashAfter
		mu.Unlock()
		if crash {
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			go func() {
				time.Sleep(20 * time.Millisecond)
				os.Exit(3)
			}()
		}
	})
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", net.JoinHostPort(*host, strconv.Itoa(*port)))
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakeserver:", err)
		os.Exit(1)
	}
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	_ = srv.Serve(l)
}

func write(env, content string) {
	if p := os.Getenv(env); p != "" {
		_ = os.WriteFile(p, []byte(content), 0o600) //nolint:gosec // a test file named by the test
	}
}

func appendLines(env string, lines []string) {
	p := os.Getenv(env)
	if p == "" {
		return
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // a test file named by the test
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	for _, l := range lines {
		_, _ = fmt.Fprintln(f, l)
	}
}
