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
	mu       sync.Mutex
	body     []byte
	requests int
}

func (transport *transport) RoundTrip(request *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(request.Body)
	if err != nil {
		return nil, err
	}
	transport.mu.Lock()
	transport.body, transport.requests = body, transport.requests+1
	transport.mu.Unlock()
	return transport.Transport.RoundTrip(request)
}

// request is the JSON body the provider was sent.
func (transport *transport) request(test testing.TB) map[string]any {
	test.Helper()
	transport.mu.Lock()
	defer transport.mu.Unlock()
	if transport.requests != 1 {
		test.Fatalf("the provider was asked %d times, want once", transport.requests)
	}
	var out map[string]any
	if err := json.Unmarshal(transport.body, &out); err != nil {
		test.Fatal(err)
	}
	return out
}

func replay(name string) *transport {
	return &transport{Transport: cassette.Transport{Path: filepath.Join("testdata", "handwritten", name+".cassette")}}
}

func anthropicLLM(t *testing.T, transport *transport, model string) ports.LLM {
	t.Helper()
	adapter, err := anthropic.New(secrets{}, anthropic.Config{
		APIKey: "provider/anthropic", Model: model, HTTPClient: &http.Client{Transport: transport},
	})
	if err != nil {
		t.Fatal(err)
	}
	return adapter
}

