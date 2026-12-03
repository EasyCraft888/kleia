// Package anthropic implements the LLM port for Anthropic's Messages API,
// with the official SDK, in streaming.
//
// The domain's neutral format is translated both ways. Anthropic-specific
// blocks (signed reasoning, model fallback…) are kept in a
// ports.ProviderPart and replayed as is on the next turn.
package anthropic

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	sdk "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"

	"github.com/easycraft/kleia/internal/modules/providers/external"
	"github.com/easycraft/kleia/internal/modules/providers/toolname"
	"github.com/easycraft/kleia/internal/ports"
)

// Defaults.
const (
	Provider             = "anthropic"
	DefaultModel         = "claude-opus-5-5"
	DefaultMaxTokens     = 64000
	DefaultContextWindow = 1_000_000
)

// fallbackModels accept the server-side fallbacks when a model refuses.
var fallbackModels = []string{"claude-fable-5-2", "claude-fable-5-1", "claude-opus-5-5", "claude-opus-5", "claude-sonnet-5-5"}

// Config tunes the adapter.
type Config struct {
	// ProviderID is the id of the provider in the settings, named by every
	// failure of the adapter (ports.ModelError); empty: none.
	ProviderID string
	APIKey     ports.SecretRef   // reference of the key in the vault
	Model      string            // default model if the request does not specify one
	BaseURL    string            // empty: public API
	Effort     string            // low, medium, high, xhigh, max; empty: model default
	HTTPClient option.HTTPClient // optional (tests, proxy)
	// NoFallback disables the server-side fallback to another model when the
	// requested model refuses to answer.
	NoFallback bool
}

// Adapter is the Anthropic adapter.
type Adapter struct {
	secrets ports.Secrets
	cfg     Config
}

// New creates the adapter. The key is read from the vault on each request,
// never kept.
func New(secrets ports.Secrets, cfg Config) (*Adapter, error) {
	if secrets == nil || cfg.APIKey == "" {
		return nil, errors.New("anthropic: vault or key reference missing")
	}
	if cfg.Model == "" {
		cfg.Model = DefaultModel
	}
	return &Adapter{secrets: secrets, cfg: cfg}, nil
}

// Capabilities implements ports.LLM, for the configured model.
func (a *Adapter) Capabilities() ports.Capabilities {
	return ModelCapabilities(a.cfg.Model)
}

// contextWindows of the models whose window differs from DefaultContextWindow.
var contextWindows = map[string]int{
	"claude-haiku-4-5": 200_000,
}

// Limits of the Messages API on images: 5 MB per image, 100 images per
// request; MaxImageSide is the long side Anthropic recommends (a larger
// image is downscaled by the API, at the same token cost);
// MaxRequestImageBytes keeps the images of a request well under the
// 32 MB of a whole request.
//
// MaxImagePixels: Anthropic's vision guide says an image over about 1.15
// megapixels (about 1,600 tokens) is downscaled before it is counted
// (1092×1092 at 1:1, 1568×735 at 1:2); the estimate of an image takes it
// into account (E17-15).
const (
	MaxImagePixels       = 1_150_000
	MaxImageBytes        = 5 << 20
	MaxImages            = 100
	MaxImageSide         = 1568
	MaxRequestImageBytes = 24 << 20
)

// Limits of the Messages API on PDF documents: 100 pages per request;
// MaxPDFBytes keeps them, base64-encoded, under the 32 MB of a whole
// request. The PDFs over them are read as extracted text (E17-10).
const (
	MaxPDFPages = 100
	MaxPDFBytes = 20 << 20
)

// ModelCapabilities returns the capabilities of a Claude model: all current
// models support tools, images and PDF documents.
func ModelCapabilities(model string) ports.Capabilities {
	window := DefaultContextWindow
	if w, ok := contextWindows[model]; ok {
		window = w
	}
	return ports.Capabilities{
		Tools: true, Images: true, PDF: true,
		MaxImageBytes: MaxImageBytes, MaxImages: MaxImages, MaxImageSide: MaxImageSide,
		MaxRequestImageBytes: MaxRequestImageBytes, MaxPDFPages: MaxPDFPages, MaxPDFBytes: MaxPDFBytes,
		ImageTokens: ports.ImageTokensArea, MaxImagePixels: MaxImagePixels, ContextWindow: window,
	}
}

