package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/cucumber/godog"
	"golang.org/x/text/encoding/charmap"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/domain/summary"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// Text steps (E17-9): text, code and data files through the interface's
// ChatService, on the world of the send steps; the summaries of a text over
// the budget are made by a scripted local model (llmtest), through the
// LLM port.

const (
	localProvider = "ollama"
	localModel    = "llama3.2"
)

// textContent is the bytes of a described text file.
func textContent(desc string) ([]byte, bool) {
	files := map[string]string{
		"plain text file": "Meeting notes\n- budget Q3\n",
		"Markdown file":   "# Q3\n\n- **budget** up\n",
		"Go source file":  "package main\n\nfunc main() {\n\tprintln(\"kleia\")\n}\n",
		"CSV file":        "region,revenue\nnorth,120\nsouth,95\n",
		"TSV file":        "region\trevenue\nnorth\t120\n",
		"JSON file":       `{"model": "local", "budget": 200}` + "\n",
		"YAML file":       "services:\n  web:\n    image: nginx\n",
		"XML file":        "<?xml version=\"1.0\"?>\n<feed><title>Q3</title></feed>\n",
		"HTML page":       "<!doctype html>\n<html><body><script>alert(1)</script></body></html>\n",
		"log file":        "2026-11-22 10:00:01 INFO started\n2026-11-22 10:00:02 WARN slow disk\n",
		// No NUL, valid UTF-8, but one control character in two.
		"text full of control characters":  "a\x01b\x02c\x03d\x04e\x05",
		"UTF-16 byte order mark then NULs": "\xff\xfe\x00\x00\x00\x00a\x00",
	}
	if text, ok := files[desc]; ok {
		return []byte(text), true
	}
	var n int
	if _, err := fmt.Sscanf(desc, "%d numbered lines", &n); err == nil && strings.HasSuffix(desc, " numbered lines") {
		return []byte(numbered(n)), true
	}
	return megabytesOfText(desc)
}

// numbered is a text of n lines of 10 bytes: "line 0001\n"…
func numbered(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "line %04d\n", i)
	}
	return b.String()
}

// encode writes a text in an encoding of the scenarios.
func encode(text, encoding string) ([]byte, error) {
	utf16Bytes := func(bigEndian bool) []byte {
		out := []byte{0xff, 0xfe}
		if bigEndian {
			out = []byte{0xfe, 0xff}
		}
		for _, u := range utf16.Encode([]rune(text)) {
			hi, lo := byte(u>>8), byte(u)
			if bigEndian {
				out = append(out, hi, lo)
			} else {
				out = append(out, lo, hi)
			}
		}
		return out
	}
	switch encoding {
	case "", "UTF-8":
		return []byte(text), nil
	case "UTF-8 with a BOM":
		return append([]byte("\xef\xbb\xbf"), text...), nil
	case "UTF-16 LE with BOM":
		return utf16Bytes(false), nil
	case "UTF-16 BE with BOM":
		return utf16Bytes(true), nil
	case "Windows-1252":
		s, err := charmap.Windows1252.NewEncoder().String(text)
		return []byte(s), err
	}
	return nil, fmt.Errorf("unknown encoding %q", encoding)
}

// textModels are the models of the text scenarios: the selected one, and a
// local one when configured.
type textModels struct {
	main  ports.LLM
	local *llmtest.LLM
}

func (m textModels) LLM(provider, _ string) (ports.LLM, error) {
	if provider == localProvider && m.local != nil {
		return m.local, nil
	}
	return m.main, nil
}

func (m textModels) Available() []session.ModelInfo {
	out := fixedModels{}.Available()
	if m.local != nil {
		out = append(out, session.ModelInfo{Model: session.Model{Provider: localProvider, Model: localModel}, Local: true})
	}
	return out
}

func (textModels) Discover(context.Context, session.Model) {}
func (textModels) Default() (session.Model, bool) {
	return fixedModels{}.Default()
}

func (w *sendWorld) models() session.Models {
	return textModels{main: w.model(), local: w.local}
}

// textUsage prices and records the model calls: a price per million tokens
// for one model, free for the local one.
type textUsage struct {
	mu      sync.Mutex
	model   string
	in, out float64
	records []usageRecord
}

type usageRecord struct {
	conv  ports.ConversationID
	model string
	usage ports.Usage
}

func (u *textUsage) Price(provider, model string, use ports.Usage) (float64, bool, bool) {
	if provider == localProvider {
		return 0, false, true
	}
	if model != u.model {
		return 0, false, false
	}
	return (float64(use.InputTokens)*u.in + float64(use.OutputTokens)*u.out) / 1e6, true, false
}