func openaiLLM(t *testing.T, transport *transport, baseURL, model string, key ports.SecretRef) ports.LLM {
	t.Helper()
	capabilities := ports.Capabilities{Images: true, PDF: true, MaxImageBytes: 20 << 20, MaxPDFBytes: 32 << 20}
	adapter, err := openai.New(secrets{}, openai.Config{
		BaseURL: baseURL, APIKey: key, Model: model, Capabilities: &capabilities, HTTPClient: &http.Client{Transport: transport},
	})
	if err != nil {
		t.Fatal(err)
	}
	return adapter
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

func (ledger *ledger) RecordUsage(_ context.Context, record ports.UsageRecord) error {
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	ledger.records = append(ledger.records, record)
	return ledger.fail
}

func (ledger *ledger) UsageTotals(context.Context, ports.UsageQuery) ([]ports.UsageTotal, error) {
	return nil, nil
}

// logs captures the slog lines of a test.
type logs struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (logs *logs) Write(data []byte) (int, error) {
	logs.mu.Lock()
	defer logs.mu.Unlock()
	return logs.buffer.Write(data) //nolint:wrapcheck // a bytes.Buffer
}

func (logs *logs) String() string {
	logs.mu.Lock()
	defer logs.mu.Unlock()
	return logs.buffer.String()
}

func captureLogs(t *testing.T) *logs {
	t.Helper()
	logs := &logs{}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return logs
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

func (fixture *fixture) module() (func(context.Context, []byte, string) (ports.ExtractedText, error), func(ports.DocumentType) bool) {
	if fixture.ledger == nil {
		fixture.ledger = &ledger{}
	}
	if fixture.settled == nil {
		fixture.settled = settings
	}
	module := docvision.Module(docvision.Options{
		Config:   func() docvision.Config { return docvision.Config{CapabilityChoice: fixture.choice} },
		Settings: fixture.settled,
		LLM: func(string, string) (ports.LLM, error) {
			return fixture.llm, fixture.llmErr
		},
		Classify: catalog.FailureCode,
		Ledger:   fixture.ledger,
		Price: func(providerID, model string, usage ports.Usage) (float64, bool) {
			return cost.Compute(fixture.settled(), providerID, model, usage)
		},
		Now:     func() time.Time { return clock },
		Timeout: fixture.timeout,
	})
	if module.ID != "vision" {
		panic("the module id is " + module.ID)
	}
	return module.Extract, module.Supports
}

// content is the parts of the one user message sent.
func content(t *testing.T, body map[string]any) []any {
	t.Helper()
	for _, absent := range []string{"system", "tools", "temperature"} {
		if value, ok := body[absent]; ok {
			t.Errorf("the request sets %s: %v", absent, value)
		}
	}
	messages, _ := body["messages"].([]any)
	if len(messages) != 1 {
		t.Fatalf("the request holds %d messages, want one: %v", len(messages), body["messages"])
	}
	message, _ := messages[0].(map[string]any)
	if message["role"] != "user" {
		t.Errorf("the message is from %v, want the user", message["role"])
	}
	parts, _ := message["content"].([]any)
	if len(parts) != 2 {
		t.Fatalf("the message holds %d parts, want the document and the prompt: %v", len(parts), message["content"])
	}
	prompt, _ := parts[1].(map[string]any)
	if prompt["type"] != "text" || prompt["text"] != docvision.Prompt {
		t.Errorf("the second part is %v, want the transcription prompt", prompt)
	}
	return parts
}

func checkRecord(t *testing.T, ledger *ledger, provider, model string, local bool, input, out int, price float64) {
	t.Helper()
	if len(ledger.records) != 1 {
		t.Fatalf("the ledger holds %d records, want 1: %+v", len(ledger.records), ledger.records)
	}
	record := ledger.records[0]
	want := ports.UsageRecord{At: clock, Provider: provider, Model: model, Local: local, InputTokens: input, OutputTokens: out, Priced: true}
	got := record
	got.Cost = 0
	if got != want || math.Abs(record.Cost-price) > 1e-9 {
		t.Errorf("record %+v, want %+v costing %v", record, want, price)
	}
}

// An image to an Anthropic model is an image block before the prompt, the
// answer comes back as it streams, and the call is recorded.
func TestAnthropicImage(t *testing.T) {
	transport := replay("anthropic_image")
	fixture := &fixture{choice: ports.CapabilityChoice{Provider: "anthropic", Model: "claude-sonnet-4-5"}}
	fixture.llm = anthropicLLM(t, transport, "claude-sonnet-4-5")
	extract, _ := fixture.module()
	text, err := extract(context.Background(), []byte("png-bytes"), "image/png")
	if err != nil {
		t.Fatal(err)
	}
	if want := "# Invoice 2026-114\n\n| Item | Price |\n| --- | --- |\n| Consulting | 900 |"; text.Text != want || text.Module != "vision" {
		t.Errorf("text %q by %q, want %q by vision", text.Text, text.Module, want)
	}
	parts := content(t, transport.request(t))
	image, _ := parts[0].(map[string]any)
	source, _ := image["source"].(map[string]any)
	if image["type"] != "image" || source["media_type"] != "image/png" || source["data"] != "cG5nLWJ5dGVz" {
		t.Errorf("the first part is %v, want the image as it is", image)
	}
	checkRecord(t, fixture.ledger, "anthropic", "claude-sonnet-4-5", false, 1200, 300, 0.0081)
}

// A PDF to an Anthropic model is a document block, as it is.
func TestAnthropicPDF(t *testing.T) {
	transport := replay("anthropic_pdf")
	fixture := &fixture{choice: ports.CapabilityChoice{Provider: "anthropic", Model: "claude-sonnet-4-5"}}
	fixture.llm = anthropicLLM(t, transport, "claude-sonnet-4-5")
	extract, _ := fixture.module()
	text, err := extract(context.Background(), []byte("%PDF-1.7"), "application/pdf")
	if err != nil {
		t.Fatal(err)
	}
	if text.Text != "# Text of page 1" {
		t.Errorf("text %q", text.Text)
	}
	document, _ := content(t, transport.request(t))[0].(map[string]any)
	source, _ := document["source"].(map[string]any)
	if document["type"] != "document" || source["media_type"] != "application/pdf" || source["data"] != "JVBERi0xLjc=" {
		t.Errorf("the first part is %v, want the PDF as it is", document)
	}
	checkRecord(t, fixture.ledger, "anthropic", "claude-sonnet-4-5", false, 900, 40, 900*3/1e6+40*15/1e6)
}

// An image to an OpenAI model is an image_url part holding its data URL.
func TestOpenAIImage(t *testing.T) {
	transport := replay("openai_image")
	fixture := &fixture{choice: ports.CapabilityChoice{Provider: "openai", Model: "gpt-4o"}}
	fixture.llm = openaiLLM(t, transport, "https://api.openai.com/v1", "gpt-4o", "provider/openai")
	extract, _ := fixture.module()
	text, err := extract(context.Background(), []byte("jpeg-bytes"), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	if text.Text != "# Receipt\n\nTotal: 42" {
		t.Errorf("text %q", text.Text)
	}
	image, _ := content(t, transport.request(t))[0].(map[string]any)
	url, _ := image["image_url"].(map[string]any)
	if image["type"] != "image_url" || url["url"] != "data:image/jpeg;base64,anBlZy1ieXRlcw==" {
		t.Errorf("the first part is %v, want the image as a data URL", image)
	}
	checkRecord(t, fixture.ledger, "openai", "gpt-4o", false, 800, 12, 800*2.5/1e6+12*10/1e6)
}

// A local model's call is recorded as local, at no cost.
func TestLocalUsage(t *testing.T) {
	transport := replay("openai_image")
	fixture := &fixture{choice: ports.CapabilityChoice{Provider: "lmstudio", Model: "qwen2.5-vl-7b"}}
	fixture.llm = openaiLLM(t, transport, "http://localhost:1234/v1", "qwen2.5-vl-7b", "")
	extract, _ := fixture.module()
	if _, err := extract(context.Background(), []byte("png-bytes"), "image/png"); err != nil {
		t.Fatal(err)
	}
	checkRecord(t, fixture.ledger, "lmstudio", "qwen2.5-vl-7b", true, 800, 12, 0)
}

func wantCode(t *testing.T, err error, code errcode.Code, parameters map[string]string) {
	t.Helper()
	coded, ok := errcode.As(err)
	if !ok {
		t.Fatalf("error %v without a code, want %s", err, code)
	}
	if coded.Code != code || fmt.Sprint(coded.Params) != fmt.Sprint(parameters) {
		t.Errorf("code %s %v, want %s %v", coded.Code, coded.Params, code, parameters)
	}
}

// wantLog checks the one failure line: the capability, the module, the
// provider and the code, never the content or the key.
func wantLog(t *testing.T, logs *logs, provider string, code errcode.Code) {
	t.Helper()
	out := logs.String()
	if count := strings.Count(out, "document analysis: module failed"); count != 1 {
		t.Fatalf("%d failure lines, want 1:\n%s", count, out)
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
				logs := captureLogs(t)
				transport := replay(fmt.Sprintf("%s_%d", provider, status))
				fixture := &fixture{choice: ports.CapabilityChoice{Provider: provider, Model: "m"}}
				if provider == "anthropic" {
					fixture.llm = anthropicLLM(t, transport, "m")
				} else {
					fixture.llm = openaiLLM(t, transport, "https://api.openai.com/v1", "m", "provider/openai")
				}
				extract, _ := fixture.module()
				_, err := extract(context.Background(), []byte("png-bytes"), "image/png")
				code := errcode.SettingsProviderUnreachable
				if status == http.StatusUnauthorized {
					code = errcode.SettingsProviderUnauthorized
				}
				wantCode(t, err, code, map[string]string{"id": provider})
				if errors.Is(err, ports.ErrDocumentUnreadable) {
					t.Error("a provider failure is not an unreadable document")
				}
				transport.request(t)
				wantLog(t, logs, provider, code)
				if len(fixture.ledger.records) != 0 {
					t.Errorf("records %+v", fixture.ledger.records)
				}
			})
		}
	}
}