// Complete implements ports.LLM.
func (a *Adapter) Complete(ctx context.Context, req ports.Request) (<-chan ports.Event, error) {
	key, err := a.key(ctx)
	if err != nil {
		return nil, err
	}
	params, err := a.params(req)
	if err != nil {
		return nil, a.modelError(nil, err)
	}
	client := a.client(key)
	stream := client.Beta.Messages.NewStreaming(ctx, params)

	out := make(chan ports.Event)
	go func() {
		defer close(out)
		defer func() { _ = stream.Close() }()
		send := func(e ports.Event) bool {
			select {
			case out <- e:
				return true
			case <-ctx.Done():
				return false
			}
		}
		var msg sdk.BetaMessage
		for stream.Next() {
			ev := stream.Current()
			if err := msg.Accumulate(ev); err != nil {
				send(ports.Failure{Err: a.modelError(nil, fmt.Errorf("anthropic: stream: %w", err))})
				return
			}
			if delta, ok := ev.AsAny().(sdk.BetaRawContentBlockDeltaEvent); ok {
				if text, ok := delta.Delta.AsAny().(sdk.BetaTextDelta); ok && text.Text != "" {
					if !send(ports.TextDelta{Text: text.Text}) {
						return
					}
				}
			}
		}
		if err := stream.Err(); err != nil {
			send(a.failure(err))
			return
		}
		for _, e := range finalEvents(msg) {
			if !send(e) {
				return
			}
		}
	}()
	return out, nil
}

func (a *Adapter) client(key string) sdk.Client {
	opts := []option.RequestOption{option.WithAPIKey(key), option.WithMaxRetries(0)}
	if a.cfg.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(a.cfg.BaseURL))
	}
	if a.cfg.HTTPClient != nil {
		opts = append(opts, option.WithHTTPClient(a.cfg.HTTPClient))
	}
	return sdk.NewClient(opts...)
}

// ListModels returns the models the API key can use, newest first, as the
// Models API lists them. An API error is an *APIError; the deadline of ctx
// is a ports.ErrModelTimeout.
func (a *Adapter) ListModels(ctx context.Context) ([]string, error) {
	key, err := a.key(ctx)
	if err != nil {
		return nil, err
	}
	client := a.client(key)
	pager := client.Models.ListAutoPaging(ctx, sdk.ModelListParams{})
	out := []string{}
	for pager.Next() {
		out = append(out, pager.Current().ID)
	}
	if err := pager.Err(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			// The listing's deadline (catalog.ListTimeout): the API sent
			// nothing in time, as for the OpenAI-compatible listing.
			return nil, a.modelError(ports.ErrModelTimeout, fmt.Errorf("anthropic: %w", err))
		}
		return nil, a.failure(err).Err
	}
	return out, nil
}

// finalEvents produces, at the end of the stream, the tool calls, the
// provider-specific data and the end.
func finalEvents(msg sdk.BetaMessage) []ports.Event {
	var events []ports.Event
	for _, block := range msg.Content {
		if use, ok := block.AsAny().(sdk.BetaToolUseBlock); ok {
			args := json.RawMessage(use.JSON.Input.Raw())
			if len(args) == 0 {
				args = json.RawMessage(`{}`)
			}
			events = append(events, ports.ToolCall{ID: use.ID, Name: toolname.Decode(use.Name), Args: args})
		}
	}
	if raw, err := json.Marshal(msg.ToParam()); err == nil {
		events = append(events, ports.ProviderData{Provider: Provider, Data: raw})
	}
	return append(events, ports.Done{
		Reason: stopReason(msg.StopReason),
		Usage:  usage(msg.Usage),
	})
}

// usage converts the consumption: Anthropic counts the input tokens read
// from and written to the prompt cache apart from input_tokens.
func usage(u sdk.BetaUsage) ports.Usage {
	read, write := int(u.CacheReadInputTokens), int(u.CacheCreationInputTokens)
	return ports.Usage{
		InputTokens:      int(u.InputTokens) + read + write,
		OutputTokens:     int(u.OutputTokens),
		CacheReadTokens:  read,
		CacheWriteTokens: write,
	}
}

func stopReason(r sdk.BetaStopReason) ports.StopReason {
	switch r {
	case sdk.BetaStopReasonToolUse:
		return ports.StopToolUse
	case sdk.BetaStopReasonMaxTokens, sdk.BetaStopReasonModelContextWindowExceeded:
		return ports.StopMaxTokens
	case sdk.BetaStopReasonRefusal:
		return ports.StopRefusal
	default:
		return ports.StopEndTurn
	}
}

// APIError is an API error, with the delay requested by the Retry-After
// header if present.
type APIError struct {
	Err   error
	After time.Duration
}

func (e *APIError) Error() string { return "anthropic: " + e.Err.Error() }

// Unwrap returns the SDK error.
func (e *APIError) Unwrap() error { return e.Err }

// RetryAfter returns the delay requested by the provider.
func (e *APIError) RetryAfter() (time.Duration, bool) { return e.After, e.After > 0 }

