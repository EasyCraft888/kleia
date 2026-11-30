// Package pandoc is the EPUB conversion of the Kleia toolkit (ADR 0067,
// 0084): the toolkit gateway's Books upstream (ports.TextExtractor). An
// EPUB book is posted to pandoc-server's root, the URL given at
// construction, through its JSON API ({"text": <base64 bytes>, "from":
// "epub", "to": "json"}); the pandoc AST it returns is split into
// chapters at each level-1 header.
//
// Before anything is sent, the book's zip directory is checked for DRM
// (Protected): a protected book is ports.ErrDocumentEncrypted and is never
// sent. The desktop runs Protected too, before a book is uploaded. Nothing is retried, redirects are refused, and one
// warning is logged per failed call, never with the book or its text. The
// text is document content: untrusted.
package pandoc

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

const (
	// DefaultMaxBytes is the size limit of a book when none is set.
	DefaultMaxBytes = 100 << 20
	// DefaultTimeout is how long a conversion may take when none is set.
	DefaultTimeout = 300 * time.Second
	// maxAnswer bounds what is read of an answer.
	maxAnswer = 64 << 20
	// maxFailure bounds what is read of a failed answer.
	maxFailure = 64 << 10
	mebibyte   = 1 << 20
)

// Options configure the converter.
type Options struct {
	// ID is the provider id of its failures (the toolkit's module).
	ID string
	// URL is pandoc-server's address, posted to as it is: an http(s) URL.
	URL string
	// HTTP sends the requests; nil is http.DefaultClient. Its redirects
	// are refused whatever its CheckRedirect.
	HTTP *http.Client
	// MaxBytes is the size limit of a book; 0 is DefaultMaxBytes.
	MaxBytes int64
	// Timeout is how long a conversion may take; 0 is DefaultTimeout.
	Timeout time.Duration
}

// Converter converts EPUB books through pandoc-server.
type Converter struct {
	id       string
	endpoint string
	client   *http.Client
	maxBytes int64
	timeout  time.Duration
}

var errRedirect = errors.New("pandoc: redirect refused")

var _ ports.TextExtractor = (*Converter)(nil)

// New is the converter of these options; a URL that is not http(s) is
// settings.invalid_url.
func New(options Options) (*Converter, error) {
	endpoint, err := endpointOf(options.URL)
	if err != nil {
		return nil, err
	}
	converter := &Converter{id: options.ID, endpoint: endpoint, maxBytes: options.MaxBytes, timeout: options.Timeout}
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
	return converter, nil
}

// envelope is pandoc-server's JSON answer: the output on success, the
// error of a conversion that failed (with status 200).
type envelope struct {
	Output *string `json:"output"`
	Base64 bool    `json:"base64"`
	Error  *string `json:"error"`
}

// Extract is the text of the EPUB data, chapter by chapter, converted by
// pandoc-server; mediaType is not read (a book is all it converts). A book
// protected by DRM, or not a zip, is refused before anything is sent.
func (converter *Converter) Extract(ctx context.Context, data []byte, _ string) (ports.ExtractedText, error) {
	if int64(len(data)) > converter.maxBytes {
		return ports.ExtractedText{}, converter.tooLarge(fmt.Errorf("pandoc: %d bytes: %w", len(data), ports.ErrDocumentUnreadable))
	}
	if err := Protected(data); err != nil {
		return ports.ExtractedText{}, err
	}
	text, status, err := converter.convert(ctx, converter.endpoint, data)
	switch {
	case err == nil, errors.Is(err, ports.ErrDocumentNoText):
		return text, err
	case ctx.Err() != nil:
		return ports.ExtractedText{}, fmt.Errorf("pandoc: %w", ctx.Err())
	}
	warn(converter.id, status, err)
	return ports.ExtractedText{}, err
}

// convert sends the book and reads the answer; status is pandoc-server's
// HTTP status, zero when none came.
func (converter *Converter) convert(ctx context.Context, endpoint string, data []byte) (ports.ExtractedText, int, error) {
	body := requestBody(data)
	callCtx, cancel := context.WithTimeout(ctx, converter.timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(callCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return ports.ExtractedText{}, 0, errcode.Wrap(errcode.SettingsInvalidURL, fmt.Errorf("pandoc: request: %w", err))
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	response, err := converter.client.Do(request)
	if err != nil {
		return ports.ExtractedText{}, 0, converter.failed(ctx, callCtx, fmt.Errorf("pandoc: %w", err))
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode/100 != 2 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxFailure))
		return ports.ExtractedText{}, response.StatusCode, converter.statusError(response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer+1))
	if err != nil {
		return ports.ExtractedText{}, response.StatusCode, converter.failed(ctx, callCtx, fmt.Errorf("pandoc: answer: %w", err))
	}
	if len(raw) > maxAnswer {
		// The book's own size: skipped, never cut and read in part.
		return ports.ExtractedText{}, response.StatusCode, converter.tooLarge(fmt.Errorf("pandoc: answer over %d bytes: %w", maxAnswer, ports.ErrDocumentUnreadable))
	}
	text, err := converter.read(raw)
	return text, response.StatusCode, err
}