// A failure that carries a code keeps it.
func TestCodedFailureKeepsItsCode(t *testing.T) {
	logs := captureLogs(t)
	coded := errcode.New(errcode.SettingsProviderUnauthorized, "id", "openai")
	for name, turn := range map[string]llmtest.Turn{"refused": llmtest.Refuse(coded), "stream": llmtest.Fail(coded, false)} {
		fixture := &fixture{choice: ports.CapabilityChoice{Provider: "openai", Model: "gpt-4o"}, llm: llmtest.New(turn)}
		extract, _ := fixture.module()
		_, err := extract(context.Background(), []byte("png-bytes"), "image/png")
		if got, ok := errcode.As(err); !ok || got != coded {
			t.Errorf("%s: %v, want %v", name, err, coded)
		}
	}
	if count := strings.Count(logs.String(), "code=settings.provider_unauthorized"); count != 2 {
		t.Errorf("%d lines, want 2:\n%s", count, logs)
	}
}

// A PDF over the model's PDF limit is refused before anything is sent.
func TestPDFOverLimit(t *testing.T) {
	logs := captureLogs(t)
	model := llmtest.New().WithCapabilities(ports.Capabilities{Images: true, PDF: true, MaxImageBytes: 5 << 20, MaxPDFBytes: 3 << 19})
	fixture := &fixture{choice: ports.CapabilityChoice{Provider: "anthropic", Model: "claude-sonnet-4-5"}, llm: model}
	extract, _ := fixture.module()
	_, err := extract(context.Background(), make([]byte, 2<<20), "application/pdf")
	wantCode(t, err, errcode.DocumentAnalysisTooLarge, map[string]string{"limit": "1.5", "unit": "mib"})
	if !errors.Is(err, ports.ErrDocumentUnreadable) {
		t.Errorf("%v is not an unreadable document", err)
	}
	if count := len(model.Requests()); count != 0 {
		t.Errorf("the model was asked %d times", count)
	}
	wantLog(t, logs, "anthropic", errcode.DocumentAnalysisTooLarge)
}