// key reads the API key from the vault. A key missing from the vault, or
// empty, is a refused key: nothing is sent.
func (a *Adapter) key(ctx context.Context) (string, error) {
	key, err := a.secrets.Get(ctx, a.cfg.APIKey)
	switch {
	case errors.Is(err, ports.ErrSecretNotFound):
		return "", a.modelError(ports.ErrModelUnauthorized, fmt.Errorf("anthropic: reading the key: %w", err))
	case err != nil:
		return "", a.modelError(nil, fmt.Errorf("anthropic: reading the key: %w", err))
	case key == "":
		return "", a.modelError(ports.ErrModelUnauthorized, errors.New("anthropic: empty key"))
	}
	return key, nil
}

// modelError names the provider of a failure and, when known, its cause
// (one of the ports.ErrModel* sentinels; nil: unclassified), keeping the
// original error in the chain.
func (a *Adapter) modelError(sentinel, err error) *ports.ModelError {
	if sentinel != nil {
		err = fmt.Errorf("%w: %w", sentinel, err)
	}
	return &ports.ModelError{Provider: a.cfg.ProviderID, Err: err}
}

// failure classifies an error: network, rate limit and overload allow a
// retry; the cause is named when the API's status or error type tells it.
func (a *Adapter) failure(err error) ports.Failure {
	var apiErr *sdk.Error
	if errors.As(err, &apiErr) {
		wrapped := &APIError{Err: err}
		if apiErr.Response != nil {
			if secs, perr := strconv.Atoi(apiErr.Response.Header.Get("Retry-After")); perr == nil && secs > 0 {
				wrapped.After = time.Duration(secs) * time.Second
			}
		}
		retryable := apiErr.StatusCode == 408 || apiErr.StatusCode == 409 || apiErr.StatusCode == 429 || apiErr.StatusCode >= 500
		return ports.Failure{Err: a.modelError(apiCause(apiErr), wrapped), Retryable: retryable}
	}
	if errors.Is(err, context.Canceled) {
		return ports.Failure{Err: a.modelError(nil, fmt.Errorf("anthropic: %w", err))}
	}
	// Connection error or interrupted stream; a timeout of the model client
	// (F1-3) is never retried on its own.
	return ports.Failure{
		Err:       a.modelError(ports.ErrModelUnreachable, fmt.Errorf("anthropic: %w", err)),
		Retryable: !errors.Is(err, ports.ErrModelTimeout),
	}
}

// apiCause is the cause an API error names, from its status or its error
// type (an error event of the stream has no status): nil for a failure
// without a named cause (overload, billing, server error…).
func apiCause(apiErr *sdk.Error) error {
	status, kind := apiErr.StatusCode, apiErr.Type()
	switch {
	case status == http.StatusUnauthorized, status == http.StatusForbidden,
		kind == sdk.ErrorTypeAuthenticationError, kind == sdk.ErrorTypePermissionError:
		return ports.ErrModelUnauthorized
	case status == http.StatusNotFound, kind == sdk.ErrorTypeNotFoundError:
		return ports.ErrModelNotFound
	case status == http.StatusTooManyRequests, kind == sdk.ErrorTypeRateLimitError:
		return ports.ErrModelRateLimited
	case kind == sdk.ErrorTypeInvalidRequestError && strings.Contains(strings.ToLower(apiErr.Message), "prompt is too long"):
		return ports.ErrModelContextTooLong
	}
	return nil
}

// params translates the neutral request.
func (a *Adapter) params(req ports.Request) (sdk.BetaMessageNewParams, error) {
	model := req.Model
	if model == "" {
		model = a.cfg.Model
	}
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = DefaultMaxTokens
	}
	messages := convertMessages(req.Messages)
	p := sdk.BetaMessageNewParams{
		Model:     model,
		MaxTokens: int64(maxTokens),
		Messages:  messages,
		// Automatic caching of the stable prefix (tools, system, history).
		CacheControl: sdk.NewBetaCacheControlEphemeralParam(),
	}
	if system := external.System(req.System, req.Messages); system != "" {
		p.System = []sdk.BetaTextBlockParam{{Text: system}}
	}
	// req.Temperature is ignored: the current API rejects sampling
	// parameters; the effort (Config.Effort) replaces them.
	if a.cfg.Effort != "" {
		p.OutputConfig = sdk.BetaOutputConfigParam{Effort: sdk.BetaOutputConfigEffort(a.cfg.Effort)}
	}
	for _, t := range req.Tools {
		tool, err := convertTool(t)
		if err != nil {
			return sdk.BetaMessageNewParams{}, err
		}
		p.Tools = append(p.Tools, sdk.BetaToolUnionParam{OfTool: &tool})
	}
	if !a.cfg.NoFallback && slices.Contains(fallbackModels, model) {
		p.Betas = append(p.Betas, sdk.AnthropicBetaServerSideFallback2026_07_01)
		p.Fallbacks = sdk.BetaFallbacksParamOfDefault()
	}
	return p, nil
}

