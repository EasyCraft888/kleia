// Package openai implémente le port LLM pour les API compatibles OpenAI
// (Chat Completions en streaming) : l'API OpenAI, OpenRouter, LM Studio et
// Ollama en local, ou tout serveur qui expose /chat/completions. Seule l'URL
// de base change.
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

// Valeurs par défaut.
const (
	Provider             = "openai"
	DefaultContextWindow = 32_768
	maxErrorBody         = 4096
)

// URL de base des fournisseurs connus.
const (
	APIURL        = "https://api.openai.com/v1"
	OpenRouterURL = "https://openrouter.ai/api/v1"
	LMStudioURL   = "http://localhost:1234/v1"
	OllamaURL     = "http://localhost:11434/v1"
)

// Config règle l'adaptateur.
type Config struct {
	BaseURL string          // ex. OpenRouterURL, LMStudioURL
	APIKey  ports.SecretRef // vide : aucune authentification (LM Studio)
	Model   string          // modèle par défaut si la requête n'en précise pas
	// Capabilities du modèle ; zéro : outils gérés, fenêtre de DefaultContextWindow.
	Capabilities *ports.Capabilities
	HTTPClient   *http.Client
}

// Adapter est l'adaptateur compatible OpenAI.
type Adapter struct {
	secrets    ports.Secrets
	cfg        Config
	client     *http.Client
	discovered atomic.Pointer[ports.Capabilities]
}

// New crée l'adaptateur.
func New(secrets ports.Secrets, cfg Config) (*Adapter, error) {
	if cfg.BaseURL == "" {
		return nil, errors.New("openai : URL de base absente")
	}
	if cfg.APIKey != "" && secrets == nil {
		return nil, errors.New("openai : coffre-fort absent")
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{}
	}
	return &Adapter{secrets: secrets, cfg: cfg, client: client}, nil
}

// Capabilities implémente ports.LLM.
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

// Complete implémente ports.LLM.
func (a *Adapter) Complete(ctx context.Context, req ports.Request) (<-chan ports.Event, error) {
	body, err := json.Marshal(a.request(req))
	if err != nil {
		return nil, fmt.Errorf("openai : requête : %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("openai : requête : %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	if a.cfg.APIKey != "" {
		key, err := a.secrets.Get(ctx, a.cfg.APIKey)
		if err != nil {
			return nil, fmt.Errorf("openai : lecture de la clé : %w", err)
		}
		httpReq.Header.Set("Authorization", "Bearer "+key)
	}

	out := make(chan ports.Event)
	go func() {
		defer close(out)
		send := func(e ports.Event) bool {
			select {
			case out <- e:
				return true
			case <-ctx.Done():
				return false
			}
		}
		resp, err := a.client.Do(httpReq)
		if err != nil {
			send(ports.Failure{Err: fmt.Errorf("openai : %w", err), Retryable: ctx.Err() == nil})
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

// StatusError est une réponse HTTP en erreur du fournisseur.
type StatusError struct {
	Status int
	Body   string
	After  time.Duration // délai demandé par l'en-tête Retry-After, s'il est présent
}

// RetryAfter renvoie le délai demandé par le fournisseur.
func (e *StatusError) RetryAfter() (time.Duration, bool) {
	return e.After, e.After > 0
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("openai : HTTP %d : %s", e.Status, e.Body)
}

func statusFailure(status int, body []byte, retryAfter string) ports.Failure {
	retryable := status == 408 || status == 409 || status == 429 || status >= 500
	err := &StatusError{Status: status, Body: strings.TrimSpace(string(body))}
	if secs, perr := strconv.Atoi(strings.TrimSpace(retryAfter)); perr == nil && secs > 0 {
		err.After = time.Duration(secs) * time.Second
	}
	return ports.Failure{Err: err, Retryable: retryable}
}

// Format des messages de l'API.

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
	Content    any        `json:"content"` // chaîne ou liste de parties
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

// userContent renvoie une chaîne, ou une liste de parties si le message
// contient des images. A PDF read natively is a "file" part (E17-10).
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

// Lecture du flux.

type chunk struct {
	Choices []struct {
		Delta struct {
			Content   string     `json:"content"`
			ToolCalls []toolCall `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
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
			continue // commentaires (« : OPENROUTER PROCESSING »), lignes vides, event:
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			break
		}
		var c chunk
		if err := json.Unmarshal([]byte(data), &c); err != nil {
			send(ports.Failure{Err: fmt.Errorf("openai : flux illisible : %w", err)})
			return
		}
		if c.Error != nil {
			send(ports.Failure{Err: fmt.Errorf("openai : %s", c.Error.Message), Retryable: true})
			return
		}
		if c.Usage != nil {
			done.Usage = ports.Usage{InputTokens: c.Usage.PromptTokens, OutputTokens: c.Usage.CompletionTokens}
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
		send(ports.Failure{Err: fmt.Errorf("openai : flux interrompu : %w", err), Retryable: true})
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
			p.id = fmt.Sprintf("call_%d", i) // certains serveurs locaux n'en fournissent pas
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
