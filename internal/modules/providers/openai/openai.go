// Package openai implements the LLM port for OpenAI-compatible APIs (Chat
// Completions in streaming): the OpenAI API, OpenRouter, LM Studio and
// Ollama locally, or any server that exposes /chat/completions. Only the
// base URL changes.
package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/easycraft/kleia/internal/modules/providers/external"
	"github.com/easycraft/kleia/internal/modules/providers/toolname"
	"github.com/easycraft/kleia/internal/ports"
)

// Defaults.
const (
	Provider             = "openai"
	DefaultContextWindow = 32_768
	maxErrorBody         = 4096
)

// Base URLs of the known providers.
const (
	APIURL        = "https://api.openai.com/v1"
	OpenRouterURL = "https://openrouter.ai/api/v1"
	LMStudioURL   = "http://localhost:1234/v1"
	OllamaURL     = "http://localhost:11434/v1"
)

// Config tunes the adapter.
type Config struct {
	// ProviderID is the id of the provider in the settings, named by every
	// failure of a completion (ports.ModelError); empty: none.
	ProviderID string
	BaseURL    string          // e.g. OpenRouterURL, LMStudioURL
	APIKey     ports.SecretRef // empty: no authentication (LM Studio)
	Model      string          // default model if the request does not specify one
	// Capabilities of the model; zero: tools supported, window of DefaultContextWindow.
	Capabilities *ports.Capabilities
	HTTPClient   *http.Client
}

// Adapter is the OpenAI-compatible adapter.
type Adapter struct {
	secrets    ports.Secrets
	cfg        Config
	client     *http.Client
	discovered atomic.Pointer[ports.Capabilities]
}

// New creates the adapter.
func New(secrets ports.Secrets, cfg Config) (*Adapter, error) {
	if cfg.BaseURL == "" {
		return nil, errors.New("openai: URL de base absente")
	}
	if cfg.APIKey != "" && secrets == nil {
		return nil, errors.New("openai: coffre-fort absent")
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{}
	}
	return &Adapter{secrets: secrets, cfg: cfg, client: client}, nil
}

// Capabilities implements ports.LLM.
func (a *Adapter) Capabilities() ports.Capabilities {
	if c := a.discovered.Load(); c != nil {
		return *c
	}
	if a.cfg.Capabilities != nil {
		return *a.cfg.Capabilities
	}
	return DefaultCapabilities()
}

// MaxImageSide is the long side an image is downscaled to for an
// OpenAI-compatible server: what the OpenAI API keeps of an image in high
// detail; local servers take it too.
const MaxImageSide = 2048

// DefaultCapabilities are the capabilities of a model whose server reports
// nothing: tools, no native attachment, a window of DefaultContextWindow,
// images counted by the OpenAI rule (tiles; E17-15). A server that reports
// its models (LM Studio, Ollama, OpenRouter) gets no rule: its images are
// counted by the default one.
func DefaultCapabilities() ports.Capabilities {
	return ports.Capabilities{Tools: true, ContextWindow: DefaultContextWindow, MaxImageSide: MaxImageSide, ImageTokens: ports.ImageTokensTiles}
}

