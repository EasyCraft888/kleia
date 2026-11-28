package remotetranscriber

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
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

const (
	formatVerbose = "verbose_json"
	formatJSON    = "json"
	// maxAnswer bounds what is read of an answer.
	maxAnswer = 16 << 20
)

// errFormatRefused is a 400 naming response_format: the model has no timed
// segments.
var errFormatRefused = errors.New("remotetranscriber: response_format refused")

// answer is the part of a transcription answer Kleia reads: json has only
// the text; verbose_json adds the language, the duration and the segments.
type answer struct {
	Text     string   `json:"text"`
	Language string   `json:"language"`
	Duration *float64 `json:"duration"`
	Segments []struct {
		Start float64 `json:"start"`
		End   float64 `json:"end"`
		Text  string  `json:"text"`
	} `json:"segments"`
}

// apiError is the error object of an OpenAI-compatible answer.
type apiError struct {
	Error struct {
		Param string `json:"param"`
		Code  string `json:"code"`
	} `json:"error"`
}

// httpSender is the sender of the OpenAI audio API: each piece posted to
// <BaseURL>/audio/transcriptions with the model and the provider's key.
type httpSender struct {
	opts      Options
	maxUpload int64
}

// Send uploads the pieces one after another and merges the answers. The
// key is read first; the first request that fails ends the call, logged
// once (never a cancel).
func (t *httpSender) Send(ctx context.Context, pieces []Piece, req ports.TranscribeRequest, report func(int)) (ports.Transcript, error) {
	key, err := t.key(ctx)
	if err != nil {
		warn(t.opts.Provider.ID, 0, err)
		return ports.Transcript{}, err
	}
	lang := strings.ToLower(strings.TrimSpace(req.Language))
	format := formatVerbose
	var tr ports.Transcript
	for i, p := range pieces {
		a, status, err := t.upload(ctx, key, p, lang, format)
		if errors.Is(err, errFormatRefused) && i == 0 {
			format = formatJSON // once per call: the same provider, the same model
			a, status, err = t.upload(ctx, key, p, lang, format)
		}
		if errors.Is(err, errFormatRefused) {
			err = fmt.Errorf("%w: %w", ports.ErrTranscriberUnavailable, err)
		}
		if err != nil {
			if ctx.Err() != nil {
				return ports.Transcript{}, fmt.Errorf("remotetranscriber: %w", ctx.Err())
			}
			warn(t.opts.Provider.ID, status, err)
			return ports.Transcript{}, err
		}
		merge(&tr, a, p, format == formatJSON)
		report(100 * (i + 1) / len(pieces))
	}
	if tr.Language == "" {
		tr.Language = lang
	}
	return tr, nil
}

// key is the provider's key; "" when it has none to send.
func (t *httpSender) key(ctx context.Context) (string, error) {
	ref := t.opts.Provider.APIKey
	if ref == "" {
		return "", nil
	}
	if t.opts.Secrets == nil {
		return "", keyMissing(t.opts.Provider.ID, errors.New("remotetranscriber: no keychain"))
	}
	key, err := t.opts.Secrets.Get(ctx, ref)
	if err != nil {
		return "", keyMissing(t.opts.Provider.ID, err)
	}
	return key, nil
}

// merge adds an answer to the transcript, its times moved by the offset of
// its piece. A json answer is one segment, timed by its piece.
func merge(tr *ports.Transcript, a answer, p Piece, plain bool) {
	reported := time.Duration(0)
	if a.Duration != nil {
		reported = seconds(*a.Duration)
	}
	length := p.Duration
	if length == 0 {
		length = reported
	}
	tr.Duration += length
	if tr.Language == "" {
		tr.Language = languageCode(a.Language)
	}
	if plain || (len(a.Segments) == 0 && strings.TrimSpace(a.Text) != "") {
		if strings.TrimSpace(a.Text) != "" {
			tr.Segments = append(tr.Segments, ports.TranscriptSegment{Start: p.Offset, End: p.Offset + length, Text: a.Text})
		}
		return
	}
	for _, s := range a.Segments {
		tr.Segments = append(tr.Segments, ports.TranscriptSegment{
			Start: p.Offset + seconds(s.Start), End: p.Offset + seconds(s.End), Text: s.Text,
		})
	}
}

