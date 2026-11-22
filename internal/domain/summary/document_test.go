package summary_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/domain/summary"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

func TestChunks(t *testing.T) {
	if got := summary.Chunks("a\nb\nc\n", 4); fmt.Sprint(got) != fmt.Sprint([]string{"a\nb\n", "c\n"}) {
		t.Errorf("lines: %q", got)
	}
	// A line longer than a chunk is cut on a character boundary.
	if got := summary.Chunks("ééé", 3); fmt.Sprint(got) != fmt.Sprint([]string{"é", "é", "é"}) {
		t.Errorf("long line: %q", got)
	}
	if got := summary.Chunks("", 4); len(got) != 0 {
		t.Errorf("empty: %q", got)
	}
	if summary.ChunkBytesFor(0) != summary.DefaultChunkBytes || summary.ChunkBytesFor(1536) != 2048 || summary.ChunkBytesFor(10) != 1024 {
		t.Errorf("chunk sizes %d %d %d", summary.ChunkBytesFor(0), summary.ChunkBytesFor(1536), summary.ChunkBytesFor(10))
	}
	big := summary.DefaultChunkBytes
	if summary.Steps(1, big) != 1 || summary.Steps(3, big) != 4 || summary.Steps(0, big) != 0 {
		t.Error("steps")
	}
	// Small calls take two summaries each: 5 → 2 calls (one carried) → 3 →
	// 1 call (one carried) → 2 → 1 call.
	if got := summary.Steps(5, 2048); got != 5+2+1+1 {
		t.Errorf("hierarchical steps %d", got)
	}
}

func TestEstimateDocument(t *testing.T) {
	one := summary.EstimateDocument(strings.Repeat("x", 4000), 8000)
	if one.Chunks != 1 || one.Steps != 1 || one.InputTokens < 1000 || one.OutputTokens <= 0 {
		t.Errorf("one chunk: %+v", one)
	}
	many := summary.EstimateDocument(strings.Repeat("x\n", 6000), 2048)
	if many.Chunks != len(summary.DocumentChunks(strings.Repeat("x\n", 6000), 2048)) || many.Steps != summary.Steps(many.Chunks, 2048) ||
		many.InputTokens <= one.InputTokens || many.OutputTokens != many.Steps*one.OutputTokens {
		t.Errorf("many chunks: %+v", many)
	}
}

// Many chunks and a small window: the reduce goes level after level, every
// call's text fits the chunk size, and the progress counts every call.
func TestSummarizeDocumentHierarchically(t *testing.T) {
	const size = 2048
	text := strings.Repeat(strings.Repeat("y", 99)+"\n", 200) // 20,000 bytes
	chunks := summary.DocumentChunks(text, size)
	steps := summary.Steps(len(chunks), size)
	turns := make([]llmtest.Turn, steps)
	for i := range turns {
		// Long answers: the reduce must cut them to fit.
		turns[i] = llmtest.Text(strings.Repeat("s", 1500))
	}
	llm := llmtest.New(turns...)
	var last [2]int
	doc, err := summary.SummarizeDocument(context.Background(), llm, summary.DocumentRequest{
		Name: "big.log", Text: text, ChunkBytes: size,
		Progress: func(done, total int) { last = [2]int{done, total} },
	})
	if err != nil || doc.Chunks != len(chunks) || len(chunks) < 8 {
		t.Fatalf("doc %d chunks, %v", doc.Chunks, err)
	}
	reqs := llm.Requests()
	if len(reqs) <= len(chunks)+1 || len(doc.Calls) != len(reqs) || last != [2]int{len(reqs), len(reqs)} {
		t.Errorf("%d calls for %d chunks, progress %v", len(reqs), len(chunks), last)
	}
	for i, req := range reqs {
		if n := len(req.Messages[0].Parts[0].(ports.TextPart).Text); n > size {
			t.Errorf("call %d: %d bytes, over %d", i, n, size)
		}
	}
}

func TestSummarizeDocument(t *testing.T) {
	llm := llmtest.New(llmtest.Text("first"), llmtest.Text("second"), llmtest.Text(" both "))
	var steps []string
	doc, err := summary.SummarizeDocument(context.Background(), llm, summary.DocumentRequest{
		Model: "m", Name: "log.txt", Text: strings.Repeat("a", 100) + "\n" + strings.Repeat("b", 100) + "\n", ChunkBytes: 300,
		Progress: func(done, total int) { steps = append(steps, fmt.Sprintf("%d/%d", done, total)) },
	})
	if err != nil || doc.Text != "both" || doc.Chunks != 2 || len(doc.Calls) != 3 {
		t.Fatalf("doc %+v, %v", doc, err)
	}
	if strings.Join(steps, " ") != "0/3 1/3 2/3 3/3" {
		t.Errorf("progress %v", steps)
	}
	reqs := llm.Requests()
	for i, req := range reqs {
		if req.Model != "m" || req.Messages[0].Origin != ports.OriginUser || req.System == "" {
			t.Errorf("request %d: %+v", i, req)
		}
	}
	first := reqs[0].Messages[0].Parts[0].(ports.TextPart).Text
	last := reqs[2].Messages[0].Parts[0].(ports.TextPart).Text
	if !strings.HasSuffix(first, strings.Repeat("a", 100)+"\n") || !strings.Contains(first, "Part 1 of 2") || !strings.Contains(last, "first") || !strings.Contains(last, "second") {
		t.Errorf("first %q, last %q", first, last)
	}

	// One chunk: no combining call.
	doc, err = summary.SummarizeDocument(context.Background(), llmtest.New(llmtest.Text("short")), summary.DocumentRequest{Text: "a"})
	if err != nil || doc.Text != "short" || doc.Chunks != 1 || len(doc.Calls) != 1 {
		t.Errorf("one chunk: %+v, %v", doc, err)
	}
}

func TestSummarizeDocumentFailures(t *testing.T) {
	ctx := context.Background()
	if _, err := summary.SummarizeDocument(ctx, nil, summary.DocumentRequest{}); err == nil {
		t.Error("no LLM")
	}
	boom := errors.New("boom")
	for name, llm := range map[string]*llmtest.LLM{
		"refused":       llmtest.New(llmtest.Refuse(boom)),
		"failed stream": llmtest.New(llmtest.Fail(boom, false)),
		"empty":         llmtest.New(llmtest.Text("  ")),
	} {
		if _, err := summary.SummarizeDocument(ctx, llm, summary.DocumentRequest{Text: "a"}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// The combining call fails: the calls made are still returned.
	doc, err := summary.SummarizeDocument(ctx, llmtest.New(llmtest.Text("a"), llmtest.Text("b"), llmtest.Refuse(boom)),
		summary.DocumentRequest{Text: strings.Repeat("a", 100) + "\n" + strings.Repeat("b", 100) + "\n", ChunkBytes: 300})
	if err == nil || len(doc.Calls) != 2 {
		t.Errorf("reduce: %+v, %v", doc, err)
	}
	// A failed call whose stream gave its usage is billed.
	partial := llmtest.Turn{Events: []ports.Event{ports.Done{Usage: ports.Usage{InputTokens: 3, OutputTokens: 1}}, ports.Failure{Err: boom}}}
	if doc, err := summary.SummarizeDocument(ctx, llmtest.New(partial), summary.DocumentRequest{Text: "a"}); err == nil || len(doc.Calls) != 1 {
		t.Errorf("partial: %+v, %v", doc, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := summary.SummarizeDocument(cancelled, llmtest.New(llmtest.Hang()), summary.DocumentRequest{Text: "a"}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}