// Complete implements ports.LLM.
func (a *Adapter) Complete(ctx context.Context, req ports.Request) (<-chan ports.Event, error) {
	body, err := json.Marshal(a.request(req))
	if err != nil {
		return nil, a.modelError(fmt.Errorf("openai: request: %w", err))
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, a.modelError(fmt.Errorf("openai: request: %w", err))
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	if a.cfg.APIKey != "" {
		key, err := a.secrets.Get(ctx, a.cfg.APIKey)
		switch {
		case errors.Is(err, ports.ErrSecretNotFound):
			// A key missing from the vault is a refused key: nothing is sent.
			return nil, a.modelError(fmt.Errorf("%w: openai: reading the key: %w", ports.ErrModelUnauthorized, err))
		case err != nil:
			return nil, a.modelError(fmt.Errorf("openai: reading the key: %w", err))
		case key == "":
			// A provider that takes a key, with an empty one: refused, nothing is sent.
			return nil, a.modelError(fmt.Errorf("%w: openai: empty key", ports.ErrModelUnauthorized))
		}
		httpReq.Header.Set("Authorization", "Bearer "+key)
	}

	out := make(chan ports.Event)
	go func() {
		defer close(out)
		send := func(e ports.Event) bool {
			// Every failure names the provider.
			if failure, ok := e.(ports.Failure); ok {
				failure.Err = a.modelError(failure.Err)
				e = failure
			}
			select {
			case out <- e:
				return true
			case <-ctx.Done():
				return false
			}
		}
		resp, err := a.client.Do(httpReq)
		if err != nil {
			if ctx.Err() == nil {
				// No HTTP answer: connection refused, DNS, TLS, connection lost.
				err = fmt.Errorf("%w: %w", ports.ErrModelUnreachable, err)
			}
			// A timeout of the model client (F1-3) is never retried on its own.
			send(ports.Failure{Err: fmt.Errorf("openai: %w", err), Retryable: ctx.Err() == nil && !errors.Is(err, ports.ErrModelTimeout)})
			return
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			msg, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
			send(statusFailure(resp.StatusCode, msg, resp.Header.Get("Retry-After")))
			return
		}
		readStream(resp.Body, send)
	}()
	return out, nil
}

// StatusError is an HTTP error response from the provider.
type StatusError struct {
	Status int
	Body   string
	After  time.Duration // delay requested by the Retry-After header, if present
}

// RetryAfter returns the delay requested by the provider.
func (e *StatusError) RetryAfter() (time.Duration, bool) {
	return e.After, e.After > 0
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("openai : HTTP %d : %s", e.Status, e.Body)
}

// modelError names the provider of a failure; its cause, when known, is
// already in the chain (one of the ports.ErrModel* sentinels).
func (a *Adapter) modelError(err error) *ports.ModelError {
	return &ports.ModelError{Provider: a.cfg.ProviderID, Err: err}
}

func statusFailure(status int, body []byte, retryAfter string) ports.Failure {
	retryable := status == 408 || status == 409 || status == 429 || status >= 500
	statusErr := &StatusError{Status: status, Body: strings.TrimSpace(string(body))}
	if secs, perr := strconv.Atoi(strings.TrimSpace(retryAfter)); perr == nil && secs > 0 {
		statusErr.After = time.Duration(secs) * time.Second
	}
	var err error = statusErr
	if sentinel := cause(status, body); sentinel != nil {
		err = fmt.Errorf("%w: %w", sentinel, statusErr)
	}
	return ports.Failure{Err: err, Retryable: retryable}
}

// errorBody is the error response of an OpenAI-compatible server:
// {"error":{"message","type","code"}}, the code a string (OpenAI) or a
// number (OpenRouter), or {"error":"<message>"} (some local servers).
type errorBody struct {
	Error json.RawMessage `json:"error"`
}

type errorDetail struct {
	Message string          `json:"message"`
	Code    json.RawMessage `json:"code"`
}

// errorOf reads the message and the code (when it is a string) of an error
// response; both empty when the body is not one.
func errorOf(body []byte) (message, code string) {
	var response errorBody
	if json.Unmarshal(body, &response) != nil || len(response.Error) == 0 {
		return "", ""
	}
	if json.Unmarshal(response.Error, &message) == nil {
		return message, ""
	}
	var detail errorDetail
	if json.Unmarshal(response.Error, &detail) != nil {
		return "", ""
	}
	_ = json.Unmarshal(detail.Code, &code) // a number or null: no code
	return detail.Message, code
}

// cause is the cause an error response names, by its status first, then by
// its code and message (the providers' documented wording): nil for a
// failure without a named cause (quota or credits exhausted, moderation,
// server error…).
func cause(status int, body []byte) error {
	message, code := errorOf(body)
	message = strings.ToLower(message)
	switch {
	case status == http.StatusUnauthorized:
		return ports.ErrModelUnauthorized
	case status == http.StatusNotFound, code == "model_not_found", strings.Contains(message, "not a valid model id"):
		return ports.ErrModelNotFound
	case status == http.StatusTooManyRequests && code != "insufficient_quota":
		return ports.ErrModelRateLimited
	case status >= http.StatusBadRequest && (code == "context_length_exceeded" ||
		strings.Contains(message, "context length") || strings.Contains(message, "prompt is too long")):
		return ports.ErrModelContextTooLong
	}
	return nil
}

// Format of the API messages.

type chatRequest struct {
	Model         string         `json:"model,omitempty"`
	Messages      []chatMessage  `json:"messages"`
	Tools         []chatTool     `json:"tools,omitempty"`
	MaxTokens     int            `json:"max_tokens,omitempty"`
	Temperature   *float64       `json:"temperature,omitempty"`
	Stream        bool           `json:"stream"`
	StreamOptions *streamOptions `json:"stream_options,omitempty"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type chatMessage struct {
	Role       string     `json:"role"`
	Content    any        `json:"content"` // string or list of parts
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type contentPart struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *imageURL `json:"image_url,omitempty"`
	File     *filePart `json:"file,omitempty"`
}

// filePart is a PDF sent inline, as OpenRouter and OpenAI take it.
type filePart struct {
	Filename string `json:"filename,omitempty"`
	FileData string `json:"file_data"`
}

type imageURL struct {
	URL string `json:"url"`
}

type toolCall struct {
	Index    int          `json:"index"`
	ID       string       `json:"id,omitempty"`
	Type     string       `json:"type,omitempty"`
	Function functionCall `json:"function"`
}

type functionCall struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments"`
}

type chatTool struct {
	Type     string       `json:"type"`
	Function toolFunction `json:"function"`
}

type toolFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters"`
}

