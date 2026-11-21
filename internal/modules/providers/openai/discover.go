package openai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

// ErrModelNotFound est renvoyée par Discover quand le serveur ne connaît pas
// le modèle.
var ErrModelNotFound = errors.New("openai : modèle inconnu du serveur")

// Discover interroge le serveur pour connaître les capacités du modèle
// configuré, et les retient pour Capabilities. Deux formats sont reconnus :
// la liste des modèles d'OpenRouter (/models) et l'API REST de LM Studio
// (/api/v0/models/{modèle}).
func (a *Adapter) Discover(ctx context.Context) (ports.Capabilities, error) {
	if a.cfg.Model == "" {
		return ports.Capabilities{}, errors.New("openai : aucun modèle configuré")
	}
	caps, err := a.discoverLMStudio(ctx)
	if err != nil {
		caps, err = a.discoverModels(ctx)
	}
	if err != nil {
		return ports.Capabilities{}, err
	}
	a.discovered.Store(&caps)
	return caps, nil
}

func (a *Adapter) get(ctx context.Context, rawURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return fmt.Errorf("openai : %w", err)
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
	root := strings.TrimSuffix(a.cfg.BaseURL, "/v1")
	var m struct {
		ID               string   `json:"id"`
		Type             string   `json:"type"` // llm, vlm, embeddings
		Capabilities     []string `json:"capabilities"`
		MaxContextLength int      `json:"max_context_length"`
	}
	if err := a.get(ctx, root+"/api/v0/models/"+url.PathEscape(a.cfg.Model), &m); err != nil {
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

// discoverModels lit la liste /models au format d'OpenRouter.
func (a *Adapter) discoverModels(ctx context.Context) (ports.Capabilities, error) {
	var list struct {
		Data []struct {
			ID                  string   `json:"id"`
			ContextLength       int      `json:"context_length"`
			SupportedParameters []string `json:"supported_parameters"`
			Architecture        struct {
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
		return ports.Capabilities{
			Tools:         slices.Contains(m.SupportedParameters, "tools"),
			Images:        slices.Contains(m.Architecture.InputModalities, "image"),
			ContextWindow: m.ContextLength,
		}, nil
	}
	return ports.Capabilities{}, ErrModelNotFound
}
