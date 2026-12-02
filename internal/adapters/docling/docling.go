// Package docling reads documents on a docling-serve instance: the
// Documents upstream of the Kleia toolkit gateway (Extractor, ADR 0084).
// The desktop no longer reaches docling-serve itself (ADR 0086). A PDF, an
// image or an Office document is posted as a multipart form to
// <URL>/v1/convert/file, asking for Markdown with OCR, with the optional
// API key from the keychain in the X-Api-Key header; the Markdown it
// returns (document.md_content) is the text of the document.
//
// The endpoint is read at each call (Options.Config): an endpoint without
// an address is not configured. Nothing is retried, redirects are refused,
// and one warning is logged per failed call, never with the document, its
// text or the key. The Markdown is document content: untrusted.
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
	// mebibyte is one MiB.
	mebibyte = 1 << 20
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
func Module(options Options) docrouter.Module {
	converter := &converter{options: options, id: options.ID, maxBytes: options.MaxBytes, timeout: options.Timeout}
	if converter.id == "" {
		converter.id = ID
	}
	if converter.maxBytes <= 0 {
		converter.maxBytes = DefaultMaxBytes
	}
	if converter.timeout <= 0 {
		converter.timeout = DefaultTimeout
	}
	client := http.DefaultClient
	if options.HTTP != nil {
		client = options.HTTP
	}
	refusing := *client
	refusing.CheckRedirect = func(*http.Request, []*http.Request) error { return errRedirect }
	converter.client = &refusing
	return docrouter.Module{ID: converter.id, Supports: Supports, Extract: converter.extract}
}

// Extractor is docling-serve at url, with no key, as a
// ports.TextExtractor: the Documents upstream of the toolkit gateway
// (ADR 0084), its failures named options.ID (ports.KleiaToolkit there).
// options.Config is ignored.
func Extractor(url string, options Options) ports.TextExtractor {
	options.Config = func() Config { return Config{URL: url} }
	return extractorFunc(Module(options).Extract)
}

type extractorFunc func(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error)

func (extract extractorFunc) Extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
	return extract(ctx, data, mediaType)
}

// Supports tells the document types docling-serve reads: PDF, images and
// Office documents.
func Supports(documentType ports.DocumentType) bool {
	return documentType == ports.DocumentPDF || documentType == ports.DocumentImage || documentType == ports.DocumentOffice
}

type converter struct {
	options  Options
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

func (converter *converter) extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
	var config Config
	if converter.options.Config != nil {
		config = converter.options.Config()
	}
	if strings.TrimSpace(config.URL) == "" {
		return ports.ExtractedText{}, fmt.Errorf("docling: no address: %w", ports.ErrModuleNotConfigured)
	}
	text, status, err := converter.convert(ctx, config, data, mediaType)
	switch {
	case err == nil, errors.Is(err, ports.ErrDocumentNoText):
		return text, err
	case ctx.Err() != nil:
		return ports.ExtractedText{}, fmt.Errorf("docling: %w", ctx.Err())
	}
	warn(converter.id, status, err)
	return ports.ExtractedText{}, err
}