func (a *Adapter) request(req ports.Request) chatRequest {
	model := req.Model
	if model == "" {
		model = a.cfg.Model
	}
	out := chatRequest{
		Model:         model,
		MaxTokens:     req.MaxTokens,
		Temperature:   req.Temperature,
		Stream:        true,
		StreamOptions: &streamOptions{IncludeUsage: true},
	}
	if system := external.System(req.System, req.Messages); system != "" {
		out.Messages = append(out.Messages, chatMessage{Role: "system", Content: system})
	}
	out.Messages = append(out.Messages, convertMessages(req.Messages)...)
	for _, t := range req.Tools {
		out.Tools = append(out.Tools, chatTool{Type: "function", Function: toolFunction{
			Name: toolname.Encode(t.Name), Description: t.Description, Parameters: t.InputSchema,
		}})
	}
	return out
}

func convertMessages(msgs []ports.Message) []chatMessage {
	var out []chatMessage
	for _, m := range msgs {
		switch m.Role {
		case ports.RoleTool:
			for _, p := range m.Parts {
				if r, ok := p.(ports.ToolResultPart); ok {
					out = append(out, chatMessage{Role: "tool", ToolCallID: r.CallID, Content: external.Result(m, r)})
				}
			}
		case ports.RoleAssistant:
			msg := chatMessage{Role: "assistant", Content: textOf(m)}
			for _, p := range m.Parts {
				if c, ok := p.(ports.ToolCallPart); ok {
					msg.ToolCalls = append(msg.ToolCalls, toolCall{
						ID: c.ID, Type: "function",
						Function: functionCall{Name: toolname.Encode(c.Name), Arguments: string(c.Args)},
					})
				}
			}
			out = append(out, msg)
		default:
			out = append(out, chatMessage{Role: "user", Content: userContent(m)})
		}
	}
	return out
}

func textOf(m ports.Message) string {
	var b strings.Builder
	for _, p := range m.Parts {
		if t, ok := p.(ports.TextPart); ok {
			b.WriteString(t.Text)
		}
	}
	return external.Text(m, b.String())
}

// userContent returns a string, or a list of parts if the message contains
// images. A PDF read natively is a "file" part (E17-10).
func userContent(m ports.Message) any {
	var parts []contentPart
	hasMedia := false
	for _, p := range m.Parts {
		switch p := p.(type) {
		case ports.TextPart:
			parts = append(parts, contentPart{Type: "text", Text: external.Text(m, p.Text)})
		case ports.ImagePart:
			hasMedia = true
			uri := "data:" + p.MediaType + ";base64," + base64.StdEncoding.EncodeToString(p.Data)
			parts = append(parts, contentPart{Type: "image_url", ImageURL: &imageURL{URL: uri}})
		case ports.DocumentPart:
			hasMedia = true
			uri := "data:" + p.MediaType + ";base64," + base64.StdEncoding.EncodeToString(p.Data)
			parts = append(parts, contentPart{Type: "file", File: &filePart{Filename: p.Name, FileData: uri}})
		}
	}
	if !hasMedia {
		return textOf(m)
	}
	return parts
}