func (u *textUsage) Record(_ context.Context, conv ports.ConversationID, _, model string, use ports.Usage) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.records = append(u.records, usageRecord{conv: conv, model: model, usage: use})
	return nil
}

// block is a text attachment as the model reads it, written by hand.
func block(name, content string) string {
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return "<file name=\"" + name + "\">\n" + content + "</file>"
}

func truncatedBlock(name, head, marker string) string {
	return "<file name=\"" + name + "\" truncated=\"true\">\n" + head + marker + "\n</file>"
}

// readsTexts checks the texts of a user message: the text, then each
// attachment's block, on its own lines.
func readsTexts(parts []ports.Part, want ...string) error {
	got := make([]string, 0, len(parts))
	for _, p := range parts {
		t, ok := p.(ports.TextPart)
		if !ok {
			return fmt.Errorf("a %T reaches the model", p)
		}
		got = append(got, strings.TrimSpace(t.Text))
	}
	if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", want) {
		return fmt.Errorf("the model reads %q,\nwant %q", got, want)
	}
	return nil
}

func (w *sendWorld) reads(text string, blocks ...string) error {
	if w.sendErr != nil {
		return w.sendErr
	}
	parts, err := w.lastUserParts()
	if err != nil {
		return err
	}
	return readsTexts(parts, append([]string{text}, blocks...)...)
}

func (w *sendWorld) readsEarlier(text string, blocks ...string) error {
	if w.sendErr != nil {
		return w.sendErr
	}
	req, ok := w.llm.LastRequest()
	if !ok {
		return errors.New("the model received no request")
	}
	return readsTexts(req.Messages[0].Parts, append([]string{text}, blocks...)...)
}

// sendChoice sends one registered file with the user's choice for a text
// over the budget.
func (w *sendWorld) sendChoice(ctx context.Context, text, name, choice string) error {
	info, ok := w.registered[name]
	if !ok {
		return fmt.Errorf("%s is not registered", name)
	}
	overflow := map[string]string{"truncated": "truncate", "summarized": "summary"}[choice]
	return w.send(ctx, sendConv, text, []wails.AttachmentRef{{ID: info.ID, Name: name, Overflow: overflow}})
}

// summarize starts the summary of a file, and waits for its end; cancel
// stops it once the local model is called.
func (w *sendWorld) summarize(ctx context.Context, name string, cancel bool) error {
	if err := w.services(); err != nil {
		return err
	}
	info := w.registered[name]
	if err := w.chat.Summarize(ctx, string(sendConv), info.ID, name, false); err != nil {
		return err
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cancel && w.local != nil && len(w.local.Requests()) > 0 {
			if w.onRun != nil {
				if err := w.onRun(); err != nil {
					return err
				}
			} else {
				w.chat.CancelSummary(info.ID, name)
			}
			cancel = false
		}
		if _, ok := w.summaryEnd(); ok {
			return nil
		}
		time.Sleep(5 * time.Millisecond)
	}
	return errors.New("the summary did not end")
}

// summaryEnd is the last event of a summary that ended.
func (w *sendWorld) summaryEnd() (wails.SummaryProgress, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if n := len(w.summaries); n > 0 && w.summaries[n-1].State != wails.SummaryRunning {
		return w.summaries[n-1], true
	}
	return wails.SummaryProgress{}, false
}

// pushSummaries scripts the local model: one summary per chunk of the
// file, then the combined one.
func (w *sendWorld) pushSummaries(name, final string) {
	text := string(w.contents[name])
	if text == "" {
		text = numbered(1500)
	}
	n := summary.EstimateDocument(text, summary.ChunkBytesFor(w.local.Capabilities().ContextWindow)).Steps - 1
	for i := 1; i <= n; i++ {
		w.local.Push(llmtest.Text(fmt.Sprintf("Part %d: the server ran.", i)))
	}
	w.local.Push(llmtest.Text(final))
	w.lastSummary = final
}

