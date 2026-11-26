// Package mistralocr is the module "mistral_ocr" of document analysis
// (E38-7): a PDF or an image goes, whole and as it is, to <BaseURL>/ocr of
// the provider of the settings the user chose (an OpenAI-compatible entry
// with an address, the Mistral API), with the provider's key from the
// keychain; Mistral's Markdown of each page comes back as the pages of the
// text, in order.
//
// Every successful call is one use of the provider's model, at an unknown
// cost: the API counts pages, not tokens. A failed call is logged once,
// without the document or the key, and nothing is retried. The Markdown is
// the document's content, untrusted like it.
package mistralocr

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

const (
	// ModuleID is the id of the module in the routing table.
	ModuleID = "mistral_ocr"
	// DefaultModel is the model of a choice that names none.
	DefaultModel = "mistral-ocr-latest"
	// DefaultMaxBytes is the largest document sent when Options names none.
	DefaultMaxBytes = 50 << 20
	// DefaultMaxPages is the most pages an answer may hold when Options
	// names none.
	DefaultMaxPages = 1000
	// DefaultTimeout bounds a call when Options names none.
	DefaultTimeout = 120 * time.Second
)

// Config is what the user chose for the module: a provider of the settings
// and its model ("" for DefaultModel). The zero value is not configured.
type Config struct {
	ports.CapabilityChoice
}

// Options configure the module.
type Options struct {
	// Config is the user's current choice, read on each call; nil is none.
	Config func() Config
	// Provider resolves an id against the current providers of the
	// settings; nil resolves none.
	Provider func(id string) (ports.ProviderConfig, bool)
	// Secrets holds the providers' keys.
	Secrets ports.Secrets
	// HTTP sends the requests; nil is http.DefaultClient. A copy of it that
	// follows no redirect is used.
	HTTP *http.Client
	// Ledger records the uses; nil records none.
	Ledger ports.UsageLedger
	// Now is the clock of the records; nil is time.Now.
	Now func() time.Time
	// MaxBytes is the largest document sent; 0 is DefaultMaxBytes.
	MaxBytes int64
	// MaxPages is the most pages an answer may hold; 0 is DefaultMaxPages.
	MaxPages int
	// Timeout bounds a call; 0 is DefaultTimeout.
	Timeout time.Duration
}

// Module is the module "mistral_ocr": it reads PDFs and images.
func Module(o Options) docrouter.Module {
	if o.HTTP == nil {
		o.HTTP = http.DefaultClient
	}
	o.HTTP = noRedirect(o.HTTP)
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.MaxBytes <= 0 {
		o.MaxBytes = DefaultMaxBytes
	}
	if o.MaxPages <= 0 {
		o.MaxPages = DefaultMaxPages
	}
	if o.Timeout <= 0 {
		o.Timeout = DefaultTimeout
	}
	r := &reader{opts: o}
	return docrouter.Module{ID: ModuleID, Supports: supports, Extract: r.extract}
}

func supports(t ports.DocumentType) bool {
	return t == ports.DocumentPDF || t == ports.DocumentImage
}

// reader is the module with its options normalised.
type reader struct {
	opts Options
}

// call is one read: the provider, the model and the key.
type call struct {
	provider ports.ProviderConfig
	model    string
	key      string
}

func (r *reader) extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
	c, err := r.resolve(ctx)
	if err != nil {
		return ports.ExtractedText{}, err
	}
	if int64(len(data)) > r.opts.MaxBytes {
		return ports.ExtractedText{}, tooLarge(r.opts.MaxBytes>>20, "mib",
			fmt.Errorf("mistralocr: %d bytes, more than %d", len(data), r.opts.MaxBytes))
	}
	doc, err := document(data, mediaType)
	if err != nil {
		return ports.ExtractedText{}, err
	}
	pages, err := r.send(ctx, c, doc)
	if err != nil {
		return ports.ExtractedText{}, err
	}
	r.record(ctx, c)
	if len(pages) > r.opts.MaxPages {
		err := tooLarge(int64(r.opts.MaxPages), "pages",
			fmt.Errorf("mistralocr: %d pages, more than %d", len(pages), r.opts.MaxPages))
		// The document has left the machine: its refusal is logged.
		warn(c.provider.ID, http.StatusOK, err)
		return ports.ExtractedText{}, err
	}
	text := ports.ExtractedText{Pages: pages, Text: strings.Join(pages, "\n\n")}
	if strings.TrimSpace(text.Text) == "" {
		return text, fmt.Errorf("mistralocr: %d pages without text: %w", len(pages), ports.ErrDocumentNoText)
	}
	return text, nil
}