// A model that does not answer in time is the provider unreachable.
func TestTimeout(t *testing.T) {
	logs := captureLogs(t)
	fixture := &fixture{
		choice:  ports.CapabilityChoice{Provider: "openai", Model: "gpt-4o"},
		llm:     llmtest.New(llmtest.Hang(ports.TextDelta{Text: "# Par"})),
		timeout: 20 * time.Millisecond,
	}
	extract, _ := fixture.module()
	_, err := extract(context.Background(), []byte("png-bytes"), "image/png")
	wantCode(t, err, errcode.SettingsProviderUnreachable, map[string]string{"id": "openai"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v is not the deadline", err)
	}
	wantLog(t, logs, "openai", errcode.SettingsProviderUnreachable)
}

// A cancellation is the context's error, uncoded, and is not logged.
func TestCancellation(t *testing.T) {
	logs := captureLogs(t)
	model := llmtest.New(llmtest.Hang())
	fixture := &fixture{choice: ports.CapabilityChoice{Provider: "openai", Model: "gpt-4o"}, llm: model}
	extract, _ := fixture.module()
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for len(model.Requests()) == 0 {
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
	if out := logs.String(); out != "" {
		t.Errorf("a cancellation is logged:\n%s", out)
	}
	if len(fixture.ledger.records) != 0 {
		t.Errorf("records %+v", fixture.ledger.records)
	}
}

// With no model chosen, the module takes images and PDFs, and is not
// configured; it never takes the other types.
func TestNotConfigured(t *testing.T) {
	logs := captureLogs(t)
	empty := &fixture{}
	extract, supports := empty.module()
	for documentType, want := range map[ports.DocumentType]bool{
		ports.DocumentImage: true, ports.DocumentPDF: true, ports.DocumentOffice: false, ports.DocumentOther: false,
	} {
		if got := supports(documentType); got != want {
			t.Errorf("Supports(%s) = %t, want %t", documentType, got, want)
		}
	}
	if _, err := extract(context.Background(), []byte("png-bytes"), "image/png"); !errors.Is(err, ports.ErrModuleNotConfigured) {
		t.Errorf("%v, want not configured", err)
	}
	empty = &fixture{choice: ports.CapabilityChoice{Provider: "openai", Model: "gpt-4o"}, llm: llmtest.New()}
	extract, _ = empty.module()
	if _, err := extract(context.Background(), []byte("text"), "text/plain"); !errors.Is(err, ports.ErrModuleNotConfigured) {
		t.Errorf("text: %v, want not configured", err)
	}
	if out := logs.String(); out != "" {
		t.Errorf("not configured is logged:\n%s", out)
	}
}

// What the settings or the model refuse before anything is sent.
func TestRefusedBeforeSending(t *testing.T) {
	noImage := llmtest.New().WithCapabilities(ports.Capabilities{PDF: true})
	for name, testCase := range map[string]struct {
		fixture    *fixture
		code       errcode.Code
		parameters map[string]string
		takes      bool
	}{
		"unknown provider": {
			fixture: &fixture{choice: ports.CapabilityChoice{Provider: "mistral", Model: "pixtral"}, llm: noImage},
			code:    errcode.SettingsUnknownProvider, parameters: map[string]string{"id": "mistral"}, takes: true,
		},
		"key missing": {
			fixture: &fixture{choice: ports.CapabilityChoice{Provider: "anthropic", Model: "claude-sonnet-4-5"}, llmErr: errors.New("anthropic: vault or key reference missing"), settled: func() ports.Settings {
				return ports.Settings{Providers: []ports.ProviderConfig{{ID: "anthropic", Kind: "anthropic"}}}
			}},
			code: errcode.SettingsProviderKeyMissing, parameters: map[string]string{"id": "anthropic"},
		},
		"no image": {
			fixture: &fixture{choice: ports.CapabilityChoice{Provider: "openai", Model: "gpt-4o"}, llm: noImage},
			code:    errcode.SettingsProviderUnsupported, parameters: map[string]string{"capability": "document_analysis", "id": "openai"},
		},
		"model unavailable": {
			fixture: &fixture{choice: ports.CapabilityChoice{Provider: "openai", Model: "gpt-4o"}, llmErr: errors.New("catalog: no adapter")},
			code:    errcode.SettingsProviderUnreachable, parameters: map[string]string{"id": "openai"}, takes: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			logs := captureLogs(t)
			extract, supports := testCase.fixture.module()
			if name != "key missing" && supports(ports.DocumentImage) != testCase.takes {
				t.Errorf("Supports(image) = %t, want %t", !testCase.takes, testCase.takes)
			}
			_, err := extract(context.Background(), []byte("png-bytes"), "image/png")
			wantCode(t, err, testCase.code, testCase.parameters)
			if count := len(noImage.Requests()); count != 0 {
				t.Errorf("the model was asked %d times", count)
			}
			wantLog(t, logs, testCase.fixture.choice.Provider, testCase.code)
		})
	}
}

// A stream that ends without its end is the provider unreachable.
func TestStreamWithoutEnd(t *testing.T) {
	fixture := &fixture{
		choice: ports.CapabilityChoice{Provider: "openai", Model: "gpt-4o"},
		llm:    llmtest.New(llmtest.Turn{Events: []ports.Event{ports.TextDelta{Text: "# Par"}}}),
	}
	captureLogs(t)
	extract, _ := fixture.module()
	_, err := extract(context.Background(), []byte("png-bytes"), "image/png")
	wantCode(t, err, errcode.SettingsProviderUnreachable, map[string]string{"id": "openai"})
}

// A ledger that refuses the record does not undo the text.
func TestLedgerFailureKeepsTheText(t *testing.T) {
	logs := captureLogs(t)
	fixture := &fixture{
		choice: ports.CapabilityChoice{Provider: "openai", Model: "gpt-4o"},
		llm:    llmtest.New(llmtest.Text("# Title")),
		ledger: &ledger{fail: errors.New("disk full")},
	}
	extract, _ := fixture.module()
	text, err := extract(context.Background(), []byte("png-bytes"), "image/png")
	if err != nil || text.Text != "# Title" {
		t.Fatalf("%+v, %v", text, err)
	}
	if !strings.Contains(logs.String(), "usage not recorded") {
		t.Errorf("no line:\n%s", logs)
	}
}

// A PDF over the model's page limit is refused before anything is sent;
// the pages are counted from the page objects, /Pages excluded.
func TestPDFOverPageLimit(t *testing.T) {
	logs := captureLogs(t)
	model := llmtest.New(llmtest.Text("# Page")).WithCapabilities(ports.Capabilities{PDF: true, MaxPDFPages: 2})
	fixture := &fixture{choice: ports.CapabilityChoice{Provider: "anthropic", Model: "claude-sonnet-4-5"}, llm: model}
	extract, _ := fixture.module()
	pdf := func(pages int) []byte {
		data := []byte("%PDF-1.7\n1 0 obj << /Type /Pages /Count " + fmt.Sprint(pages) + " >> endobj\n")
		for i := 0; i < pages; i++ {
			data = append(data, "<< /Type/Page /Parent 1 0 R >>\n"...)
		}
		return data
	}
	_, err := extract(context.Background(), pdf(3), "application/pdf")
	wantCode(t, err, errcode.DocumentAnalysisTooLarge, map[string]string{"limit": "2", "unit": "pages"})
	if !errors.Is(err, ports.ErrDocumentUnreadable) {
		t.Errorf("%v is not an unreadable document", err)
	}
	if count := len(model.Requests()); count != 0 {
		t.Errorf("the model was asked %d times", count)
	}
	wantLog(t, logs, "anthropic", errcode.DocumentAnalysisTooLarge)
	if _, err := extract(context.Background(), pdf(2), "application/pdf"); err != nil {
		t.Errorf("a PDF of 2 pages: %v", err)
	}
}

// A transcription cut at the model's output limit is a failure, not the
// document's text; its tokens were spent and are recorded.
func TestTruncatedTranscription(t *testing.T) {
	logs := captureLogs(t)
	fixture := &fixture{
		choice: ports.CapabilityChoice{Provider: "anthropic", Model: "claude-sonnet-4-5"},
		llm: llmtest.New(llmtest.Turn{Events: []ports.Event{
			ports.TextDelta{Text: "# Half of it"},
			ports.Done{Reason: ports.StopMaxTokens, Usage: ports.Usage{InputTokens: 1000, OutputTokens: 4096}},
		}}).WithCapabilities(ports.Capabilities{Images: true}),
	}
	extract, _ := fixture.module()
	text, err := extract(context.Background(), []byte("png-bytes"), "image/png")
	wantCode(t, err, errcode.DocumentAnalysisTooLarge, map[string]string{"limit": "4096", "unit": "tokens"})
	if !errors.Is(err, ports.ErrDocumentUnreadable) || text.Text != "" {
		t.Errorf("%+v, %v: want no text and an unreadable document", text, err)
	}
	wantLog(t, logs, "anthropic", errcode.DocumentAnalysisTooLarge)
	checkRecord(t, fixture.ledger, "anthropic", "claude-sonnet-4-5", false, 1000, 4096, 1000*3/1e6+4096*15/1e6)
}
