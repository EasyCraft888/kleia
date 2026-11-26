package mistralocr

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// maxAnswer bounds what is read of an answer: a thousand pages of Markdown
// fit well within it.
const maxAnswer = 64 << 20

// ocrRequest is the body of POST <BaseURL>/ocr.
type ocrRequest struct {
	Model              string      `json:"model"`
	Document           ocrDocument `json:"document"`
	IncludeImageBase64 bool        `json:"include_image_base64"`
}

// ocrDocument is a document_url (a PDF) or an image_url (an image).
type ocrDocument struct {
	Type        string `json:"type"`
	DocumentURL string `json:"document_url,omitempty"`
	ImageURL    string `json:"image_url,omitempty"`
}

// ocrAnswer is the part of the answer Kleia reads.
type ocrAnswer struct {
	Pages []struct {
		Index    int    `json:"index"`
		Markdown string `json:"markdown"`
	} `json:"pages"`
}

// send posts the document and returns the Markdown of its pages, in
// order. A failure is logged once, never a cancellation.
func (r *reader) send(ctx context.Context, c call, doc ocrDocument) ([]string, error) {
	pages, status, err := r.post(ctx, c, doc)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("mistralocr: %w", ctx.Err())
		}
		warn(c.provider.ID, status, err)
		return nil, err
	}
	return pages, nil
}

// post is the request; status is the provider's HTTP status, zero when
// none came.
func (r *reader) post(ctx context.Context, c call, doc ocrDocument) ([]string, int, error) {
	id := c.provider.ID
	body, err := json.Marshal(ocrRequest{Model: c.model, Document: doc})
	if err != nil {
		return nil, 0, fmt.Errorf("mistralocr: request: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, r.opts.Timeout)
	defer cancel()
	url := strings.TrimRight(c.provider.BaseURL, "/") + "/ocr"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, 0, unsupported(id, fmt.Errorf("mistralocr: address: %w", err))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.key)
	resp, err := r.opts.HTTP.Do(req)
	if err != nil {
		// A dial failure or the timeout: the provider did not answer.
		return nil, 0, unreachable(id, fmt.Errorf("mistralocr: %w", err))
	}
	defer func() { _ = resp.Body.Close() }()
	if err := statusError(id, resp.StatusCode); err != nil {
		return nil, resp.StatusCode, err
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return nil, resp.StatusCode, unreachable(id, fmt.Errorf("mistralocr: answer: %w", err))
	}
	var a ocrAnswer
	if err := json.Unmarshal(data, &a); err != nil {
		return nil, resp.StatusCode, unreachable(id, fmt.Errorf("mistralocr: answer not JSON: %w", err))
	}
	sort.SliceStable(a.Pages, func(i, j int) bool { return a.Pages[i].Index < a.Pages[j].Index })
	pages := make([]string, len(a.Pages))
	for i, p := range a.Pages {
		pages[i] = p.Markdown
	}
	return pages, resp.StatusCode, nil
}

// statusError maps a failed status to the error of the call (ADR 0057). A
// redirect is never followed (noRedirect) and lands here too.
func statusError(id string, status int) error {
	if status/100 == 2 {
		return nil
	}
	cause := fmt.Errorf("mistralocr: status %d", status)
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return errcode.Wrap(errcode.SettingsProviderUnauthorized, cause, "id", id)
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return unsupported(id, cause)
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		// Mistral refused the document itself.
		return fmt.Errorf("%w: %w", cause, ports.ErrDocumentUnreadable)
	default:
		return unreachable(id, cause)
	}
}

func unreachable(id string, cause error) error {
	return errcode.Wrap(errcode.SettingsProviderUnreachable, cause, "id", id)
}

// noRedirect returns a shallow copy of client that follows no redirect: the
// document and the key never go to another address than the provider's.
func noRedirect(client *http.Client) *http.Client {
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}
