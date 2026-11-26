package acceptance_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/providers/cassette"
	"github.com/easycraft/kleia/internal/ports"
)

// Mistral OCR steps (E38-7): the router of the document analysis steps
// (document_analysis_steps_test.go), its table sending documents to the
// real module "mistral_ocr", reached through its seam
// (mistral_ocr_seam_test.go). Mistral is an in-order queue of hand-written
// cassettes, one per request, which keeps what each request carried; the
// usage ledger is a recorder; the clock reads mistralReferenceTime. No
// network.

// mistralCassettes is where Mistral's answers are.
var mistralCassettes = filepath.Join("..", "adapters", "mistralocr", "testdata", "handwritten")

// mistralReferenceTime is the time the clock of the module reads.
var mistralReferenceTime = time.Date(2026, time.November, 26, 9, 0, 0, 0, time.UTC)

// mistralBaseURL is the address of the provider: a host that never
// resolves, the cassettes answering in its place.
const mistralBaseURL = "http://api.mistral.replay.invalid/v1"

type mistralWorld struct {
	provider ports.ProviderConfig
	keychain map[ports.SecretRef]string
	choice   ports.CapabilityChoice
	queue    *ocrQueue
	ledger   *usageRecorder
	maxBytes int64
	maxPages int
	files    map[string][]byte // the generated documents, by name
}

func (w *mistralWorld) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if v, ok := w.keychain[ref]; ok {
		return v, nil
	}
	return "", ports.ErrSecretNotFound
}

func (w *mistralWorld) rig() mistralOCRRig {
	return mistralOCRRig{
		choice: w.choice,
		provider: func(id string) (ports.ProviderConfig, bool) {
			if id == w.provider.ID {
				return w.provider, true
			}
			return ports.ProviderConfig{}, false
		},
		secrets:  w,
		client:   &http.Client{Transport: w.queue},
		ledger:   w.ledger,
		now:      func() time.Time { return mistralReferenceTime },
		maxBytes: w.maxBytes,
		maxPages: w.maxPages,
	}
}

// ocrRequest is what one request to Mistral carried.
type ocrRequest struct {
	method, path, auth string
	body               []byte
}

// ocrQueue is Mistral: request i gets the cassette i, and keeps what it
// carried.
type ocrQueue struct {
	mu       sync.Mutex
	answers  []string
	requests []ocrRequest
}

func (q *ocrQueue) sent() []ocrRequest {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]ocrRequest(nil), q.requests...)
}

func (q *ocrQueue) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		b, err := io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("mistral: reading the request: %w", err)
		}
		body = b
		req.Body = io.NopCloser(bytes.NewReader(body))
	}
	q.mu.Lock()
	q.requests = append(q.requests, ocrRequest{
		method: req.Method, path: req.URL.Path, auth: req.Header.Get("Authorization"), body: body,
	})
	n := len(q.requests)
	var answer string
	if n <= len(q.answers) {
		answer = q.answers[n-1]
	}
	q.mu.Unlock()
	if answer == "" {
		return nil, fmt.Errorf("mistral: no answer left for the request %d (a retry?)", n)
	}
	resp, err := (&cassette.Transport{Path: filepath.Join(mistralCassettes, answer+".cassette")}).RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("mistral: %w", err)
	}
	return resp, nil
}

// usageRecorder is the usage ledger: it keeps what is recorded.
type usageRecorder struct {
	mu      sync.Mutex
	records []ports.UsageRecord
}

func (u *usageRecorder) RecordUsage(_ context.Context, r ports.UsageRecord) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.records = append(u.records, r)
	return nil
}

func (u *usageRecorder) UsageTotals(context.Context, ports.UsageQuery) ([]ports.UsageTotal, error) {
	return nil, nil
}

func (u *usageRecorder) recorded() []ports.UsageRecord {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]ports.UsageRecord(nil), u.records...)
}

// ocrDocument is the document of a request, as Mistral reads it.
type ocrDocument struct {
	Model    string `json:"model"`
	Document struct {
		Type        string `json:"type"`
		DocumentURL string `json:"document_url"`
		ImageURL    string `json:"image_url"`
	} `json:"document"`
	IncludeImageBase64 *bool `json:"include_image_base64"`
}