// requestBody is the JSON request of an EPUB conversion to the pandoc AST.
func requestBody(data []byte) []byte {
	const head, tail = `{"from":"epub","to":"json","text":"`, `"}`
	body := make([]byte, 0, len(head)+base64.StdEncoding.EncodedLen(len(data))+len(tail))
	body = append(body, head...)
	body = base64.StdEncoding.AppendEncode(body, data)
	return append(body, tail...)
}

// read is the text of a successful answer.
func (converter *Converter) read(raw []byte) (ports.ExtractedText, error) {
	var envelope envelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return ports.ExtractedText{}, converter.unreachable(fmt.Errorf("pandoc: answer not JSON: %w", err))
	}
	if envelope.Error != nil {
		// pandoc could not read the book: its message is not kept, it may
		// quote the book.
		return ports.ExtractedText{}, fmt.Errorf("pandoc: conversion failed: %w", ports.ErrDocumentUnreadable)
	}
	if envelope.Output == nil || envelope.Base64 {
		return ports.ExtractedText{}, converter.unreachable(errors.New("pandoc: answer without a text output"))
	}
	chapters, err := Chapters([]byte(*envelope.Output))
	if err != nil {
		return ports.ExtractedText{}, converter.unreachable(err)
	}
	if len(chapters) == 0 {
		return ports.ExtractedText{}, fmt.Errorf("pandoc: no text: %w", ports.ErrDocumentNoText)
	}
	return ports.ExtractedText{Chapters: chapters}, nil
}

// endpointOf is pandoc-server's address, as it is; one that is not an
// http(s) URL is settings.invalid_url.
func endpointOf(raw string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(raw), "/")
	parsed, err := url.Parse(base)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("pandoc: endpoint address: %w", errcode.New(errcode.SettingsInvalidURL))
	}
	return base, nil
}

// statusError maps a failed status to the error of the call.
func (converter *Converter) statusError(status int) error {
	cause := fmt.Errorf("pandoc: status %d", status)
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return errcode.Wrap(errcode.SettingsProviderUnauthorized, cause, "id", converter.id)
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		// Not a pandoc-server at that address.
		return errcode.Wrap(errcode.SettingsProviderUnsupported, cause,
			"id", converter.id, "capability", string(ports.CapabilityDocumentAnalysis))
	case http.StatusRequestEntityTooLarge:
		return converter.tooLarge(fmt.Errorf("%w: %w", cause, ports.ErrDocumentUnreadable))
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return fmt.Errorf("%w: %w", cause, ports.ErrDocumentUnreadable)
	}
	return converter.unreachable(cause)
}

// tooLarge is document_analysis.too_large at the configured limit, in
// whole MiB rounded up (never 0).
func (converter *Converter) tooLarge(cause error) error {
	return errcode.Wrap(errcode.DocumentAnalysisTooLarge, cause,
		"limit", strconv.FormatInt((converter.maxBytes+mebibyte-1)/mebibyte, 10), "unit", "mib")
}

// failed is the failure of a call: a conversion that outlasted its own
// timeout, the caller's context still alive, is the book's (too large to
// convert in time); anything else is the toolkit's.
func (converter *Converter) failed(ctx, callCtx context.Context, cause error) error {
	if ctx.Err() == nil && errors.Is(callCtx.Err(), context.DeadlineExceeded) {
		return converter.tooLarge(fmt.Errorf("%w: %w", cause, ports.ErrDocumentUnreadable))
	}
	return converter.unreachable(cause)
}

func (converter *Converter) unreachable(cause error) error {
	return errcode.Wrap(errcode.SettingsProviderUnreachable, cause, "id", converter.id)
}

// warn logs a failed call: the capability, the module, the status and the
// error; never the book nor its text.
func warn(id string, status int, err error) {
	attributes := []any{"capability", string(ports.CapabilityDocumentAnalysis), "module", id, "provider", id, "status", status}
	if coded, ok := errcode.As(err); ok {
		attributes = append(attributes, "code", string(coded.Code))
		if coded.Cause() != nil {
			err = coded.Cause()
		}
	}
	slog.Warn("document analysis: pandoc failed", append(attributes, "err", err)...)
}