// Reading the stream.

type chunk struct {
	Choices []struct {
		Delta struct {
			Content   string     `json:"content"`
			ToolCalls []toolCall `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *usage `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// usage is the consumption of a request. Cost and the cache write tokens
// are OpenRouter's: the amount charged, in credits (US dollars), always sent
// at the end of the stream; with a key of the user's own (BYOK), the
// upstream provider bills the inference on top of OpenRouter's fee.
type usage struct {
	PromptTokens        int `json:"prompt_tokens"`
	CompletionTokens    int `json:"completion_tokens"`
	PromptTokensDetails struct {
		CachedTokens     int `json:"cached_tokens"`
		CacheWriteTokens int `json:"cache_write_tokens"`
	} `json:"prompt_tokens_details"`
	Cost        *float64 `json:"cost"`
	IsBYOK      bool     `json:"is_byok"`
	CostDetails struct {
		UpstreamInferenceCost float64 `json:"upstream_inference_cost"`
	} `json:"cost_details"`
}

// toPorts converts the usage: prompt_tokens include the cached tokens.
func (u usage) toPorts() ports.Usage {
	out := ports.Usage{
		InputTokens:      u.PromptTokens,
		OutputTokens:     u.CompletionTokens,
		CacheReadTokens:  u.PromptTokensDetails.CachedTokens,
		CacheWriteTokens: u.PromptTokensDetails.CacheWriteTokens,
	}
	if u.Cost != nil {
		out.Cost, out.Reported = *u.Cost, true
		if u.IsBYOK {
			out.Cost += u.CostDetails.UpstreamInferenceCost
		}
	}
	return out
}

type pendingCall struct {
	id, name string
	args     strings.Builder
}

func readStream(body io.Reader, send func(ports.Event) bool) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	calls := map[int]*pendingCall{}
	done := ports.Done{Reason: ports.StopEndTurn}
	for scanner.Scan() {
		line := scanner.Text()
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue // comments (": OPENROUTER PROCESSING"), blank lines, event:
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			break
		}
		var c chunk
		if err := json.Unmarshal([]byte(data), &c); err != nil {
			send(ports.Failure{Err: fmt.Errorf("openai: flux illisible: %w", err)})
			return
		}
		if c.Error != nil {
			send(ports.Failure{Err: fmt.Errorf("openai: %s", c.Error.Message), Retryable: true})
			return
		}
		if c.Usage != nil {
			done.Usage = c.Usage.toPorts()
		}
		for _, choice := range c.Choices {
			if choice.Delta.Content != "" && !send(ports.TextDelta{Text: choice.Delta.Content}) {
				return
			}
			for _, tc := range choice.Delta.ToolCalls {
				p := calls[tc.Index]
				if p == nil {
					p = &pendingCall{}
					calls[tc.Index] = p
				}
				if tc.ID != "" {
					p.id = tc.ID
				}
				if tc.Function.Name != "" {
					p.name = tc.Function.Name
				}
				p.args.WriteString(tc.Function.Arguments)
			}
			switch choice.FinishReason {
			case "tool_calls":
				done.Reason = ports.StopToolUse
			case "length":
				done.Reason = ports.StopMaxTokens
			case "content_filter":
				done.Reason = ports.StopRefusal
			}
		}
	}
	if err := scanner.Err(); err != nil {
		send(ports.Failure{
			Err:       fmt.Errorf("%w: openai: stream cut: %w", ports.ErrModelUnreachable, err),
			Retryable: !errors.Is(err, ports.ErrModelTimeout),
		})
		return
	}
	indexes := make([]int, 0, len(calls))
	for i := range calls {
		indexes = append(indexes, i)
	}
	sort.Ints(indexes)
	for _, i := range indexes {
		p := calls[i]
		args := strings.TrimSpace(p.args.String())
		if args == "" {
			args = "{}"
		}
		if p.id == "" {
			p.id = fmt.Sprintf("call_%d", i) // some local servers do not provide one
		}
		if !send(ports.ToolCall{ID: p.id, Name: toolname.Decode(p.name), Args: json.RawMessage(args)}) {
			return
		}
	}
	if len(calls) > 0 {
		done.Reason = ports.StopToolUse
	}
	send(done)
}
