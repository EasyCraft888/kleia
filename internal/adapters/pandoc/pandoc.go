// Package pandoc is the EPUB conversion of the Kleia toolkit (ADR 0067):
// an EPUB book is posted to <toolkit>/v1/convert/epub, the toolkit's route
// to pandoc-server, through its JSON API ({"text": <base64 bytes>, "from":
// "epub", "to": "json"}); the pandoc AST it returns is split into
// chapters at each level-1 header.
//
// Before anything is sent, the book's zip directory is checked for DRM
// (Protected): a protected book is ports.ErrDocumentEncrypted and never
// leaves the computer. Nothing is retried, redirects are refused, and one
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
	// ConvertPath is the toolkit's route to pandoc-server.
	ConvertPath = "/v1/convert/epub"
	// DefaultMaxBytes is the size limit of a book when none is set.
	DefaultMaxBytes = 100 << 20
	// DefaultTimeout is how long a conversion may take when none is set.
	DefaultTimeout = 300 * time.Second
	// maxAnswer bounds what is read of an answer.
	maxAnswer = 64 << 20
	// maxFailure bounds what is read of a failed answer.
	maxFailure = 64 << 10
	mib        = 1 << 20
)

// Options configure the converter.
type Options struct {
	// ID is the provider id of its failures (the toolkit's module).
	ID string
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
	client   *http.Client
	maxBytes int64
	timeout  time.Duration
}

var errRedirect = errors.New("pandoc: redirect refused")

// New is the converter of these options.
func New(o Options) *Converter {
	c := &Converter{id: o.ID, maxBytes: o.MaxBytes, timeout: o.Timeout}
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
	return c
}

// envelope is pandoc-server's JSON answer: the output on success, the
// error of a conversion that failed (with status 200).
type envelope struct {
	Output *string `json:"output"`
	Base64 bool    `json:"base64"`
	Error  *string `json:"error"`
}

// Extract is the text of the EPUB data, chapter by chapter, converted by
// the pandoc-server behind the toolkit at baseURL. A book protected by
// DRM, or not a zip, is refused before anything is sent.
func (c *Converter) Extract(ctx context.Context, baseURL string, data []byte) (ports.ExtractedText, error) {
	endpoint, err := endpointOf(baseURL)
	if err != nil {
		return ports.ExtractedText{}, err
	}
	if int64(len(data)) > c.maxBytes {
		return ports.ExtractedText{}, c.tooLarge(fmt.Errorf("pandoc: %d bytes: %w", len(data), ports.ErrDocumentUnreadable))
	}
	if err := Protected(data); err != nil {
		return ports.ExtractedText{}, err
	}
	text, status, err := c.convert(ctx, endpoint, data)
	switch {
	case err == nil, errors.Is(err, ports.ErrDocumentNoText):
		return text, err
	case ctx.Err() != nil:
		return ports.ExtractedText{}, fmt.Errorf("pandoc: %w", ctx.Err())
	}
	warn(c.id, status, err)
	return ports.ExtractedText{}, err
}