func seconds(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

// upload sends one piece and reads its answer. status is the provider's
// HTTP status, zero when none came.
func (t *httpSender) upload(ctx context.Context, key string, p Piece, lang, format string) (answer, int, error) {
	body, contentType, err := form(t.opts.Model, format, lang, p)
	if err != nil {
		return answer{}, 0, fmt.Errorf("remotetranscriber: form: %w: %w", ports.ErrTranscriberUnavailable, err)
	}
	url := strings.TrimRight(t.opts.Provider.BaseURL, "/") + "/audio/transcriptions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return answer{}, 0, unsupported(t.opts.Provider.ID, fmt.Errorf("remotetranscriber: address: %w: %w", ports.ErrTranscriberUnavailable, err))
	}
	req.Header.Set("Content-Type", contentType)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := t.opts.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return answer{}, 0, fmt.Errorf("remotetranscriber: %w", ctx.Err())
		}
		return answer{}, 0, errcode.Wrap(errcode.SettingsProviderUnreachable,
			fmt.Errorf("remotetranscriber: %w: %w", ports.ErrTranscriberUnavailable, err), "id", t.opts.Provider.ID)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		if ctx.Err() != nil {
			return answer{}, resp.StatusCode, fmt.Errorf("remotetranscriber: %w", ctx.Err())
		}
		return answer{}, resp.StatusCode, fmt.Errorf("remotetranscriber: answer: %w: %w", ports.ErrTranscriberUnavailable, err)
	}
	if resp.StatusCode/100 != 2 {
		return answer{}, resp.StatusCode, t.statusError(resp.StatusCode, data)
	}
	var a answer
	if err := json.Unmarshal(data, &a); err != nil {
		return answer{}, resp.StatusCode, fmt.Errorf("remotetranscriber: answer not JSON: %w: %w", ports.ErrTranscriberUnavailable, err)
	}
	return a, resp.StatusCode, nil
}

// form is the multipart body of a request.
func form(model, format, lang string, p Piece) ([]byte, string, error) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	fields := [][2]string{{"model", model}, {"response_format", format}}
	if lang != "" {
		fields = append(fields, [2]string{"language", lang})
	}
	for _, f := range fields {
		if err := w.WriteField(f[0], f[1]); err != nil {
			return nil, "", fmt.Errorf("%s: %w", f[0], err)
		}
	}
	file, err := w.CreateFormFile("file", "audio."+p.Format)
	if err != nil {
		return nil, "", fmt.Errorf("file: %w", err)
	}
	if _, err := file.Write(p.Data); err != nil {
		return nil, "", fmt.Errorf("file: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, "", fmt.Errorf("close: %w", err)
	}
	return b.Bytes(), w.FormDataContentType(), nil
}

// statusError maps a failed status to the error of the call. Every one
// keeps a sentinel of the port; the settings codes and the upload limit
// say what the user can do.
func (t *httpSender) statusError(status int, body []byte) error {
	var e apiError
	_ = json.Unmarshal(body, &e) // a body that is not an error object has no param and no code
	param, code := e.Error.Param, e.Error.Code
	cause := fmt.Errorf("remotetranscriber: status %d (param %q, code %q): %w", status, param, code, ports.ErrTranscriberUnavailable)
	id := t.opts.Provider.ID
	switch {
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return errcode.Wrap(errcode.SettingsProviderUnauthorized, cause, "id", id)
	case status == http.StatusNotFound && code == "model_not_found":
		return cause
	case status == http.StatusNotFound, status == http.StatusMethodNotAllowed:
		return unsupported(id, cause)
	case status == http.StatusRequestEntityTooLarge:
		// The provider's own limit is lower than the configured one.
		return errcode.Wrap(errcode.TranscriptionFileTooLarge, cause, "limit", limitMiB(t.maxUpload), "source", "provider")
	case status == http.StatusBadRequest && param == "response_format":
		return fmt.Errorf("remotetranscriber: status %d: %w", status, errFormatRefused)
	case status == http.StatusBadRequest && (param == "language" || code == "unsupported_language"):
		return fmt.Errorf("remotetranscriber: status %d (param %q, code %q): %w", status, param, code, ports.ErrLanguageUnsupported)
	}
	return cause
}

// warn logs a failed call: the provider, the status, the error; never the
// recording, its text, nor the key.
func warn(id string, status int, err error) {
	attrs := []any{"capability", string(ports.CapabilityTranscription), "provider", id, "status", status}
	if coded, ok := errcode.As(err); ok && coded.Cause() != nil {
		// A coded error's text is its code alone: its cause says why.
		attrs = append(attrs, "code", string(coded.Code), "err", coded.Cause())
	} else {
		attrs = append(attrs, "err", err)
	}
	slog.Warn("transcription: remote provider failed", attrs...)
}