func convertTool(t ports.ToolSpec) (sdk.BetaToolParam, error) {
	var schema map[string]any
	if err := json.Unmarshal(t.InputSchema, &schema); err != nil {
		return sdk.BetaToolParam{}, fmt.Errorf("anthropic: schema of %s: %w", t.Name, err)
	}
	in := sdk.BetaToolInputSchemaParam{Properties: schema["properties"], ExtraFields: map[string]any{}}
	if req, ok := schema["required"].([]any); ok {
		for _, r := range req {
			if s, ok := r.(string); ok {
				in.Required = append(in.Required, s)
			}
		}
	}
	for k, v := range schema {
		if k != "properties" && k != "required" && k != "type" {
			in.ExtraFields[k] = v
		}
	}
	return sdk.BetaToolParam{
		Name:        toolname.Encode(t.Name),
		Description: param.NewOpt(t.Description),
		InputSchema: in,
		// The arguments arrive as they stream; the Command validates them
		// against the schema before any execution.
		EagerInputStreaming: param.NewOpt(true),
	}, nil
}

// convertMessages translates the history. Tool results become user
// messages, and consecutive messages of the same role are merged.
func convertMessages(msgs []ports.Message) []sdk.BetaMessageParam {
	var out []sdk.BetaMessageParam
	appendBlocks := func(role ports.Role, blocks []sdk.BetaContentBlockParamUnion) {
		if len(blocks) == 0 {
			return
		}
		if n := len(out); n > 0 {
			last := &out[n-1]
			if role == ports.RoleAssistant && last.OfAssistant != nil && last.OfAssistant.Content != nil {
				last.OfAssistant.Content = append(last.OfAssistant.Content, blocks...)
				return
			}
			if role != ports.RoleAssistant && last.OfUser != nil {
				last.OfUser.Content = append(last.OfUser.Content, blocks...)
				return
			}
		}
		if role == ports.RoleAssistant {
			out = append(out, sdk.BetaMessageParam{OfAssistant: &sdk.BetaAssistantMessageParam{Content: blocks}})
			return
		}
		out = append(out, sdk.NewBetaUserMessage(blocks...))
	}

	for _, m := range msgs {
		if m.Role == ports.RoleAssistant {
			if raw, ok := providerData(m); ok {
				override := param.Override[sdk.BetaAssistantMessageParam](raw)
				out = append(out, sdk.BetaMessageParam{OfAssistant: &override})
				continue
			}
		}
		var blocks []sdk.BetaContentBlockParamUnion
		for _, p := range m.Parts {
			switch p := p.(type) {
			case ports.TextPart:
				if p.Text != "" {
					blocks = append(blocks, sdk.NewBetaTextBlock(external.Text(m, p.Text)))
				}
			case ports.ImagePart:
				blocks = append(blocks, sdk.NewBetaImageBlock(sdk.BetaBase64ImageSourceParam{
					Data:      base64.StdEncoding.EncodeToString(p.Data),
					MediaType: sdk.BetaBase64ImageSourceMediaType(p.MediaType),
				}))
			case ports.DocumentPart:
				doc := sdk.NewBetaDocumentBlock(sdk.BetaBase64PDFSourceParam{Data: base64.StdEncoding.EncodeToString(p.Data)})
				if p.Name != "" {
					doc.OfDocument.Title = param.NewOpt(p.Name)
				}
				blocks = append(blocks, doc)
			case ports.ToolCallPart:
				blocks = append(blocks, sdk.NewBetaToolUseBlock(p.ID, p.Args, toolname.Encode(p.Name)))
			case ports.ToolResultPart:
				blocks = append(blocks, sdk.NewBetaToolResultBlock(p.CallID, external.Result(m, p), p.IsError))
			case ports.ProviderPart:
				// Data from another provider, or outside an assistant message: ignored.
			}
		}
		appendBlocks(m.Role, blocks)
	}
	return out
}

// providerData returns the original assistant message, as received from the API.
func providerData(m ports.Message) (json.RawMessage, bool) {
	for _, p := range m.Parts {
		if pp, ok := p.(ports.ProviderPart); ok && pp.Provider == Provider && len(pp.Data) > 0 {
			return pp.Data, true
		}
	}
	return nil, false
}
