// Package docling is the document module "docling" of the router of
// document analysis (E38-8): a PDF, an image or an Office document is
// posted as a multipart form to <URL>/v1/convert/file of a docling-serve
// instance the user hosts, asking for Markdown with OCR, with the optional
// API key from the keychain in the X-Api-Key header; the Markdown it
// returns (document.md_content) is the text of the document.
//
// The endpoint is read at each call (Options.Config): an endpoint without
// an address is not configured, and the router tries the next module.
// Nothing is retried, redirects are refused, and one warning is logged per
// failed call, never with the document, its text or the key. The Markdown
// is document content: untrusted.
package docling

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/adapters/pandoc"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

const (
	// ID is the id of the module in the routing table, and the provider id
	// of its failures.
	ID = "docling"
	// DefaultMaxBytes is the size limit of a document when none is set.
	DefaultMaxBytes = 100 << 20
	// DefaultTimeout is how long a conversion may take when none is set:
	// docling-serve is slow on OCR.
	DefaultTimeout = 300 * time.Second
	// convertPath is the conversion endpoint of the docling-serve v1 API.
	convertPath = "/v1/convert/file"
	// maxAnswer bounds what is read of an answer.
	maxAnswer = 64 << 20
	// maxFailure bounds what is read of a failed answer.
	maxFailure = 64 << 10
	// mib is one MiB.
	mib = 1 << 20
)

// Config is the docling endpoint (ADR 0057), read at each call.
type Config struct {
	// URL is the address of docling-serve; empty: not configured.
	URL string
	// APIKey is the keychain reference of its key; empty: no key sent.
	APIKey ports.SecretRef
	// Trusted is the user's mark that the endpoint is this computer's for
	// the consent rule (ports.LeavesMachine); the module does not read it.
	Trusted bool
}

// Options configure the module.
type Options struct {
	// ID is the id of the module in the routing table, and the provider id
	// of its failures; empty is ID.
	ID string
	// Config is the endpoint, read at each call; nil is not configured.
	Config func() Config
	// Secrets holds the key (Config.APIKey).
	Secrets ports.Secrets
	// HTTP sends the requests; nil is http.DefaultClient. Its redirects
	// are refused whatever its CheckRedirect.
	HTTP *http.Client
	// MaxBytes is the size limit of a document; 0 is DefaultMaxBytes.
	MaxBytes int64
	// Timeout is how long a conversion may take; 0 is DefaultTimeout.
	Timeout time.Duration
}

// errRedirect is the refusal of a redirect.
var errRedirect = errors.New("docling: redirect refused")

// Module is the module "docling" (or Options.ID) over these options.
func Module(o Options) docrouter.Module {
	c := &converter{opts: o, id: o.ID, maxBytes: o.MaxBytes, timeout: o.Timeout}
	if c.id == "" {
		c.id = ID
	}
	if c.maxBytes <= 0 {
		c.maxBytes = DefaultMaxBytes
	}
	if c.timeout <= 0 {
		c.timeout = DefaultTimeout
	}
	client := http.DefaultClient
	if o.HTTP != nil {
		client = o.HTTP
	}
	refusing := *client
	refusing.CheckRedirect = func(*http.Request, []*http.Request) error { return errRedirect }
	c.client = &refusing
	return docrouter.Module{ID: c.id, Supports: Supports, Extract: c.extract}
}

// Toolkit is the document module of the Kleia toolkit t (ADR 0065): the
// module "docling" registered a second time, as ports.KleiaToolkit, on
// t.BaseURL() with no key, which also reads EPUB books through the
// toolkit's pandoc-server (ADR 0067, package pandoc): a book goes to
// <toolkit>/v1/convert/epub, every other type to docling-serve. It is
// remote when the documents it reads leave the machine (t.LeavesMachine):
// off loopback, unless t is trusted. The endpoint is t, fixed: Kleia
// builds the module again from the settings on every change, so the
// address it posts to is always the one its remote flag was judged on.
// o.ID and o.Config are ignored.
func Toolkit(t ports.ToolkitSettings, o Options) docrouter.Module {
	o.ID = ports.KleiaToolkit
	o.Config = func() Config { return Config{URL: t.BaseURL(), Trusted: t.Trusted} }
	m := Module(o)
	m.Remote = t.LeavesMachine()
	books := pandoc.New(pandoc.Options{ID: o.ID, HTTP: o.HTTP, MaxBytes: o.MaxBytes, Timeout: o.Timeout})
	documents := m.Extract
	m.Supports = func(dt ports.DocumentType) bool { return dt == ports.DocumentEbook || Supports(dt) }
	m.Extract = func(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
		if docrouter.TypeOf(mediaType) == ports.DocumentEbook {
			return books.Extract(ctx, t.BaseURL(), data) //nolint:wrapcheck // the converter's coded error, as is
		}
		return documents(ctx, data, mediaType)
	}
	return m
}