// convert sends the book and reads the answer; status is pandoc-server's
// HTTP status, zero when none came.
func (c *Converter) convert(ctx context.Context, endpoint string, data []byte) (ports.ExtractedText, int, error) {
	body := requestBody(data)
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return ports.ExtractedText{}, 0, errcode.Wrap(errcode.SettingsInvalidURL, fmt.Errorf("pandoc: request: %w", err))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return ports.ExtractedText{}, 0, c.failed(ctx, callCtx, fmt.Errorf("pandoc: %w", err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxFailure))
		return ports.ExtractedText{}, resp.StatusCode, c.statusError(resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return ports.ExtractedText{}, resp.StatusCode, c.failed(ctx, callCtx, fmt.Errorf("pandoc: answer: %w", err))
	}
	if len(raw) > maxAnswer {
		// The book's own size: skipped, never cut and read in part.
		return ports.ExtractedText{}, resp.StatusCode, c.tooLarge(fmt.Errorf("pandoc: answer over %d bytes: %w", maxAnswer, ports.ErrDocumentUnreadable))
	}
	text, err := c.read(raw)
	return text, resp.StatusCode, err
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
func (c *Converter) read(raw []byte) (ports.ExtractedText, error) {
	var e envelope
	if err := json.Unmarshal(raw, &e); err != nil {
		return ports.ExtractedText{}, c.unreachable(fmt.Errorf("pandoc: answer not JSON: %w", err))
	}
	if e.Error != nil {
		// pandoc could not read the book: its message is not kept, it may
		// quote the book.
		return ports.ExtractedText{}, fmt.Errorf("pandoc: conversion failed: %w", ports.ErrDocumentUnreadable)
	}
	if e.Output == nil || e.Base64 {
		return ports.ExtractedText{}, c.unreachable(errors.New("pandoc: answer without a text output"))
	}
	chapters, err := Chapters([]byte(*e.Output))
	if err != nil {
		return ports.ExtractedText{}, c.unreachable(err)
	}
	if len(chapters) == 0 {
		return ports.ExtractedText{}, fmt.Errorf("pandoc: no text: %w", ports.ErrDocumentNoText)
	}
	return ports.ExtractedText{Chapters: chapters}, nil
}

// endpointOf is the conversion endpoint under the toolkit's address; an
// address that is not an http(s) URL is settings.invalid_url.
func endpointOf(raw string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("pandoc: endpoint address: %w", errcode.New(errcode.SettingsInvalidURL))
	}
	return base + ConvertPath, nil
}

// statusError maps a failed status to the error of the call.
func (c *Converter) statusError(status int) error {
	cause := fmt.Errorf("pandoc: status %d", status)
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return errcode.Wrap(errcode.SettingsProviderUnauthorized, cause, "id", c.id)
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		// A toolkit older than ADR 0067, with no EPUB route.
		return errcode.Wrap(errcode.SettingsProviderUnsupported, cause,
			"id", c.id, "capability", string(ports.CapabilityDocumentAnalysis))
	case http.StatusRequestEntityTooLarge:
		return c.tooLarge(fmt.Errorf("%w: %w", cause, ports.ErrDocumentUnreadable))
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return fmt.Errorf("%w: %w", cause, ports.ErrDocumentUnreadable)
	}
	return c.unreachable(cause)
}

// tooLarge is document_analysis.too_large at the configured limit, in
// whole MiB rounded up (never 0).
func (c *Converter) tooLarge(cause error) error {
	return errcode.Wrap(errcode.DocumentAnalysisTooLarge, cause,
		"limit", strconv.FormatInt((c.maxBytes+mib-1)/mib, 10), "unit", "mib")
}

// failed is the failure of a call: a conversion that outlasted its own
// timeout, the caller's context still alive, is the book's (too large to
// convert in time); anything else is the toolkit's.
func (c *Converter) failed(ctx, callCtx context.Context, cause error) error {
	if ctx.Err() == nil && errors.Is(callCtx.Err(), context.DeadlineExceeded) {
		return c.tooLarge(fmt.Errorf("%w: %w", cause, ports.ErrDocumentUnreadable))
	}
	return c.unreachable(cause)
}

func (c *Converter) unreachable(cause error) error {
	return errcode.Wrap(errcode.SettingsProviderUnreachable, cause, "id", c.id)
}

// warn logs a failed call: the capability, the module, the status and the
// error; never the book nor its text.
func warn(id string, status int, err error) {
	attrs := []any{"capability", string(ports.CapabilityDocumentAnalysis), "module", id, "provider", id, "status", status}
	if coded, ok := errcode.As(err); ok {
		attrs = append(attrs, "code", string(coded.Code))
		if coded.Cause() != nil {
			err = coded.Cause()
		}
	}
	slog.Warn("document analysis: pandoc failed", append(attrs, "err", err)...)
}
