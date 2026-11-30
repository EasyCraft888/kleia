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
	options   Options
	maxUpload int64
}

// Send uploads the pieces one after another and merges the answers. The
// key is read first; the first request that fails ends the call, logged
// once (never a cancel).
func (sender *httpSender) Send(ctx context.Context, pieces []Piece, request ports.TranscribeRequest, report func(int)) (ports.Transcript, error) {
	key, err := sender.key(ctx)
	if err != nil {
		warn(sender.options.Provider.ID, 0, err)
		return ports.Transcript{}, err
	}
	language := strings.ToLower(strings.TrimSpace(request.Language))
	format := formatVerbose
	var transcript ports.Transcript
	for i, piece := range pieces {
		reply, status, err := sender.upload(ctx, key, piece, language, format)
		if errors.Is(err, errFormatRefused) && i == 0 {
			format = formatJSON // once per call: the same provider, the same model
			reply, status, err = sender.upload(ctx, key, piece, language, format)
		}
		if errors.Is(err, errFormatRefused) {
			err = fmt.Errorf("%w: %w", ports.ErrTranscriberUnavailable, err)
		}
		if err != nil {
			if ctx.Err() != nil {
				return ports.Transcript{}, fmt.Errorf("remotetranscriber: %w", ctx.Err())
			}
			warn(sender.options.Provider.ID, status, err)
			return ports.Transcript{}, err
		}
		merge(&transcript, reply, piece, format == formatJSON)
		report(100 * (i + 1) / len(pieces))
	}
	if transcript.Language == "" {
		transcript.Language = language
	}
	return transcript, nil
}

// key is the provider's key; "" when it has none to send.
func (sender *httpSender) key(ctx context.Context) (string, error) {
	ref := sender.options.Provider.APIKey
	if ref == "" {
		return "", nil
	}
	if sender.options.Secrets == nil {
		return "", keyMissing(sender.options.Provider.ID, errors.New("remotetranscriber: no keychain"))
	}
	key, err := sender.options.Secrets.Get(ctx, ref)
	if err != nil {
		return "", keyMissing(sender.options.Provider.ID, err)
	}
	return key, nil
}

// merge adds an answer to the transcript, its times moved by the offset of
// its piece. A json answer is one segment, timed by its piece.
func merge(transcript *ports.Transcript, reply answer, piece Piece, plain bool) {
	reported := time.Duration(0)
	if reply.Duration != nil {
		reported = seconds(*reply.Duration)
	}
	length := piece.Duration
	if length == 0 {
		length = reported
	}
	transcript.Duration += length
	if transcript.Language == "" {
		transcript.Language = languageCode(reply.Language)
	}
	if plain || (len(reply.Segments) == 0 && strings.TrimSpace(reply.Text) != "") {
		if strings.TrimSpace(reply.Text) != "" {
			transcript.Segments = append(transcript.Segments, ports.TranscriptSegment{Start: piece.Offset, End: piece.Offset + length, Text: reply.Text})
		}
		return
	}
	for _, segment := range reply.Segments {
		transcript.Segments = append(transcript.Segments, ports.TranscriptSegment{
			Start: piece.Offset + seconds(segment.Start), End: piece.Offset + seconds(segment.End), Text: segment.Text,
		})
	}
}

func seconds(value float64) time.Duration { return time.Duration(value * float64(time.Second)) }