// Supports tells the document types docling-serve reads: PDF, images and
// Office documents.
func Supports(t ports.DocumentType) bool {
	return t == ports.DocumentPDF || t == ports.DocumentImage || t == ports.DocumentOffice
}

type converter struct {
	opts     Options
	id       string
	client   *http.Client
	maxBytes int64
	timeout  time.Duration
}

// answer is the part of a ConvertDocumentResponse Kleia reads.
type answer struct {
	Document struct {
		MarkdownContent *string `json:"md_content"`
	} `json:"document"`
	Status string `json:"status"`
}

func (c *converter) extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
	var cfg Config
	if c.opts.Config != nil {
		cfg = c.opts.Config()
	}
	if strings.TrimSpace(cfg.URL) == "" {
		return ports.ExtractedText{}, fmt.Errorf("docling: no address: %w", ports.ErrModuleNotConfigured)
	}
	text, status, err := c.convert(ctx, cfg, data, mediaType)
	switch {
	case err == nil, errors.Is(err, ports.ErrDocumentNoText):
		return text, err
	case ctx.Err() != nil:
		return ports.ExtractedText{}, fmt.Errorf("docling: %w", ctx.Err())
	}
	warn(c.id, status, err)
	return ports.ExtractedText{}, err
}

// convert checks the call, sends the document and reads the answer.
// status is docling-serve's HTTP status, zero when none came.
func (c *converter) convert(ctx context.Context, cfg Config, data []byte, mediaType string) (ports.ExtractedText, int, error) {
	endpoint, err := endpointOf(cfg.URL)
	if err != nil {
		return ports.ExtractedText{}, 0, err
	}
	if int64(len(data)) > c.maxBytes {
		return ports.ExtractedText{}, 0, c.tooLarge(fmt.Errorf("docling: %d bytes: %w", len(data), ports.ErrDocumentUnreadable))
	}
	key, err := c.key(ctx, cfg.APIKey)
	if err != nil {
		return ports.ExtractedText{}, 0, err
	}
	body, contentType, size := form(data, fileName(mediaType))
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, endpoint, body)
	if err != nil {
		return ports.ExtractedText{}, 0, errcode.Wrap(errcode.SettingsInvalidURL, fmt.Errorf("docling: request: %w", err))
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	if key != "" {
		req.Header.Set("X-Api-Key", key)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return ports.ExtractedText{}, 0, unreachable(c.id, fmt.Errorf("docling: %w", err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		// The body of a failure says nothing the status does not: a bounded
		// part is drained, and the status mapped.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxFailure))
		return ports.ExtractedText{}, resp.StatusCode, c.statusError(resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return ports.ExtractedText{}, resp.StatusCode, unreachable(c.id, fmt.Errorf("docling: answer: %w", err))
	}
	text, err := read(c.id, raw)
	return text, resp.StatusCode, err
}

// read is the text of a successful answer.
func read(id string, raw []byte) (ports.ExtractedText, error) {
	var a answer
	if err := json.Unmarshal(raw, &a); err != nil {
		return ports.ExtractedText{}, unreachable(id, fmt.Errorf("docling: answer not JSON: %w", err))
	}
	if a.Status != "success" {
		return ports.ExtractedText{}, fmt.Errorf("docling: conversion %q: %w", a.Status, ports.ErrDocumentUnreadable)
	}
	if a.Document.MarkdownContent == nil || strings.TrimSpace(*a.Document.MarkdownContent) == "" {
		return ports.ExtractedText{}, fmt.Errorf("docling: no Markdown: %w", ports.ErrDocumentNoText)
	}
	return ports.ExtractedText{Text: *a.Document.MarkdownContent}, nil
}

// endpointOf is the conversion endpoint under an address; an address that
// is not an http(s) URL is settings.invalid_url.
func endpointOf(raw string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("docling: endpoint address: %w", errcode.New(errcode.SettingsInvalidURL))
	}
	return base + convertPath, nil
}

// key is the API key; "" when the endpoint has none.
func (c *converter) key(ctx context.Context, ref ports.SecretRef) (string, error) {
	if ref == "" {
		return "", nil
	}
	if c.opts.Secrets == nil {
		return "", keyMissing(c.id, errors.New("docling: no keychain"))
	}
	key, err := c.opts.Secrets.Get(ctx, ref)
	if err != nil {
		return "", keyMissing(c.id, fmt.Errorf("docling: key: %w", err))
	}
	return key, nil
}

// statusError maps a failed status to the error of the call (ADR 0057).
func (c *converter) statusError(status int) error {
	cause := fmt.Errorf("docling: status %d", status)
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return errcode.Wrap(errcode.SettingsProviderUnauthorized, cause, "id", c.id)
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		// An older docling-serve, with only /v1alpha.
		return errcode.Wrap(errcode.SettingsProviderUnsupported, cause,
			"id", c.id, "capability", string(ports.CapabilityDocumentAnalysis))
	case http.StatusRequestEntityTooLarge:
		return c.tooLarge(fmt.Errorf("%w: %w", cause, ports.ErrDocumentUnreadable))
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return fmt.Errorf("%w: %w", cause, ports.ErrDocumentUnreadable)
	}
	return unreachable(c.id, cause)
}

// tooLarge is document_analysis.too_large at the configured limit, in
// whole MiB rounded up (never 0).
func (c *converter) tooLarge(cause error) error {
	return errcode.Wrap(errcode.DocumentAnalysisTooLarge, cause,
		"limit", strconv.FormatInt((c.maxBytes+mib-1)/mib, 10), "unit", "mib")
}

func unreachable(id string, cause error) error {
	return errcode.Wrap(errcode.SettingsProviderUnreachable, cause, "id", id)
}

func keyMissing(id string, cause error) error {
	return errcode.Wrap(errcode.SettingsProviderKeyMissing, cause, "id", id)
}

// form is the multipart body of a conversion: the document as the field
// files, Markdown asked for, with OCR and images as placeholders. The document is not copied: the
// body reads it between the form's head and tail.
func form(data []byte, name string) (io.Reader, string, int64) {
	var head, tail bytes.Buffer
	w := multipart.NewWriter(&head)
	// Writes to a bytes.Buffer do not fail.
	_ = w.WriteField("to_formats", "md")
	_ = w.WriteField("do_ocr", "true")
	// The images as placeholders: no base64 image in the Markdown.
	_ = w.WriteField("image_export_mode", "placeholder")
	_, _ = w.CreateFormFile("files", name)
	prefix := bytes.Clone(head.Bytes())
	head.Reset()
	_ = w.Close()
	tail.Write(head.Bytes())
	size := int64(len(prefix) + len(data) + tail.Len())
	return io.MultiReader(bytes.NewReader(prefix), bytes.NewReader(data), &tail), w.FormDataContentType(), size
}

// extensions name a document from its media type: docling-serve reads
// the format from the file name.
var extensions = map[string]string{
	"application/pdf": "pdf",
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   "docx",
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         "xlsx",
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": "pptx",
	"application/vnd.oasis.opendocument.text":                                   "odt",
	"application/vnd.oasis.opendocument.spreadsheet":                            "ods",
	"application/vnd.oasis.opendocument.presentation":                           "odp",
	"image/png":  "png",
	"image/jpeg": "jpg",
	"image/gif":  "gif",
	"image/webp": "webp",
	"image/tiff": "tiff",
	"image/bmp":  "bmp",
}

// fileName is the name the document is sent under: "document" and the
// extension of its media type ("document" alone for a type not known).
func fileName(mediaType string) string {
	base, _, _ := strings.Cut(mediaType, ";")
	if ext, ok := extensions[strings.ToLower(strings.TrimSpace(base))]; ok {
		return "document." + ext
	}
	return "document"
}

// warn logs a failed call of the module id: the capability, the module,
// the status and the error; never the document, its text, nor the key.
func warn(id string, status int, err error) {
	attrs := []any{"capability", string(ports.CapabilityDocumentAnalysis), "module", id, "provider", id, "status", status}
	if coded, ok := errcode.As(err); ok {
		attrs = append(attrs, "code", string(coded.Code))
		if coded.Cause() != nil {
			err = coded.Cause()
		}
	}
	slog.Warn("document analysis: docling failed", append(attrs, "err", err)...)
}
