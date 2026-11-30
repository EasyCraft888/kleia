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
func (reader *reader) send(ctx context.Context, call call, source ocrDocument) ([]string, error) {
	pages, status, err := reader.post(ctx, call, source)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("mistralocr: %w", ctx.Err())
		}
		warn(call.provider.ID, status, err)
		return nil, err
	}
	return pages, nil
}

// post is the request; status is the provider's HTTP status, zero when
// none came.
func (reader *reader) post(ctx context.Context, call call, source ocrDocument) ([]string, int, error) {
	id := call.provider.ID
	body, err := json.Marshal(ocrRequest{Model: call.model, Document: source})
	if err != nil {
		return nil, 0, fmt.Errorf("mistralocr: request: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, reader.options.Timeout)
	defer cancel()
	url := strings.TrimRight(call.provider.BaseURL, "/") + "/ocr"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, 0, unsupported(id, fmt.Errorf("mistralocr: address: %w", err))
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Bearer "+call.key)
	response, err := reader.options.HTTP.Do(request)
	if err != nil {
		// A dial failure or the timeout: the provider did not answer.
		return nil, 0, unreachable(id, fmt.Errorf("mistralocr: %w", err))
	}
	defer func() { _ = response.Body.Close() }()
	if err := statusError(id, response.StatusCode); err != nil {
		return nil, response.StatusCode, err
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		return nil, response.StatusCode, unreachable(id, fmt.Errorf("mistralocr: answer: %w", err))
	}
	var answer ocrAnswer
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, response.StatusCode, unreachable(id, fmt.Errorf("mistralocr: answer not JSON: %w", err))
	}
	sort.SliceStable(answer.Pages, func(left, right int) bool { return answer.Pages[left].Index < answer.Pages[right].Index })
	pages := make([]string, len(answer.Pages))
	for i, page := range answer.Pages {
		pages[i] = page.Markdown
	}
	return pages, response.StatusCode, nil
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
	copied := *client
	copied.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &copied
}