func textSteps(sc *godog.ScenarioContext, world func() *sendWorld) {
	sc.Step(`^the user's disk holds the file "([^"]+)" with ((?:an? |binary )[^"]*|\d+ numbered lines)$`, func(name, desc string) error {
		return world().writeFile(name, desc)
	})
	sc.Step(`^the user's disk holds the file "([^"]+)" with the text "([^"]*)"(?: in (.+))?$`, func(name, text, encoding string) error {
		if runtime.GOOS == "windows" && strings.ContainsAny(name, `<>:"|?*`) {
			return godog.ErrSkip // a name Windows forbids
		}
		w := world()
		data, err := encode(text, encoding)
		if err != nil {
			return err
		}
		w.contents[name] = data
		return os.WriteFile(filepath.Join(w.disk, name), data, 0o600)
	})
	sc.Step(`^the interface receives the text attachment "([^"]+)", of media type "([^"]+)", with (\d+) lines$`, func(name, mediaType string, lines int) error {
		w := world()
		if w.regErr != nil {
			return w.regErr
		}
		if len(w.infos) != 1 {
			return fmt.Errorf("received %+v", w.infos)
		}
		got := w.infos[0]
		if got.Name != name || got.Kind != "text" || got.MediaType != mediaType || got.Lines != lines || got.Overflow != nil {
			return fmt.Errorf("received %+v", got)
		}
		return nil
	})
	sc.Step(`^the model reads "([^"]+)", then the content of "([^"]+)" between file delimiters$`, func(text, name string) error {
		w := world()
		return w.reads(text, block(name, string(w.contents[name])))
	})
	sc.Step(`^the model reads "([^"]+)", then "([^"]+)" between file delimiters holding "([^"]*)"$`, func(text, name, content string) error {
		return world().reads(text, block(name, content))
	})
	sc.Step(`^the model reads "([^"]+)", then the block:$`, func(text string, doc *godog.DocString) error {
		return world().reads(text, doc.Content)
	})
	sc.Step(`^the attachment settings allow (\d+) KB of text$`, func(kb int) {
		world().limits.MaxTextBytes = int64(kb) << 10
	})
	sc.Step(`^the interface receives "([^"]+)" over the text budget of (\d+) bytes, with (\d+) lines of which (\d+) fit$`, func(name string, limit int64, lines, kept int) error {
		w := world()
		if w.regErr != nil {
			return w.regErr
		}
		got := w.infos[0]
		size := int64(len(w.contents[name]))
		want := wails.TextOverflow{Size: size, Limit: limit, Lines: lines, KeptLines: kept}
		if got.Name != name || got.Lines != lines || got.Overflow == nil || *got.Overflow != want {
			return fmt.Errorf("received %+v (overflow %+v), want %+v", got, got.Overflow, want)
		}
		return nil
	})
	sc.Step(`^the user (?:sends|sent) "([^"]*)" with "([^"]+)" (truncated|summarized)$`, func(ctx context.Context, text, name, choice string) error {
		return world().sendChoice(ctx, text, name, choice)
	})
	sc.Step(`^the model reads( in the earlier message)? "([^"]+)", then the first (\d+) lines of "([^"]+)" and the marker "([^"]+)"$`,
		func(earlier, text string, n int, name, marker string) error {
			w := world()
			lines := strings.SplitAfter(string(w.contents[name]), "\n")
			want := truncatedBlock(name, strings.Join(lines[:n], ""), marker)
			if earlier != "" {
				return w.readsEarlier(text, want)
			}
			return w.reads(text, want)
		})
	sc.Step(`^the attachment "([^"]+)" of the conversation was sent truncated to (\d+) lines, of (\d+)$`, func(name string, kept, lines int) error {
		a, err := world().openedAttachment(name)
		if err != nil {
			return err
		}
		if a.Lines != lines || a.Derived == nil || *a.Derived != (wails.DerivedInfo{Mode: "truncated", Lines: kept}) {
			return fmt.Errorf("attachment %+v (derived %+v)", a, a.Derived)
		}
		return nil
	})
	sc.Step(`^the attachment "([^"]+)" of the conversation was sent summarized, from (\d+) chunks?$`, func(name string, chunks int) error {
		a, err := world().openedAttachment(name)
		if err != nil {
			return err
		}
		if a.Derived == nil || *a.Derived != (wails.DerivedInfo{Mode: "summary", Chunks: chunks}) {
			return fmt.Errorf("attachment %+v (derived %+v)", a, a.Derived)
		}
		return nil
	})
	sc.Step(`^the model has a context window of (\d+) tokens$`, func(tokens int) {
		world().llm.WithCapabilities(ports.Capabilities{Tools: true, ContextWindow: tokens})
	})
	sc.Step(`^a local model is configured(?:, that reads (\d+) KB per chunk)?$`, func(perChunk string) {
		w := world()
		window := 200_000
		if kb, err := strconv.Atoi(perChunk); err == nil {
			// summary.ChunkBytesFor: a third of the window, at 4 chars a token.
			window = kb << 10 * 3 / 4
		}
		w.local = llmtest.New().WithCapabilities(ports.Capabilities{ContextWindow: window})
		if w.usage == nil {
			w.usage = &textUsage{}
		}
	})
	sc.Step(`^the price grid prices "([^"]+)" at (\d+) per million input tokens and (\d+) per million output tokens$`, func(model string, in, out int) {
		world().usage = &textUsage{model: model, in: float64(in), out: float64(out)}
	})
	sc.Step(`^the interface asks for the estimate of summarizing "([^"]+)"$`, func(ctx context.Context, name string) error {
		w := world()
		if err := w.services(); err != nil {
			return err
		}
		w.estimate, w.estErr = w.chat.EstimateSummary(ctx, string(sendConv), w.registered[name].ID, name, false)
		return nil
	})
	sc.Step(`^the estimate names the local model, with (\d+) chunks? in (\d+) steps?, at least (\d+) input tokens, free$`, func(chunks, steps, tokens int) error {
		w := world()
		e := w.estimate
		if w.estErr != nil {
			return w.estErr
		}
		if e.Provider != localProvider || e.Model != localModel || !e.Local || e.Chunks != chunks || e.Steps != steps ||
			e.InputTokens < tokens || e.Cost != 0 || !e.Priced || e.OutputTokens <= 0 {
			return fmt.Errorf("estimate %+v", e)
		}
		return nil
	})
	sc.Step(`^the estimate names the model "([^"]+)", with a cost above zero$`, func(model string) error {
		w := world()
		e := w.estimate
		if w.estErr != nil {
			return w.estErr
		}
		if e.Model != model || e.Local || !e.Priced || e.Cost <= 0 || e.Currency == "" {
			return fmt.Errorf("estimate %+v", e)
		}
		return nil
	})
	sc.Step(`^the local model summarizes each part, then combines them into "([^"]+)"$`, func(final string) {
		w := world()
		w.pushSummaries("big.log", final)
	})
	sc.Step(`^the local model summarizes the text as "([^"]+)"$`, func(text string) {
		w := world()
		w.local.Push(llmtest.Text(text))
		w.lastSummary = text
	})
	sc.Step(`^the local model hangs on the first part$`, func() {
		world().local.Push(llmtest.Hang())
	})
	sc.Step(`^the user summarizes "([^"]+)"( and cancels it once it runs)?$`, func(ctx context.Context, name, cancel string) error {
		return world().summarize(ctx, name, cancel != "")
	})
	sc.Step(`^the user summarizes "([^"]+)" and removes it from the composer once it runs$`, func(ctx context.Context, name string) error {
		w := world()
		w.onRun = func() error { return w.chat.RemoveAttachment(ctx, w.registered[name].ID, name) }
		return w.summarize(ctx, name, true)
	})
	sc.Step(`^the user registers "([^"]+)" again and summarizes it$`, func(ctx context.Context, name string) error {
		w := world()
		if err := w.registerPaths(ctx, name); err != nil {
			return err
		}
		if w.regErr != nil {
			return w.regErr
		}
		w.summaries = nil
		return w.summarize(ctx, name, false)
	})
	sc.Step(`^the attachment "([^"]+)" just registered is summarized, from (\d+) chunks?$`, func(name string, chunks int) error {
		end, ok := world().summaryEnd()
		if !ok || end.State != wails.SummaryDone || end.Name != name || end.Derived == nil || end.Derived.Chunks != chunks {
			return fmt.Errorf("end %+v", end)
		}
		return nil
	})
	sc.Step(`^the user summarized "([^"]+)"(?: and sent "([^"]*)" with it summarized)?$`, func(ctx context.Context, name, text string) error {
		w := world()
		if err := w.summarize(ctx, name, false); err != nil {
			return err
		}
		if end, _ := w.summaryEnd(); end.State != wails.SummaryDone {
			return fmt.Errorf("summary %+v", end)
		}
		if text == "" {
			return nil
		}
		if err := w.sendChoice(ctx, text, name, "summarized"); err != nil {
			return err
		}
		return w.sendErr
	})
	sc.Step(`^the interface is told the summary of "([^"]+)" made progress (.+), then done from (\d+) chunks$`, func(name, steps string, chunks int) error {
		w := world()
		w.mu.Lock()
		defer w.mu.Unlock()
		var got []string
		for _, p := range w.summaries {
			if p.Name != name || p.ID != w.registered[name].ID {
				return fmt.Errorf("event %+v", p)
			}
			if p.State == wails.SummaryRunning {
				got = append(got, fmt.Sprintf("%d/%d", p.Done, p.Total))
			}
		}
		if strings.Join(got, ", ") != steps {
			return fmt.Errorf("progress %v, want %s", got, steps)
		}
		last := w.summaries[len(w.summaries)-1]
		if last.State != wails.SummaryDone || last.Derived == nil || *last.Derived != (wails.DerivedInfo{Mode: "summary", Chunks: chunks}) {
			return fmt.Errorf("end %+v (derived %+v, error %+v)", last, last.Derived, last.Error)
		}
		return nil
	})
	sc.Step(`^the interface is told the summary of "([^"]+)" was cancelled$`, func(name string) error {
		end, ok := world().summaryEnd()
		if !ok || end.State != wails.SummaryCancelled || end.Name != name {
			return fmt.Errorf("end %+v", end)
		}
		return nil
	})
	sc.Step(`^the local model was called (\d+) times?(?:, with the parts of "([^"]+)" as the user's content, each call within \d+ KB)?$`, func(n int, name string) error {
		w := world()
		reqs := w.local.Requests()
		if len(reqs) != n {
			return fmt.Errorf("the local model was called %d times", len(reqs))
		}
		if name == "" {
			return nil
		}
		text := string(w.contents[name])
		size := summary.ChunkBytesFor(w.local.Capabilities().ContextWindow)
		chunks := summary.DocumentChunks(text, size)
		for i, req := range reqs {
			if req.Model != localModel || len(req.Messages) != 1 || req.Messages[0].Role != ports.RoleUser || req.Messages[0].Origin != ports.OriginUser {
				return fmt.Errorf("request %d: %+v", i, req)
			}
			t, _ := req.Messages[0].Parts[0].(ports.TextPart)
			if len(t.Text) > size {
				return fmt.Errorf("request %d: %d bytes, over %d", i, len(t.Text), size)
			}
			if i < len(chunks) && !strings.HasSuffix(t.Text, chunks[i]) {
				return fmt.Errorf("request %d does not hold part %d", i, i+1)
			}
		}
		return nil
	})
	sc.Step(`^the usage of the (\d+) summarizing calls is recorded for the conversation$`, func(n int) error {
		u := world().usage
		u.mu.Lock()
		defer u.mu.Unlock()
		if len(u.records) != n {
			return fmt.Errorf("recorded %+v", u.records)
		}
		for _, r := range u.records {
			if r.conv != sendConv || r.model != localModel || r.usage.InputTokens == 0 {
				return fmt.Errorf("recorded %+v", r)
			}
		}
		return nil
	})
	sc.Step(`^the interface opens the conversation$`, func(ctx context.Context) error {
		w := world()
		if err := w.services(); err != nil {
			return err
		}
		var err error
		w.opened, err = w.chat.Open(ctx, string(sendConv))
		return err
	})
	sc.Step(`^the summary of "([^"]+)" and the blob of "([^"]+)" were stored 2 hours ago$`, func(_, name string) error {
		w := world()
		at := time.Now().Add(-2 * time.Hour)
		for _, id := range []string{w.summaryID(), w.registered[name].ID} {
			if err := os.Chtimes(w.blobPath(id), at, at); err != nil {
				return err
			}
		}
		return nil
	})
	sc.Step(`^the summary of "([^"]+)" is (still stored|gone)$`, func(ctx context.Context, _, state string) error {
		w := world()
		id := w.summaryID()
		if id == "" {
			return errors.New("no summary was made")
		}
		ok, err := w.stored(ctx, id)
		if err != nil {
			return err
		}
		if ok != (state == "still stored") {
			return fmt.Errorf("summary stored: %v", ok)
		}
		return nil
	})
	sc.Step(`^the model reads in the earlier message "([^"]+)", then the summary "([^"]+)" of "([^"]+)" from (\d+) chunks?$`, func(text, sum, name string, chunks int) error {
		noun := "chunks"
		if chunks == 1 {
			noun = "chunk"
		}
		return world().readsEarlier(text, fmt.Sprintf("<file name=%q summarized=\"true\">\n[Summary of %s, made from %d %s; the full text is not shown]\n%s\n</file>",
			name, name, chunks, noun, sum))
	})
}

// summaryID is the blob of the summary the local model made: its answer,
// content-addressed.
func (w *sendWorld) summaryID() string {
	if w.lastSummary == "" {
		return ""
	}
	return sha([]byte(w.lastSummary))
}

// Acquire and Release: these doubles hold nothing.
func (textModels) Acquire(context.Context, ports.ConversationID, string) error { return nil }
func (textModels) Release(context.Context, ports.ConversationID, string) error { return nil }