func initMistralOCR(sc *godog.ScenarioContext, docs func() *docWorld) {
	world := func() (*docWorld, *mistralWorld, error) {
		w := docs()
		if w == nil || w.ocr == nil {
			return nil, nil, errors.New("no Mistral provider: the Background declares it")
		}
		return w, w.ocr, nil
	}
	// documentBytes are the bytes of a document of the scenario: generated,
	// or one of the extractor's test documents.
	documentBytes := func(m *mistralWorld, name string) ([]byte, error) {
		if data, ok := m.files[name]; ok {
			return data, nil
		}
		data, err := os.ReadFile(filepath.Join(testDocuments, name))
		if err != nil {
			return nil, fmt.Errorf("document %s: %w", name, err)
		}
		return data, nil
	}
	ended := func(w *docWorld) string {
		if w.err != nil {
			return w.err.Error()
		}
		return "none"
	}

	// The provider, the choice, the documents.
	step(sc, `^Mistral is the OpenAI-compatible provider "([^"]+)" of the settings, whose key "([^"]+)" is in the keychain$`, func(id, key string) {
		ref := ports.SecretRef("provider/" + id)
		docs().ocr = &mistralWorld{
			provider: ports.ProviderConfig{ID: id, Kind: "openai", BaseURL: mistralBaseURL, APIKey: ref},
			keychain: map[ports.SecretRef]string{ref: key},
			queue:    &ocrQueue{},
			ledger:   &usageRecorder{},
			files:    map[string][]byte{},
		}
	})
	step(sc, `^the user chose the provider "([^"]+)" for Mistral OCR, with (?:its default model|the model "([^"]+)")$`, func(id, model string) error {
		_, m, err := world()
		if err != nil {
			return err
		}
		m.choice = ports.CapabilityChoice{Provider: id, Model: model}
		return nil
	})
	step(sc, `^the user chose no provider for Mistral OCR$`, func() error {
		_, m, err := world()
		if err != nil {
			return err
		}
		m.choice = ports.CapabilityChoice{}
		return nil
	})
	step(sc, `^the settings entry "([^"]+)" is of the kind "([^"]+)"$`, func(_, kind string) error {
		_, m, err := world()
		if err != nil {
			return err
		}
		m.provider.Kind = kind
		return nil
	})
	step(sc, `^the settings entry "([^"]+)" has no address$`, func(string) error {
		_, m, err := world()
		if err != nil {
			return err
		}
		m.provider.BaseURL = ""
		return nil
	})
	step(sc, `^the key of "([^"]+)" is not in the keychain$`, func(string) error {
		_, m, err := world()
		if err != nil {
			return err
		}
		m.keychain = map[ports.SecretRef]string{}
		return nil
	})
	step(sc, `^Mistral OCR is limited to (\d+) (MiB|pages?)$`, func(n int, unit string) error {
		_, m, err := world()
		if err != nil {
			return err
		}
		if unit == "MiB" {
			m.maxBytes = int64(n) << 20
		} else {
			m.maxPages = n
		}
		return nil
	})
	step(sc, `^Mistral answers "([^"]+)"$`, func(name string) error {
		_, m, err := world()
		if err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(mistralCassettes, name+".cassette")); err != nil {
			return fmt.Errorf("cassette %s: %w", name, err)
		}
		m.queue.answers = append(m.queue.answers, name)
		return nil
	})
	step(sc, `^the user has the image "([^"]+)", a PNG of (\d+) by (\d+) pixels$`, func(name string, width, height int) error {
		_, m, err := world()
		if err != nil {
			return err
		}
		data, err := encodedPNG(picture(width, height))
		if err != nil {
			return fmt.Errorf("encoding %s: %w", name, err)
		}
		m.files[name] = data
		return nil
	})

	// Reading.
	step(sc, `^a reader asks for the text of the image "([^"]+)"$`, func(ctx context.Context, name string) error {
		w, m, err := world()
		if err != nil {
			return err
		}
		data, ok := m.files[name]
		if !ok {
			return fmt.Errorf("no image %q", name)
		}
		mediaType, _, ok := attachment.Detect(data)
		if !ok {
			return fmt.Errorf("no media type detected for %s", name)
		}
		return w.ask(ctx, data, mediaType)
	})
	step(sc, `^a reader asks for the text of a generated PDF of (\d+) MiB$`, func(ctx context.Context, size int) error {
		w, _, err := world()
		if err != nil {
			return err
		}
		data := make([]byte, size<<20)
		copy(data, "%PDF-1.7\n% kleia synthetic PDF\n")
		return w.ask(ctx, data, "application/pdf")
	})

	// What Kleia got.
	step(sc, `^the text read by the module "([^"]+)" has the pages:$`, func(id string, table *godog.Table) error {
		w, _, err := world()
		if err != nil {
			return err
		}
		got, err := w.result()
		if err != nil {
			return err
		}
		if module := producedBy(got); module != id {
			return fmt.Errorf("the text was produced by the module %q, want %q", module, id)
		}
		rows := table.Rows[1:]
		if len(got.Pages) != len(rows) {
			return fmt.Errorf("%d pages, want %d: %q", len(got.Pages), len(rows), got.Pages)
		}
		for i, row := range rows {
			want := strings.ReplaceAll(row.Cells[0].Value, `\n`, "\n")
			if got.Pages[i] != want {
				return fmt.Errorf("page %d is %q, want %q", i+1, got.Pages[i], want)
			}
		}
		return nil
	})
	step(sc, `^the text is its pages joined by a blank line$`, func() error {
		w, _, err := world()
		if err != nil {
			return err
		}
		got, err := w.result()
		if err != nil {
			return err
		}
		if len(got.Pages) == 0 {
			return errors.New("the text has no pages")
		}
		if want := strings.Join(got.Pages, "\n\n"); got.Text != want {
			return fmt.Errorf("the text is %q, want %q", got.Text, want)
		}
		return nil
	})
	step(sc, `^the read gives no text, with (\d+) pages, by the module "([^"]+)"$`, func(n int, id string) error {
		w, _, err := world()
		if err != nil {
			return err
		}
		got, err := w.result()
		if err != nil {
			return err
		}
		if hasText := strings.TrimSpace(got.Text+strings.Join(got.Pages, "")) != ""; hasText {
			return fmt.Errorf("the read gives the text %q, pages %q", got.Text, got.Pages)
		}
		if len(got.Pages) != n {
			return fmt.Errorf("%d pages, want %d", len(got.Pages), n)
		}
		if module := producedBy(got); module != id {
			return fmt.Errorf("produced by the module %q, want %q", module, id)
		}
		return nil
	})
	step(sc, `^the read fails with the code "([^"]+)" and the parameters "([^"]*)"$`, func(code, params string) error {
		w, _, err := world()
		if err != nil {
			return err
		}
		if err := w.failure(); err != nil {
			return err
		}
		c, ok := errcode.As(w.err)
		if !ok {
			return fmt.Errorf("an error without a code, want %s: %w", code, w.err)
		}
		if string(c.Code) != code || fmt.Sprint(c.Params) != fmt.Sprint(parameters(params)) {
			return fmt.Errorf("code %s %v, want %s %v", c.Code, c.Params, code, parameters(params))
		}
		return nil
	})

	// What Mistral received.
	step(sc, `^Mistral received (\d+) requests? at "([^"]+)", authorised with "([^"]+)", for the model "([^"]+)"$`, func(n int, path, key, model string) error {
		w, m, err := world()
		if err != nil {
			return err
		}
		sent := m.queue.sent()
		if len(sent) != n {
			return fmt.Errorf("Mistral received %d requests, want %d (error: %s)", len(sent), n, ended(w))
		}
		for i, r := range sent {
			var doc ocrDocument
			if err := json.Unmarshal(r.body, &doc); err != nil {
				return fmt.Errorf("request %d is not JSON: %w", i+1, err)
			}
			if r.method != http.MethodPost || r.path != path || r.auth != "Bearer "+key || doc.Model != model {
				return fmt.Errorf("request %d: %s %s, authorised %q, model %q", i+1, r.method, r.path, r.auth, doc.Model)
			}
		}
		return nil
	})
	step(sc, `^nothing was sent to Mistral$`, func() error {
		w, m, err := world()
		if err != nil {
			return err
		}
		if !w.read {
			return errors.New("no document was read")
		}
		if n := len(m.queue.sent()); n != 0 {
			return fmt.Errorf("Mistral received %d requests", n)
		}
		return nil
	})
	step(sc, `^the request carried "([^"]+)" as an? "(document_url|image_url)" of the media type "([^"]+)", no image asked back$`, func(name, kind, mediaType string) error {
		w, m, err := world()
		if err != nil {
			return err
		}
		data, err := documentBytes(m, name)
		if err != nil {
			return err
		}
		sent := m.queue.sent()
		if len(sent) != 1 {
			return fmt.Errorf("Mistral received %d requests, want 1 (error: %s)", len(sent), ended(w))
		}
		var doc ocrDocument
		if err := json.Unmarshal(sent[0].body, &doc); err != nil {
			return fmt.Errorf("the request is not JSON: %w", err)
		}
		url := doc.Document.DocumentURL
		if kind == "image_url" {
			url = doc.Document.ImageURL
		}
		if doc.Document.Type != kind {
			return fmt.Errorf("the document is of the type %q, want %q", doc.Document.Type, kind)
		}
		if want := "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(data); url != want {
			return fmt.Errorf("the %s is not %s as a data URL of %s (%d characters, want %d)", kind, name, mediaType, len(url), len(want))
		}
		if doc.IncludeImageBase64 == nil || *doc.IncludeImageBase64 {
			return fmt.Errorf("include_image_base64 is %v, want false", doc.IncludeImageBase64)
		}
		return nil
	})

	// What was recorded and logged.
	step(sc, `^one use of the model "([^"]+)" of "([^"]+)" was recorded at the reference time, remote, without tokens, at an unknown cost$`, func(model, provider string) error {
		w, m, err := world()
		if err != nil {
			return err
		}
		got := m.ledger.recorded()
		if len(got) != 1 {
			return fmt.Errorf("%d uses recorded, want 1 (error: %s): %+v", len(got), ended(w), got)
		}
		want := ports.UsageRecord{At: mistralReferenceTime, Provider: provider, Model: model}
		if r := got[0]; !r.At.Equal(want.At) || r.Provider != want.Provider || r.Model != want.Model ||
			r.Local || r.InputTokens != 0 || r.OutputTokens != 0 || r.Cost != 0 || r.Priced {
			return fmt.Errorf("recorded %+v, want %+v", r, want)
		}
		return nil
	})
	step(sc, `^no use of Mistral was recorded$`, func() error {
		_, m, err := world()
		if err != nil {
			return err
		}
		if got := m.ledger.recorded(); len(got) != 0 {
			return fmt.Errorf("%d uses recorded: %+v", len(got), got)
		}
		return nil
	})
	step(sc, `^Kleia logged one warning of the document analysis by "([^"]+)" on "([^"]+)" with the code "([^"]+)", holding neither the document nor the key$`, func(module, provider, code string) error {
		w, m, err := world()
		if err != nil {
			return err
		}
		if choiceLogs == nil {
			return errors.New("the application log is not captured")
		}
		records, err := choiceLogs.records()
		if err != nil {
			return err
		}
		var warnings []map[string]any
		for _, r := range records {
			if r["level"] == "WARN" && r["capability"] == "document_analysis" {
				warnings = append(warnings, r)
			}
		}
		if len(warnings) != 1 {
			return fmt.Errorf("%d warnings of the document analysis, want 1 (error: %s): %v", len(warnings), ended(w), records)
		}
		r := warnings[0]
		if r["module"] != module || r["provider"] != provider || r["code"] != code {
			return fmt.Errorf("logged %v, want module=%s provider=%s code=%s", r, module, provider, code)
		}
		data, err := documentBytes(m, "scanned.pdf")
		if err != nil {
			return err
		}
		line, err := json.Marshal(r)
		if err != nil {
			return fmt.Errorf("log line: %w", err)
		}
		for _, secret := range []string{m.keychain[m.provider.APIKey], base64.StdEncoding.EncodeToString(data[:48])} {
			if secret != "" && strings.Contains(string(line), secret) {
				return fmt.Errorf("the warning holds %q: %s", secret, line)
			}
		}
		return nil
	})
}