// resolve is the call of the current choice, refused before anything is
// sent: no choice is not configured; an unknown provider, one that is not
// OpenAI-compatible or has no address, or a missing key are the settings
// codes of the provider.
func (r *reader) resolve(ctx context.Context) (call, error) {
	var cfg Config
	if r.opts.Config != nil {
		cfg = r.opts.Config()
	}
	if !cfg.Chosen() {
		return call{}, fmt.Errorf("mistralocr: no provider chosen: %w", ports.ErrModuleNotConfigured)
	}
	id := cfg.Provider
	var (
		p  ports.ProviderConfig
		ok bool
	)
	if r.opts.Provider != nil {
		p, ok = r.opts.Provider(id)
	}
	if !ok {
		return call{}, errcode.Wrap(errcode.SettingsUnknownProvider,
			fmt.Errorf("mistralocr: no provider %q in the settings", id), "id", id)
	}
	if p.Kind != "openai" || strings.TrimSpace(p.BaseURL) == "" {
		return call{}, unsupported(id, fmt.Errorf("mistralocr: provider of kind %q at %q", p.Kind, p.BaseURL))
	}
	key, err := r.key(ctx, p)
	if err != nil {
		return call{}, err
	}
	model := cfg.Model
	if model == "" {
		model = DefaultModel
	}
	return call{provider: p, model: model, key: key}, nil
}

// key is the provider's key: Mistral takes no request without one.
func (r *reader) key(ctx context.Context, p ports.ProviderConfig) (string, error) {
	missing := func(cause error) error {
		return errcode.Wrap(errcode.SettingsProviderKeyMissing, fmt.Errorf("mistralocr: key: %w", cause), "id", p.ID)
	}
	if p.APIKey == "" || r.opts.Secrets == nil {
		return "", missing(errors.New("no key reference or no keychain"))
	}
	key, err := r.opts.Secrets.Get(ctx, p.APIKey)
	if err != nil {
		return "", missing(err)
	}
	if key == "" {
		return "", missing(errors.New("empty key"))
	}
	return key, nil
}

// document is the document of the request: a PDF as a document, an image
// as an image, both as data URLs.
func document(data []byte, mediaType string) (ocrDocument, error) {
	base, _, _ := strings.Cut(mediaType, ";")
	base = strings.ToLower(strings.TrimSpace(base))
	url := "base64," + base64.StdEncoding.EncodeToString(data)
	switch docrouter.TypeOf(mediaType) {
	case ports.DocumentPDF:
		return ocrDocument{Type: "document_url", DocumentURL: "data:application/pdf;" + url}, nil
	case ports.DocumentImage:
		return ocrDocument{Type: "image_url", ImageURL: "data:" + base + ";" + url}, nil
	default:
		return ocrDocument{}, fmt.Errorf("mistralocr: %s is neither a PDF nor an image: %w", base, ports.ErrModuleNotConfigured)
	}
}

// record is the use of a successful call: remote, without tokens, at an
// unknown cost. A ledger that fails costs the user nothing but the line.
func (r *reader) record(ctx context.Context, c call) {
	if r.opts.Ledger == nil {
		return
	}
	err := r.opts.Ledger.RecordUsage(ctx, ports.UsageRecord{
		At: r.opts.Now(), Provider: c.provider.ID, Model: c.model,
	})
	if err != nil {
		slog.Warn("document analysis: usage not recorded", "module", ModuleID, "provider", c.provider.ID, "err", err)
	}
}

func tooLarge(limit int64, unit string, cause error) error {
	return errcode.Wrap(errcode.DocumentAnalysisTooLarge,
		fmt.Errorf("%w: %w", cause, ports.ErrDocumentUnreadable),
		"limit", strconv.FormatInt(limit, 10), "unit", unit)
}

func unsupported(id string, cause error) error {
	return errcode.Wrap(errcode.SettingsProviderUnsupported, cause,
		"id", id, "capability", string(ports.CapabilityDocumentAnalysis))
}

// warn logs a failed call: the module, the provider, the status, the code
// and the error; never the document, its text, nor the key.
func warn(id string, status int, err error) {
	attrs := []any{"capability", string(ports.CapabilityDocumentAnalysis), "module", ModuleID, "provider", id, "status", status}
	if coded, ok := errcode.As(err); ok {
		attrs = append(attrs, "code", string(coded.Code), "err", coded.Cause())
	} else {
		attrs = append(attrs, "err", err)
	}
	slog.Warn("document analysis: Mistral OCR failed", attrs...)
}