// convert checks the call, sends the document and reads the answer.
// status is docling-serve's HTTP status, zero when none came.
func (converter *converter) convert(ctx context.Context, config Config, data []byte, mediaType string) (ports.ExtractedText, int, error) {
	endpoint, err := endpointOf(config.URL)
	if err != nil {
		return ports.ExtractedText{}, 0, err
	}
	if int64(len(data)) > converter.maxBytes {
		return ports.ExtractedText{}, 0, converter.tooLarge(fmt.Errorf("docling: %d bytes: %w", len(data), ports.ErrDocumentUnreadable))
	}
	key, err := converter.key(ctx, config.APIKey)
	if err != nil {
		return ports.ExtractedText{}, 0, err
	}
	body, contentType, size := form(data, fileName(mediaType))
	callCtx, cancel := context.WithTimeout(ctx, converter.timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(callCtx, http.MethodPost, endpoint, body)
	if err != nil {
		return ports.ExtractedText{}, 0, errcode.Wrap(errcode.SettingsInvalidURL, fmt.Errorf("docling: request: %w", err))
	}
	request.ContentLength = size
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Accept", "application/json")
	if key != "" {
		request.Header.Set("X-Api-Key", key)
	}
	response, err := converter.client.Do(request)
	if err != nil {
		return ports.ExtractedText{}, 0, unreachable(converter.id, fmt.Errorf("docling: %w", err))
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode/100 != 2 {
		// The body of a failure says nothing the status does not: a bounded
		// part is drained, and the status mapped.
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxFailure))
		return ports.ExtractedText{}, response.StatusCode, converter.statusError(response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		return ports.ExtractedText{}, response.StatusCode, unreachable(converter.id, fmt.Errorf("docling: answer: %w", err))
	}
	text, err := read(converter.id, raw)
	return text, response.StatusCode, err
}

// read is the text of a successful answer.
func read(id string, raw []byte) (ports.ExtractedText, error) {
	var answer answer
	if err := json.Unmarshal(raw, &answer); err != nil {
		return ports.ExtractedText{}, unreachable(id, fmt.Errorf("docling: answer not JSON: %w", err))
	}
	if answer.Status != "success" {
		return ports.ExtractedText{}, fmt.Errorf("docling: conversion %q: %w", answer.Status, ports.ErrDocumentUnreadable)
	}
	if answer.Document.MarkdownContent == nil || strings.TrimSpace(*answer.Document.MarkdownContent) == "" {
		return ports.ExtractedText{}, fmt.Errorf("docling: no Markdown: %w", ports.ErrDocumentNoText)
	}
	return ports.ExtractedText{Text: *answer.Document.MarkdownContent}, nil
}

// endpointOf is the conversion endpoint under an address; an address that
// is not an http(s) URL is settings.invalid_url.
func endpointOf(raw string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(raw), "/")
	parsed, err := url.Parse(base)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("docling: endpoint address: %w", errcode.New(errcode.SettingsInvalidURL))
	}
	return base + convertPath, nil
}

// key is the API key; "" when the endpoint has none.
func (converter *converter) key(ctx context.Context, ref ports.SecretRef) (string, error) {
	if ref == "" {
		return "", nil
	}
	if converter.options.Secrets == nil {
		return "", keyMissing(converter.id, errors.New("docling: no keychain"))
	}
	key, err := converter.options.Secrets.Get(ctx, ref)
	if err != nil {
		return "", keyMissing(converter.id, fmt.Errorf("docling: key: %w", err))
	}
	return key, nil
}

// statusError maps a failed status to the error of the call (ADR 0057).
func (converter *converter) statusError(status int) error {
	cause := fmt.Errorf("docling: status %d", status)
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return errcode.Wrap(errcode.SettingsProviderUnauthorized, cause, "id", converter.id)
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		// An older docling-serve, with only /v1alpha.
		return errcode.Wrap(errcode.SettingsProviderUnsupported, cause,
			"id", converter.id, "capability", string(ports.CapabilityDocumentAnalysis))
	case http.StatusRequestEntityTooLarge:
		return converter.tooLarge(fmt.Errorf("%w: %w", cause, ports.ErrDocumentUnreadable))
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return fmt.Errorf("%w: %w", cause, ports.ErrDocumentUnreadable)
	}
	return unreachable(converter.id, cause)
}

// tooLarge is document_analysis.too_large at the configured limit, in
// whole MiB rounded up (never 0).
func (converter *converter) tooLarge(cause error) error {
	return errcode.Wrap(errcode.DocumentAnalysisTooLarge, cause,
		"limit", strconv.FormatInt((converter.maxBytes+mebibyte-1)/mebibyte, 10), "unit", "mib")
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
	form := multipart.NewWriter(&head)
	// Writes to a bytes.Buffer do not fail.
	_ = form.WriteField("to_formats", "md")
	_ = form.WriteField("do_ocr", "true")
	// The images as placeholders: no base64 image in the Markdown.
	_ = form.WriteField("image_export_mode", "placeholder")
	_, _ = form.CreateFormFile("files", name)
	prefix := bytes.Clone(head.Bytes())
	head.Reset()
	_ = form.Close()
	tail.Write(head.Bytes())
	size := int64(len(prefix) + len(data) + tail.Len())
	return io.MultiReader(bytes.NewReader(prefix), bytes.NewReader(data), &tail), form.FormDataContentType(), size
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
	if extension, ok := extensions[strings.ToLower(strings.TrimSpace(base))]; ok {
		return "document." + extension
	}
	return "document"
}

// warn logs a failed call of the module id: the capability, the module,
// the status and the error; never the document, its text, nor the key.
func warn(id string, status int, err error) {
	attributes := []any{"capability", string(ports.CapabilityDocumentAnalysis), "module", id, "provider", id, "status", status}
	if coded, ok := errcode.As(err); ok {
		attributes = append(attributes, "code", string(coded.Code))
		if coded.Cause() != nil {
			err = coded.Cause()
		}
	}
	slog.Warn("document analysis: docling failed", append(attributes, "err", err)...)
}
