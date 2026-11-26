package docvision_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/docvision"
	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/providers/anthropic"
	"github.com/easycraft/kleia/internal/modules/providers/cassette"
	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// The secret of the tests: it must never reach a log line.
const apiKey = "sk-test-secret-key"

var clock = time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)

type secrets struct{}

func (secrets) Get(context.Context, ports.SecretRef) (string, error) { return apiKey, nil }

// transport replays a hand-written cassette and keeps the request body.
type transport struct {
	cassette.Transport
	mu   sync.Mutex
	body []byte
	n    int
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	t.body, t.n = body, t.n+1
	t.mu.Unlock()
	return t.Transport.RoundTrip(req)
}

// request is the JSON body the provider was sent.
func (t *transport) request(tb testing.TB) map[string]any {
	tb.Helper()
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.n != 1 {
		tb.Fatalf("the provider was asked %d times, want once", t.n)
	}
	var out map[string]any
	if err := json.Unmarshal(t.body, &out); err != nil {
		tb.Fatal(err)
	}
	return out
}

func replay(name string) *transport {
	return &transport{Transport: cassette.Transport{Path: filepath.Join("testdata", "handwritten", name+".cassette")}}
}

func anthropicLLM(t *testing.T, tr *transport, model string) ports.LLM {
	t.Helper()
	a, err := anthropic.New(secrets{}, anthropic.Config{
		APIKey: "provider/anthropic", Model: model, HTTPClient: &http.Client{Transport: tr},
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func openaiLLM(t *testing.T, tr *transport, baseURL, model string, key ports.SecretRef) ports.LLM {
	t.Helper()
	caps := ports.Capabilities{Images: true, PDF: true, MaxImageBytes: 20 << 20, MaxPDFBytes: 32 << 20}
	a, err := openai.New(secrets{}, openai.Config{
		BaseURL: baseURL, APIKey: key, Model: model, Capabilities: &caps, HTTPClient: &http.Client{Transport: tr},
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func settings() ports.Settings {
	return ports.Settings{
		Providers: []ports.ProviderConfig{
			{ID: "anthropic", Kind: "anthropic", APIKey: "provider/anthropic"},
			{ID: "openai", Kind: "openai", BaseURL: "https://api.openai.com/v1", APIKey: "provider/openai"},
			{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1", Local: true},
		},
		Pricing: []ports.PriceRule{
			{Provider: "anthropic", Model: "claude-sonnet-4-5", InputPerM: 3, OutputPerM: 15},
			{Provider: "openai", Model: "gpt-4o", InputPerM: 2.5, OutputPerM: 10},
		},
	}
}

type ledger struct {
	mu      sync.Mutex
	records []ports.UsageRecord
	fail    error
}

func (l *ledger) RecordUsage(_ context.Context, r ports.UsageRecord) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.records = append(l.records, r)
	return l.fail
}

func (l *ledger) UsageTotals(context.Context, ports.UsageQuery) ([]ports.UsageTotal, error) {
	return nil, nil
}

// logs captures the slog lines of a test.
type logs struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logs) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p) //nolint:wrapcheck // a bytes.Buffer
}

func (l *logs) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func captureLogs(t *testing.T) *logs {
	t.Helper()
	l := &logs{}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(l, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return l
}

// fixture is a module over one model of the settings.
type fixture struct {
	choice  ports.CapabilityChoice
	llm     ports.LLM
	llmErr  error
	ledger  *ledger
	timeout time.Duration
	settled func() ports.Settings
}

func (f *fixture) module() (func(context.Context, []byte, string) (ports.ExtractedText, error), func(ports.DocumentType) bool) {
	if f.ledger == nil {
		f.ledger = &ledger{}
	}
	if f.settled == nil {
		f.settled = settings
	}
	m := docvision.Module(docvision.Options{
		Config:   func() docvision.Config { return docvision.Config{CapabilityChoice: f.choice} },
		Settings: f.settled,
		LLM: func(string, string) (ports.LLM, error) {
			return f.llm, f.llmErr
		},
		Classify: catalog.FailureCode,
		Ledger:   f.ledger,
		Price: func(providerID, model string, u ports.Usage) (float64, bool) {
			return cost.Compute(f.settled(), providerID, model, u)
		},
		Now:     func() time.Time { return clock },
		Timeout: f.timeout,
	})
	if m.ID != "vision" {
		panic("the module id is " + m.ID)
	}
	return m.Extract, m.Supports
}

// content is the parts of the one user message sent.
func content(t *testing.T, body map[string]any) []any {
	t.Helper()
	for _, absent := range []string{"system", "tools", "temperature"} {
		if v, ok := body[absent]; ok {
			t.Errorf("the request sets %s: %v", absent, v)
		}
	}
	messages, _ := body["messages"].([]any)
	if len(messages) != 1 {
		t.Fatalf("the request holds %d messages, want one: %v", len(messages), body["messages"])
	}
	m, _ := messages[0].(map[string]any)
	if m["role"] != "user" {
		t.Errorf("the message is from %v, want the user", m["role"])
	}
	parts, _ := m["content"].([]any)
	if len(parts) != 2 {
		t.Fatalf("the message holds %d parts, want the document and the prompt: %v", len(parts), m["content"])
	}
	prompt, _ := parts[1].(map[string]any)
	if prompt["type"] != "text" || prompt["text"] != docvision.Prompt {
		t.Errorf("the second part is %v, want the transcription prompt", prompt)
	}
	return parts
}

func checkRecord(t *testing.T, l *ledger, provider, model string, local bool, in, out int, price float64) {
	t.Helper()
	if len(l.records) != 1 {
		t.Fatalf("the ledger holds %d records, want 1: %+v", len(l.records), l.records)
	}
	r := l.records[0]
	want := ports.UsageRecord{At: clock, Provider: provider, Model: model, Local: local, InputTokens: in, OutputTokens: out, Priced: true}
	got := r
	got.Cost = 0
	if got != want || math.Abs(r.Cost-price) > 1e-9 {
		t.Errorf("record %+v, want %+v costing %v", r, want, price)
	}
}

// An image to an Anthropic model is an image block before the prompt, the
// answer comes back as it streams, and the call is recorded.
func TestAnthropicImage(t *testing.T) {
	tr := replay("anthropic_image")
	f := &fixture{choice: ports.CapabilityChoice{Provider: "anthropic", Model: "claude-sonnet-4-5"}}
	f.llm = anthropicLLM(t, tr, "claude-sonnet-4-5")
	extract, _ := f.module()
	text, err := extract(context.Background(), []byte("png-bytes"), "image/png")
	if err != nil {
		t.Fatal(err)
	}
	if want := "# Invoice 2026-114\n\n| Item | Price |\n| --- | --- |\n| Consulting | 900 |"; text.Text != want || text.Module != "vision" {
		t.Errorf("text %q by %q, want %q by vision", text.Text, text.Module, want)
	}
	parts := content(t, tr.request(t))
	image, _ := parts[0].(map[string]any)
	source, _ := image["source"].(map[string]any)
	if image["type"] != "image" || source["media_type"] != "image/png" || source["data"] != "cG5nLWJ5dGVz" {
		t.Errorf("the first part is %v, want the image as it is", image)
	}
	checkRecord(t, f.ledger, "anthropic", "claude-sonnet-4-5", false, 1200, 300, 0.0081)
}

// A PDF to an Anthropic model is a document block, as it is.
func TestAnthropicPDF(t *testing.T) {
	tr := replay("anthropic_pdf")
	f := &fixture{choice: ports.CapabilityChoice{Provider: "anthropic", Model: "claude-sonnet-4-5"}}
	f.llm = anthropicLLM(t, tr, "claude-sonnet-4-5")
	extract, _ := f.module()
	text, err := extract(context.Background(), []byte("%PDF-1.7"), "application/pdf")
	if err != nil {
		t.Fatal(err)
	}
	if text.Text != "# Text of page 1" {
		t.Errorf("text %q", text.Text)
	}
	doc, _ := content(t, tr.request(t))[0].(map[string]any)
	source, _ := doc["source"].(map[string]any)
	if doc["type"] != "document" || source["media_type"] != "application/pdf" || source["data"] != "JVBERi0xLjc=" {
		t.Errorf("the first part is %v, want the PDF as it is", doc)
	}
	checkRecord(t, f.ledger, "anthropic", "claude-sonnet-4-5", false, 900, 40, 900*3/1e6+40*15/1e6)
}

// An image to an OpenAI model is an image_url part holding its data URL.
func TestOpenAIImage(t *testing.T) {
	tr := replay("openai_image")
	f := &fixture{choice: ports.CapabilityChoice{Provider: "openai", Model: "gpt-4o"}}
	f.llm = openaiLLM(t, tr, "https://api.openai.com/v1", "gpt-4o", "provider/openai")
	extract, _ := f.module()
	text, err := extract(context.Background(), []byte("jpeg-bytes"), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	if text.Text != "# Receipt\n\nTotal: 42" {
		t.Errorf("text %q", text.Text)
	}
	image, _ := content(t, tr.request(t))[0].(map[string]any)
	url, _ := image["image_url"].(map[string]any)
	if image["type"] != "image_url" || url["url"] != "data:image/jpeg;base64,anBlZy1ieXRlcw==" {
		t.Errorf("the first part is %v, want the image as a data URL", image)
	}
	checkRecord(t, f.ledger, "openai", "gpt-4o", false, 800, 12, 800*2.5/1e6+12*10/1e6)
}

// A local model's call is recorded as local, at no cost.
func TestLocalUsage(t *testing.T) {
	tr := replay("openai_image")
	f := &fixture{choice: ports.CapabilityChoice{Provider: "lmstudio", Model: "qwen2.5-vl-7b"}}
	f.llm = openaiLLM(t, tr, "http://localhost:1234/v1", "qwen2.5-vl-7b", "")
	extract, _ := f.module()
	if _, err := extract(context.Background(), []byte("png-bytes"), "image/png"); err != nil {
		t.Fatal(err)
	}
	checkRecord(t, f.ledger, "lmstudio", "qwen2.5-vl-7b", true, 800, 12, 0)
}

func wantCode(t *testing.T, err error, code errcode.Code, params map[string]string) {
	t.Helper()
	c, ok := errcode.As(err)
	if !ok {
		t.Fatalf("error %v without a code, want %s", err, code)
	}
	if c.Code != code || fmt.Sprint(c.Params) != fmt.Sprint(params) {
		t.Errorf("code %s %v, want %s %v", c.Code, c.Params, code, params)
	}
}

// wantLog checks the one failure line: the capability, the module, the
// provider and the code, never the content or the key.
func wantLog(t *testing.T, l *logs, provider string, code errcode.Code) {
	t.Helper()
	out := l.String()
	if n := strings.Count(out, "document analysis: module failed"); n != 1 {
		t.Fatalf("%d failure lines, want 1:\n%s", n, out)
	}
	for _, want := range []string{"capability=document_analysis", "module=vision", "provider=" + provider, "code=" + string(code)} {
		if !strings.Contains(out, want) {
			t.Errorf("the line lacks %s:\n%s", want, out)
		}
	}
	for _, secret := range []string{apiKey, "png-bytes", "hand-written failure", "Transcribe"} {
		if strings.Contains(out, secret) {
			t.Errorf("the line holds %q:\n%s", secret, out)
		}
	}
}

// An HTTP failure of a provider is classified as catalog.FailureCode
// does: a refused key is the provider unauthorized, anything else the
// provider unreachable; logged once, nothing recorded, never retried.
func TestProviderFailures(t *testing.T) {
	for _, provider := range []string{"anthropic", "openai"} {
		for _, status := range []int{401, 413, 429, 500} {
			t.Run(fmt.Sprintf("%s %d", provider, status), func(t *testing.T) {
				l := captureLogs(t)
				tr := replay(fmt.Sprintf("%s_%d", provider, status))
				f := &fixture{choice: ports.CapabilityChoice{Provider: provider, Model: "m"}}
				if provider == "anthropic" {
					f.llm = anthropicLLM(t, tr, "m")
				} else {
					f.llm = openaiLLM(t, tr, "https://api.openai.com/v1", "m", "provider/openai")
				}
				extract, _ := f.module()
				_, err := extract(context.Background(), []byte("png-bytes"), "image/png")
				code := errcode.SettingsProviderUnreachable
				if status == http.StatusUnauthorized {
					code = errcode.SettingsProviderUnauthorized
				}
				wantCode(t, err, code, map[string]string{"id": provider})
				if errors.Is(err, ports.ErrDocumentUnreadable) {
					t.Error("a provider failure is not an unreadable document")
				}
				tr.request(t)
				wantLog(t, l, provider, code)
				if len(f.ledger.records) != 0 {
					t.Errorf("records %+v", f.ledger.records)
				}
			})
		}
	}
}

// A failure that carries a code keeps it.
func TestCodedFailureKeepsItsCode(t *testing.T) {
	l := captureLogs(t)
	coded := errcode.New(errcode.SettingsProviderUnauthorized, "id", "openai")
	for name, turn := range map[string]llmtest.Turn{"refused": llmtest.Refuse(coded), "stream": llmtest.Fail(coded, false)} {
		f := &fixture{choice: ports.CapabilityChoice{Provider: "openai", Model: "gpt-4o"}, llm: llmtest.New(turn)}
		extract, _ := f.module()
		_, err := extract(context.Background(), []byte("png-bytes"), "image/png")
		if c, ok := errcode.As(err); !ok || c != coded {
			t.Errorf("%s: %v, want %v", name, err, coded)
		}
	}
	if n := strings.Count(l.String(), "code=settings.provider_unauthorized"); n != 2 {
		t.Errorf("%d lines, want 2:\n%s", n, l)
	}
}

// A PDF over the model's PDF limit is refused before anything is sent.
func TestPDFOverLimit(t *testing.T) {
	l := captureLogs(t)
	m := llmtest.New().WithCapabilities(ports.Capabilities{Images: true, PDF: true, MaxImageBytes: 5 << 20, MaxPDFBytes: 3 << 19})
	f := &fixture{choice: ports.CapabilityChoice{Provider: "anthropic", Model: "claude-sonnet-4-5"}, llm: m}
	extract, _ := f.module()
	_, err := extract(context.Background(), make([]byte, 2<<20), "application/pdf")
	wantCode(t, err, errcode.DocumentAnalysisTooLarge, map[string]string{"limit": "1.5", "unit": "mib"})
	if !errors.Is(err, ports.ErrDocumentUnreadable) {
		t.Errorf("%v is not an unreadable document", err)
	}
	if n := len(m.Requests()); n != 0 {
		t.Errorf("the model was asked %d times", n)
	}
	wantLog(t, l, "anthropic", errcode.DocumentAnalysisTooLarge)
}

// A model that does not answer in time is the provider unreachable.
func TestTimeout(t *testing.T) {
	l := captureLogs(t)
	f := &fixture{
		choice:  ports.CapabilityChoice{Provider: "openai", Model: "gpt-4o"},
		llm:     llmtest.New(llmtest.Hang(ports.TextDelta{Text: "# Par"})),
		timeout: 20 * time.Millisecond,
	}
	extract, _ := f.module()
	_, err := extract(context.Background(), []byte("png-bytes"), "image/png")
	wantCode(t, err, errcode.SettingsProviderUnreachable, map[string]string{"id": "openai"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v is not the deadline", err)
	}
	wantLog(t, l, "openai", errcode.SettingsProviderUnreachable)
}

// A cancellation is the context's error, uncoded, and is not logged.
func TestCancellation(t *testing.T) {
	l := captureLogs(t)
	m := llmtest.New(llmtest.Hang())
	f := &fixture{choice: ports.CapabilityChoice{Provider: "openai", Model: "gpt-4o"}, llm: m}
	extract, _ := f.module()
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for len(m.Requests()) == 0 {
			time.Sleep(time.Millisecond)
		}
		cancel()
	}()
	_, err := extract(ctx, []byte("png-bytes"), "image/png")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("%v, want the cancellation", err)
	}
	if _, ok := errcode.As(err); ok {
		t.Errorf("%v carries a code", err)
	}
	if out := l.String(); out != "" {
		t.Errorf("a cancellation is logged:\n%s", out)
	}
	if len(f.ledger.records) != 0 {
		t.Errorf("records %+v", f.ledger.records)
	}
}

// With no model chosen, the module takes images and PDFs, and is not
// configured; it never takes the other types.
func TestNotConfigured(t *testing.T) {
	l := captureLogs(t)
	f := &fixture{}
	extract, supports := f.module()
	for typ, want := range map[ports.DocumentType]bool{
		ports.DocumentImage: true, ports.DocumentPDF: true, ports.DocumentOffice: false, ports.DocumentOther: false,
	} {
		if got := supports(typ); got != want {
			t.Errorf("Supports(%s) = %t, want %t", typ, got, want)
		}
	}
	if _, err := extract(context.Background(), []byte("png-bytes"), "image/png"); !errors.Is(err, ports.ErrModuleNotConfigured) {
		t.Errorf("%v, want not configured", err)
	}
	f = &fixture{choice: ports.CapabilityChoice{Provider: "openai", Model: "gpt-4o"}, llm: llmtest.New()}
	extract, _ = f.module()
	if _, err := extract(context.Background(), []byte("text"), "text/plain"); !errors.Is(err, ports.ErrModuleNotConfigured) {
		t.Errorf("text: %v, want not configured", err)
	}
	if out := l.String(); out != "" {
		t.Errorf("not configured is logged:\n%s", out)
	}
}

// What the settings or the model refuse before anything is sent.
func TestRefusedBeforeSending(t *testing.T) {
	noImage := llmtest.New().WithCapabilities(ports.Capabilities{PDF: true})
	for name, c := range map[string]struct {
		f      *fixture
		code   errcode.Code
		params map[string]string
		takes  bool
	}{
		"unknown provider": {
			f:    &fixture{choice: ports.CapabilityChoice{Provider: "mistral", Model: "pixtral"}, llm: noImage},
			code: errcode.SettingsUnknownProvider, params: map[string]string{"id": "mistral"}, takes: true,
		},
		"key missing": {
			f: &fixture{choice: ports.CapabilityChoice{Provider: "anthropic", Model: "claude-sonnet-4-5"}, llmErr: errors.New("anthropic: vault or key reference missing"), settled: func() ports.Settings {
				return ports.Settings{Providers: []ports.ProviderConfig{{ID: "anthropic", Kind: "anthropic"}}}
			}},
			code: errcode.SettingsProviderKeyMissing, params: map[string]string{"id": "anthropic"},
		},
		"no image": {
			f:    &fixture{choice: ports.CapabilityChoice{Provider: "openai", Model: "gpt-4o"}, llm: noImage},
			code: errcode.SettingsProviderUnsupported, params: map[string]string{"capability": "document_analysis", "id": "openai"},
		},
		"model unavailable": {
			f:    &fixture{choice: ports.CapabilityChoice{Provider: "openai", Model: "gpt-4o"}, llmErr: errors.New("catalog: no adapter")},
			code: errcode.SettingsProviderUnreachable, params: map[string]string{"id": "openai"}, takes: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := captureLogs(t)
			extract, supports := c.f.module()
			if name != "key missing" && supports(ports.DocumentImage) != c.takes {
				t.Errorf("Supports(image) = %t, want %t", !c.takes, c.takes)
			}
			_, err := extract(context.Background(), []byte("png-bytes"), "image/png")
			wantCode(t, err, c.code, c.params)
			if n := len(noImage.Requests()); n != 0 {
				t.Errorf("the model was asked %d times", n)
			}
			wantLog(t, l, c.f.choice.Provider, c.code)
		})
	}
}

// A stream that ends without its end is the provider unreachable.
func TestStreamWithoutEnd(t *testing.T) {
	f := &fixture{
		choice: ports.CapabilityChoice{Provider: "openai", Model: "gpt-4o"},
		llm:    llmtest.New(llmtest.Turn{Events: []ports.Event{ports.TextDelta{Text: "# Par"}}}),
	}
	captureLogs(t)
	extract, _ := f.module()
	_, err := extract(context.Background(), []byte("png-bytes"), "image/png")
	wantCode(t, err, errcode.SettingsProviderUnreachable, map[string]string{"id": "openai"})
}

// A ledger that refuses the record does not undo the text.
func TestLedgerFailureKeepsTheText(t *testing.T) {
	l := captureLogs(t)
	f := &fixture{
		choice: ports.CapabilityChoice{Provider: "openai", Model: "gpt-4o"},
		llm:    llmtest.New(llmtest.Text("# Title")),
		ledger: &ledger{fail: errors.New("disk full")},
	}
	extract, _ := f.module()
	text, err := extract(context.Background(), []byte("png-bytes"), "image/png")
	if err != nil || text.Text != "# Title" {
		t.Fatalf("%+v, %v", text, err)
	}
	if !strings.Contains(l.String(), "usage not recorded") {
		t.Errorf("no line:\n%s", l)
	}
}

// A PDF over the model's page limit is refused before anything is sent;
// the pages are counted from the page objects, /Pages excluded.
func TestPDFOverPageLimit(t *testing.T) {
	l := captureLogs(t)
	m := llmtest.New(llmtest.Text("# Page")).WithCapabilities(ports.Capabilities{PDF: true, MaxPDFPages: 2})
	f := &fixture{choice: ports.CapabilityChoice{Provider: "anthropic", Model: "claude-sonnet-4-5"}, llm: m}
	extract, _ := f.module()
	pdf := func(pages int) []byte {
		b := []byte("%PDF-1.7\n1 0 obj << /Type /Pages /Count " + fmt.Sprint(pages) + " >> endobj\n")
		for i := 0; i < pages; i++ {
			b = append(b, "<< /Type/Page /Parent 1 0 R >>\n"...)
		}
		return b
	}
	_, err := extract(context.Background(), pdf(3), "application/pdf")
	wantCode(t, err, errcode.DocumentAnalysisTooLarge, map[string]string{"limit": "2", "unit": "pages"})
	if !errors.Is(err, ports.ErrDocumentUnreadable) {
		t.Errorf("%v is not an unreadable document", err)
	}
	if n := len(m.Requests()); n != 0 {
		t.Errorf("the model was asked %d times", n)
	}
	wantLog(t, l, "anthropic", errcode.DocumentAnalysisTooLarge)
	if _, err := extract(context.Background(), pdf(2), "application/pdf"); err != nil {
		t.Errorf("a PDF of 2 pages: %v", err)
	}
}

// A transcription cut at the model's output limit is a failure, not the
// document's text; its tokens were spent and are recorded.
func TestTruncatedTranscription(t *testing.T) {
	l := captureLogs(t)
	f := &fixture{
		choice: ports.CapabilityChoice{Provider: "anthropic", Model: "claude-sonnet-4-5"},
		llm: llmtest.New(llmtest.Turn{Events: []ports.Event{
			ports.TextDelta{Text: "# Half of it"},
			ports.Done{Reason: ports.StopMaxTokens, Usage: ports.Usage{InputTokens: 1000, OutputTokens: 4096}},
		}}).WithCapabilities(ports.Capabilities{Images: true}),
	}
	extract, _ := f.module()
	text, err := extract(context.Background(), []byte("png-bytes"), "image/png")
	wantCode(t, err, errcode.DocumentAnalysisTooLarge, map[string]string{"limit": "4096", "unit": "tokens"})
	if !errors.Is(err, ports.ErrDocumentUnreadable) || text.Text != "" {
		t.Errorf("%+v, %v: want no text and an unreadable document", text, err)
	}
	wantLog(t, l, "anthropic", errcode.DocumentAnalysisTooLarge)
	checkRecord(t, f.ledger, "anthropic", "claude-sonnet-4-5", false, 1000, 4096, 1000*3/1e6+4096*15/1e6)
}
