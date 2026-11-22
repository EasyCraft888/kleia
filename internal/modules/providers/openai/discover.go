package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

// ErrModelNotFound est renvoyée par Discover quand le serveur ne connaît pas
// le modèle.
var ErrModelNotFound = errors.New("openai : modèle inconnu du serveur")

// ErrNotReported is returned by Discover when the server lists the model
// but says nothing about what it can do (the OpenAI API, the /v1/models of
// Ollama): the defaults apply, and a provider setting can declare what the
// model reads.
var ErrNotReported = errors.New("openai: the server does not report the model's capabilities")

// Flavor is the discovery API a server answered with.
type Flavor string

// The discovery APIs, in the order they are tried.
const (
	FlavorLMStudio Flavor = "lmstudio" // GET /api/v0/models/{model}
	FlavorOllama   Flavor = "ollama"   // POST /api/show
	FlavorModels   Flavor = "models"   // GET /models, OpenRouter's format
)

// Discover interroge le serveur pour connaître les capacités du modèle
// configuré, et les retient pour Capabilities. Trois formats sont reconnus :
// l'API REST de LM Studio (/api/v0/models/{modèle}), celle d'Ollama
// (/api/show) et la liste des modèles d'OpenRouter (/models).
func (a *Adapter) Discover(ctx context.Context) (ports.Capabilities, error) {
	caps, _, err := a.DiscoverFlavor(ctx, "")
	return caps, err
}

// DiscoverFlavor is Discover through one API only, the one the server
// answered with for another model; "" tries them in turn. It returns the
// API that answered (a success or ErrNotReported), "" otherwise.
func (a *Adapter) DiscoverFlavor(ctx context.Context, flavor Flavor) (ports.Capabilities, Flavor, error) {
	if a.cfg.Model == "" {
		return ports.Capabilities{}, "", errors.New("openai : aucun modèle configuré")
	}
	probes := []struct {
		flavor Flavor
		probe  func(context.Context) (ports.Capabilities, error)
	}{{FlavorLMStudio, a.discoverLMStudio}, {FlavorOllama, a.discoverOllama}, {FlavorModels, a.discoverModels}}
	err := errors.New("openai: unknown discovery flavor " + string(flavor))
	for _, p := range probes {
		if flavor != "" && p.flavor != flavor {
			continue
		}
		var caps ports.Capabilities
		caps, err = p.probe(ctx)
		if err == nil {
			caps.MaxImageSide = MaxImageSide
			a.discovered.Store(&caps)
			return caps, p.flavor, nil
		}
		if errors.Is(err, ErrNotReported) {
			return ports.Capabilities{}, p.flavor, err
		}
	}
	return ports.Capabilities{}, "", err
}

// root is the server address without the /v1 of the OpenAI-compatible API.
func (a *Adapter) root() string {
	return strings.TrimSuffix(a.cfg.BaseURL, "/v1")
}

func (a *Adapter) get(ctx context.Context, rawURL string, out any) error {
	return a.fetch(ctx, http.MethodGet, rawURL, nil, out)
}

func (a *Adapter) fetch(ctx context.Context, method, rawURL string, body []byte, out any) error {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return fmt.Errorf("openai : %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if a.cfg.APIKey != "" {
		key, err := a.secrets.Get(ctx, a.cfg.APIKey)
		if err != nil {
			return fmt.Errorf("openai : lecture de la clé : %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("openai : %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return ErrModelNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return &StatusError{Status: resp.StatusCode}
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("openai : réponse illisible : %w", err)
	}
	return nil
}

// discoverLMStudio lit /api/v0/models/{modèle}, à côté de /v1.
func (a *Adapter) discoverLMStudio(ctx context.Context) (ports.Capabilities, error) {
	var m struct {
		ID               string   `json:"id"`
		Type             string   `json:"type"` // llm, vlm, embeddings
		Capabilities     []string `json:"capabilities"`
		MaxContextLength int      `json:"max_context_length"`
	}
	if err := a.get(ctx, a.root()+"/api/v0/models/"+url.PathEscape(a.cfg.Model), &m); err != nil {
		return ports.Capabilities{}, err
	}
	if m.ID == "" {
		return ports.Capabilities{}, ErrModelNotFound
	}
	return ports.Capabilities{
		Tools:         slices.Contains(m.Capabilities, "tool_use"),
		Images:        m.Type == "vlm",
		ContextWindow: m.MaxContextLength,
	}, nil
}

// discoverOllama reads POST /api/show of Ollama, next to /v1: its
// capabilities list "tools" and "vision".
func (a *Adapter) discoverOllama(ctx context.Context) (ports.Capabilities, error) {
	body, err := json.Marshal(map[string]string{"model": a.cfg.Model})
	if err != nil {
		return ports.Capabilities{}, fmt.Errorf("openai: %w", err)
	}
	var m struct {
		Capabilities []string       `json:"capabilities"`
		ModelInfo    map[string]any `json:"model_info"`
	}
	if err := a.fetch(ctx, http.MethodPost, a.root()+"/api/show", body, &m); err != nil {
		return ports.Capabilities{}, err
	}
	if len(m.Capabilities) == 0 {
		return ports.Capabilities{}, ErrModelNotFound
	}
	return ports.Capabilities{
		Tools:         slices.Contains(m.Capabilities, "tools"),
		Images:        slices.Contains(m.Capabilities, "vision"),
		ContextWindow: ollamaContext(m.ModelInfo),
	}, nil
}

// ollamaContext finds the "<architecture>.context_length" of model_info.
func ollamaContext(info map[string]any) int {
	for k, v := range info {
		if n, ok := v.(float64); ok && strings.HasSuffix(k, ".context_length") {
			return int(n)
		}
	}
	return 0
}

// discoverModels lit la liste /models au format d'OpenRouter.
func (a *Adapter) discoverModels(ctx context.Context) (ports.Capabilities, error) {
	var list struct {
		Data []struct {
			ID                  string   `json:"id"`
			ContextLength       int      `json:"context_length"`
			SupportedParameters []string `json:"supported_parameters"`
			Architecture        *struct {
				InputModalities []string `json:"input_modalities"`
			} `json:"architecture"`
		} `json:"data"`
	}
	if err := a.get(ctx, a.cfg.BaseURL+"/models", &list); err != nil {
		return ports.Capabilities{}, err
	}
	for _, m := range list.Data {
		if m.ID != a.cfg.Model {
			continue
		}
		if m.Architecture == nil && m.SupportedParameters == nil {
			return ports.Capabilities{}, ErrNotReported
		}
		var modalities []string
		if m.Architecture != nil {
			modalities = m.Architecture.InputModalities
		}
		return ports.Capabilities{
			Tools:         slices.Contains(m.SupportedParameters, "tools"),
			Images:        slices.Contains(modalities, "image"),
			PDF:           slices.Contains(modalities, "file"),
			ContextWindow: m.ContextLength,
		}, nil
	}
	return ports.Capabilities{}, ErrModelNotFound
}