// upload sends one piece and reads its answer. status is the provider's
// HTTP status, zero when none came.
func (sender *httpSender) upload(ctx context.Context, key string, piece Piece, language, format string) (answer, int, error) {
	body, contentType, err := form(sender.options.Model, format, language, piece)
	if err != nil {
		return answer{}, 0, fmt.Errorf("remotetranscriber: form: %w: %w", ports.ErrTranscriberUnavailable, err)
	}
	url := strings.TrimRight(sender.options.Provider.BaseURL, "/") + "/audio/transcriptions"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return answer{}, 0, unsupported(sender.options.Provider.ID, fmt.Errorf("remotetranscriber: address: %w: %w", ports.ErrTranscriberUnavailable, err))
	}
	request.Header.Set("Content-Type", contentType)
	if key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	response, err := sender.options.HTTP.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return answer{}, 0, fmt.Errorf("remotetranscriber: %w", ctx.Err())
		}
		return answer{}, 0, errcode.Wrap(errcode.SettingsProviderUnreachable,
			fmt.Errorf("remotetranscriber: %w: %w", ports.ErrTranscriberUnavailable, err), "id", sender.options.Provider.ID)
	}
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		if ctx.Err() != nil {
			return answer{}, response.StatusCode, fmt.Errorf("remotetranscriber: %w", ctx.Err())
		}
		return answer{}, response.StatusCode, fmt.Errorf("remotetranscriber: answer: %w: %w", ports.ErrTranscriberUnavailable, err)
	}
	if response.StatusCode/100 != 2 {
		return answer{}, response.StatusCode, sender.statusError(response.StatusCode, data)
	}
	var reply answer
	if err := json.Unmarshal(data, &reply); err != nil {
		return answer{}, response.StatusCode, fmt.Errorf("remotetranscriber: answer not JSON: %w: %w", ports.ErrTranscriberUnavailable, err)
	}
	return reply, response.StatusCode, nil
}

// form is the multipart body of a request.
func form(model, format, language string, piece Piece) ([]byte, string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	fields := [][2]string{{"model", model}, {"response_format", format}}
	if language != "" {
		fields = append(fields, [2]string{"language", language})
	}
	for _, field := range fields {
		if err := writer.WriteField(field[0], field[1]); err != nil {
			return nil, "", fmt.Errorf("%s: %w", field[0], err)
		}
	}
	file, err := writer.CreateFormFile("file", "audio."+piece.Format)
	if err != nil {
		return nil, "", fmt.Errorf("file: %w", err)
	}
	if _, err := file.Write(piece.Data); err != nil {
		return nil, "", fmt.Errorf("file: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, "", fmt.Errorf("close: %w", err)
	}
	return body.Bytes(), writer.FormDataContentType(), nil
}

// statusError maps a failed status to the error of the call. Every one
// keeps a sentinel of the port; the settings codes and the upload limit
// say what the user can do.
func (sender *httpSender) statusError(status int, body []byte) error {
	var failure apiError
	_ = json.Unmarshal(body, &failure) // a body that is not an error object has no parameter and no code
	parameter, code := failure.Error.Param, failure.Error.Code
	cause := fmt.Errorf("remotetranscriber: status %d (param %q, code %q): %w", status, parameter, code, ports.ErrTranscriberUnavailable)
	id := sender.options.Provider.ID
	switch {
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return errcode.Wrap(errcode.SettingsProviderUnauthorized, cause, "id", id)
	case status == http.StatusNotFound && code == "model_not_found":
		return cause
	case status == http.StatusNotFound, status == http.StatusMethodNotAllowed:
		return unsupported(id, cause)
	case status == http.StatusRequestEntityTooLarge:
		// The provider's own limit is lower than the configured one.
		return errcode.Wrap(errcode.TranscriptionFileTooLarge, cause, "limit", limitMiB(sender.maxUpload), "source", "provider")
	case status == http.StatusBadRequest && parameter == "response_format":
		return fmt.Errorf("remotetranscriber: status %d: %w", status, errFormatRefused)
	case status == http.StatusBadRequest && (parameter == "language" || code == "unsupported_language"):
		return fmt.Errorf("remotetranscriber: status %d (param %q, code %q): %w", status, parameter, code, ports.ErrLanguageUnsupported)
	}
	return cause
}

// warn logs a failed call: the provider, the status, the error; never the
// recording, its text, nor the key.
func warn(id string, status int, err error) {
	attributes := []any{"capability", string(ports.CapabilityTranscription), "provider", id, "status", status}
	if coded, ok := errcode.As(err); ok && coded.Cause() != nil {
		// A coded error's text is its code alone: its cause says why.
		attributes = append(attributes, "code", string(coded.Code), "err", coded.Cause())
	} else {
		attributes = append(attributes, "err", err)
	}
	slog.Warn("transcription: remote provider failed", attributes...)
}
