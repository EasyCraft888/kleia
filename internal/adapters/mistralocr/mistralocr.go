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
func Module(options Options) docrouter.Module {
	if options.HTTP == nil {
		options.HTTP = http.DefaultClient
	}
	options.HTTP = noRedirect(options.HTTP)
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.MaxBytes <= 0 {
		options.MaxBytes = DefaultMaxBytes
	}
	if options.MaxPages <= 0 {
		options.MaxPages = DefaultMaxPages
	}
	if options.Timeout <= 0 {
		options.Timeout = DefaultTimeout
	}
	reader := &reader{options: options}
	return docrouter.Module{ID: ModuleID, Supports: supports, Extract: reader.extract}
}

func supports(documentType ports.DocumentType) bool {
	return documentType == ports.DocumentPDF || documentType == ports.DocumentImage
}

// reader is the module with its options normalised.
type reader struct {
	options Options
}

// call is one read: the provider, the model and the key.
type call struct {
	provider ports.ProviderConfig
	model    string
	key      string
}

func (reader *reader) extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
	call, err := reader.resolve(ctx)
	if err != nil {
		return ports.ExtractedText{}, err
	}
	if int64(len(data)) > reader.options.MaxBytes {
		return ports.ExtractedText{}, tooLarge(reader.options.MaxBytes>>20, "mib",
			fmt.Errorf("mistralocr: %d bytes, more than %d", len(data), reader.options.MaxBytes))
	}
	source, err := document(data, mediaType)
	if err != nil {
		return ports.ExtractedText{}, err
	}
	pages, err := reader.send(ctx, call, source)
	if err != nil {
		return ports.ExtractedText{}, err
	}
	reader.record(ctx, call)
	if len(pages) > reader.options.MaxPages {
		err := tooLarge(int64(reader.options.MaxPages), "pages",
			fmt.Errorf("mistralocr: %d pages, more than %d", len(pages), reader.options.MaxPages))
		// The document has left the machine: its refusal is logged.
		warn(call.provider.ID, http.StatusOK, err)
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
func (reader *reader) resolve(ctx context.Context) (call, error) {
	var config Config
	if reader.options.Config != nil {
		config = reader.options.Config()
	}
	if !config.Chosen() {
		return call{}, fmt.Errorf("mistralocr: no provider chosen: %w", ports.ErrModuleNotConfigured)
	}
	id := config.Provider
	var (
		provider ports.ProviderConfig
		ok       bool
	)
	if reader.options.Provider != nil {
		provider, ok = reader.options.Provider(id)
	}
	if !ok {
		return call{}, errcode.Wrap(errcode.SettingsUnknownProvider,
			fmt.Errorf("mistralocr: no provider %q in the settings", id), "id", id)
	}
	if provider.Kind != "openai" || strings.TrimSpace(provider.BaseURL) == "" {
		return call{}, unsupported(id, fmt.Errorf("mistralocr: provider of kind %q at %q", provider.Kind, provider.BaseURL))
	}
	key, err := reader.key(ctx, provider)
	if err != nil {
		return call{}, err
	}
	model := config.Model
	if model == "" {
		model = DefaultModel
	}
	return call{provider: provider, model: model, key: key}, nil
}

// key is the provider's key: Mistral takes no request without one.
func (reader *reader) key(ctx context.Context, provider ports.ProviderConfig) (string, error) {
	missing := func(cause error) error {
		return errcode.Wrap(errcode.SettingsProviderKeyMissing, fmt.Errorf("mistralocr: key: %w", cause), "id", provider.ID)
	}
	if provider.APIKey == "" || reader.options.Secrets == nil {
		return "", missing(errors.New("no key reference or no keychain"))
	}
	key, err := reader.options.Secrets.Get(ctx, provider.APIKey)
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
func (reader *reader) record(ctx context.Context, call call) {
	if reader.options.Ledger == nil {
		return
	}
	err := reader.options.Ledger.RecordUsage(ctx, ports.UsageRecord{
		At: reader.options.Now(), Provider: call.provider.ID, Model: call.model,
	})
	if err != nil {
		slog.Warn("document analysis: usage not recorded", "module", ModuleID, "provider", call.provider.ID, "err", err)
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
	attributes := []any{"capability", string(ports.CapabilityDocumentAnalysis), "module", ModuleID, "provider", id, "status", status}
	if coded, ok := errcode.As(err); ok {
		attributes = append(attributes, "code", string(coded.Code), "err", coded.Cause())
	} else {
		attributes = append(attributes, "err", err)
	}
	slog.Warn("document analysis: Mistral OCR failed", attributes...)
}
