// Package anthropic implémente le port LLM pour l'API Messages d'Anthropic,
// avec le SDK officiel, en streaming.
//
// Le format neutre du domaine est traduit dans les deux sens. Les blocs propres
// à Anthropic (raisonnement signé, bascule de modèle…) sont conservés dans un
// ports.ProviderPart et rejoués tels quels au tour suivant.
package anthropic

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	sdk "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"

	"github.com/easycraft/kleia/internal/modules/providers/external"
	"github.com/easycraft/kleia/internal/modules/providers/toolname"
	"github.com/easycraft/kleia/internal/ports"
)

// Valeurs par défaut.
const (
	Provider             = "anthropic"
	DefaultModel         = "claude-opus-5-5"
	DefaultMaxTokens     = 64000
	DefaultContextWindow = 1_000_000
)

// fallbackModels acceptent les bascules côté serveur en cas de refus.
var fallbackModels = []string{"claude-fable-5-2", "claude-fable-5-1", "claude-opus-5-5", "claude-opus-5", "claude-sonnet-5-5"}

// Config règle l'adaptateur.
type Config struct {
	APIKey     ports.SecretRef   // référence de la clé dans le coffre-fort
	Model      string            // modèle par défaut si la requête n'en précise pas
	BaseURL    string            // vide : API publique
	Effort     string            // low, medium, high, xhigh, max ; vide : défaut du modèle
	HTTPClient option.HTTPClient // facultatif (tests, proxy)
	// NoFallback désactive la bascule côté serveur vers un autre modèle quand
	// le modèle demandé refuse de répondre.
	NoFallback bool
}

// Adapter est l'adaptateur Anthropic.
type Adapter struct {
	secrets ports.Secrets
	cfg     Config
}

// New crée l'adaptateur. La clé est lue dans le coffre-fort à chaque requête,
// jamais conservée.
func New(secrets ports.Secrets, cfg Config) (*Adapter, error) {
	if secrets == nil || cfg.APIKey == "" {
		return nil, errors.New("anthropic : coffre-fort ou référence de clé absent")
	}
	if cfg.Model == "" {
		cfg.Model = DefaultModel
	}
	return &Adapter{secrets: secrets, cfg: cfg}, nil
}

// Capabilities implémente ports.LLM, pour le modèle configuré.
func (a *Adapter) Capabilities() ports.Capabilities {
	return ModelCapabilities(a.cfg.Model)
}

// contextWindows des modèles dont la fenêtre diffère de DefaultContextWindow.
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

// ModelCapabilities renvoie les capacités d'un modèle Claude : tous les
// modèles actuels gèrent les outils, les images et les documents PDF.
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

// Complete implémente ports.LLM.
func (a *Adapter) Complete(ctx context.Context, req ports.Request) (<-chan ports.Event, error) {
	key, err := a.secrets.Get(ctx, a.cfg.APIKey)
	if err != nil {
		return nil, fmt.Errorf("anthropic : lecture de la clé : %w", err)
	}
	params, err := a.params(req)
	if err != nil {
		return nil, err
	}
	opts := []option.RequestOption{option.WithAPIKey(key), option.WithMaxRetries(0)}
	if a.cfg.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(a.cfg.BaseURL))
	}
	if a.cfg.HTTPClient != nil {
		opts = append(opts, option.WithHTTPClient(a.cfg.HTTPClient))
	}
	client := sdk.NewClient(opts...)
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
				send(ports.Failure{Err: fmt.Errorf("anthropic : flux : %w", err)})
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
			send(failure(err))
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

// finalEvents produit, en fin de flux, les appels d'outils, les données
// propres au fournisseur et la fin.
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
		Usage:  ports.Usage{InputTokens: int(msg.Usage.InputTokens), OutputTokens: int(msg.Usage.OutputTokens)},
	})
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

// APIError est une erreur de l'API, avec le délai demandé par l'en-tête
// Retry-After s'il est présent.
type APIError struct {
	Err   error
	After time.Duration
}

func (e *APIError) Error() string { return "anthropic : " + e.Err.Error() }

// Unwrap renvoie l'erreur du SDK.
func (e *APIError) Unwrap() error { return e.Err }

// RetryAfter renvoie le délai demandé par le fournisseur.
func (e *APIError) RetryAfter() (time.Duration, bool) { return e.After, e.After > 0 }

// failure classe une erreur : réseau, limite de débit et surcharge permettent
// de réessayer.
func failure(err error) ports.Failure {
	var apiErr *sdk.Error
	if errors.As(err, &apiErr) {
		wrapped := &APIError{Err: err}
		if apiErr.Response != nil {
			if secs, perr := strconv.Atoi(apiErr.Response.Header.Get("Retry-After")); perr == nil && secs > 0 {
				wrapped.After = time.Duration(secs) * time.Second
			}
		}
		retryable := apiErr.StatusCode == 408 || apiErr.StatusCode == 409 || apiErr.StatusCode == 429 || apiErr.StatusCode >= 500
		return ports.Failure{Err: wrapped, Retryable: retryable}
	}
	if errors.Is(err, context.Canceled) {
		return ports.Failure{Err: fmt.Errorf("anthropic : %w", err)}
	}
	// Erreur de connexion ou flux interrompu.
	return ports.Failure{Err: fmt.Errorf("anthropic : %w", err), Retryable: true}
}

// params traduit la requête neutre.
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
		// Mise en cache automatique du préfixe stable (outils, système, historique).
		CacheControl: sdk.NewBetaCacheControlEphemeralParam(),
	}
	if system := external.System(req.System, req.Messages); system != "" {
		p.System = []sdk.BetaTextBlockParam{{Text: system}}
	}
	// req.Temperature est ignorée : l'API actuelle refuse les paramètres
	// d'échantillonnage ; l'effort (Config.Effort) les remplace.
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
		return sdk.BetaToolParam{}, fmt.Errorf("anthropic : schéma de %s : %w", t.Name, err)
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
		// Les arguments arrivent au fil de l'eau ; la Command les valide
		// contre le schéma avant toute exécution.
		EagerInputStreaming: param.NewOpt(true),
	}, nil
}

// convertMessages traduit l'historique. Les résultats d'outils deviennent des
// messages user, et les messages consécutifs d'un même rôle sont fusionnés.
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
				// Données d'un autre fournisseur, ou hors d'un message assistant : ignorées.
			}
		}
		appendBlocks(m.Role, blocks)
	}
	return out
}

// providerData renvoie le message assistant d'origine, tel que reçu de l'API.
func providerData(m ports.Message) (json.RawMessage, bool) {
	for _, p := range m.Parts {
		if pp, ok := p.(ports.ProviderPart); ok && pp.Provider == Provider && len(pp.Data) > 0 {
			return pp.Data, true
		}
	}
	return nil, false
}
