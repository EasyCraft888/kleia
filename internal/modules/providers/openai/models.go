package openai

import (
	"context"
	"slices"
	"strings"
)

// ListModels returns the models the server offers for chat, sorted. Ollama's
// /api/tags and LM Studio's /api/v0/models are read first: they tell the
// embedding models apart, which are left out. Any other server is asked for
// the OpenAI-compatible /models list. It needs no configured model.
func (a *Adapter) ListModels(ctx context.Context) ([]string, error) {
	var err error
	for _, list := range []func(context.Context) ([]string, error){a.listOllama, a.listLMStudio, a.listModels} {
		var models []string
		if models, err = list(ctx); err == nil {
			slices.Sort(models)
			return slices.Compact(models), nil
		}
		if ctx.Err() != nil {
			break
		}
	}
	// The error of the last API, the OpenAI-compatible one every server has.
	return nil, err
}

// listOllama reads GET /api/tags, next to /v1.
func (a *Adapter) listOllama(ctx context.Context) ([]string, error) {
	var tags struct {
		Models *[]struct {
			Name         string   `json:"name"`
			Capabilities []string `json:"capabilities"`
			Details      struct {
				Family string `json:"family"`
			} `json:"details"`
		} `json:"models"`
	}
	if err := a.get(ctx, a.root()+"/api/tags", &tags); err != nil {
		return nil, err
	}
	if tags.Models == nil {
		return nil, ErrModelNotFound
	}
	out := []string{}
	for _, m := range *tags.Models {
		if m.Name == "" || embeddingOnly(m.Capabilities, m.Details.Family) {
			continue
		}
		out = append(out, m.Name)
	}
	return out, nil
}

// embeddingOnly: an Ollama model that only embeds. Older servers report no
// capabilities: the family then tells a BERT embedder apart.
func embeddingOnly(caps []string, family string) bool {
	if len(caps) > 0 {
		return !slices.Contains(caps, "completion")
	}
	return strings.HasSuffix(family, "bert")
}

// listLMStudio reads GET /api/v0/models, next to /v1.
func (a *Adapter) listLMStudio(ctx context.Context) ([]string, error) {
	var list struct {
		Data *[]struct {
			ID   string `json:"id"`
			Type string `json:"type"` // llm, vlm, embeddings
		} `json:"data"`
	}
	if err := a.get(ctx, a.root()+"/api/v0/models", &list); err != nil {
		return nil, err
	}
	if list.Data == nil {
		return nil, ErrModelNotFound
	}
	out := []string{}
	for _, m := range *list.Data {
		if m.ID != "" && m.Type != "embeddings" {
			out = append(out, m.ID)
		}
	}
	return out, nil
}

// listModels reads the OpenAI-compatible GET /models.
func (a *Adapter) listModels(ctx context.Context) ([]string, error) {
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := a.get(ctx, a.cfg.BaseURL+"/models", &list); err != nil {
		return nil, err
	}
	out := []string{}
	for _, m := range list.Data {
		if m.ID != "" && !notChat(m.ID) {
			out = append(out, m.ID)
		}
	}
	return out, nil
}

// notChat: a model of the OpenAI list that does not chat (embeddings,
// speech, images, moderation).
func notChat(id string) bool {
	for _, kind := range []string{"embedding", "tts", "whisper", "transcribe", "dall-e", "moderation"} {
		if strings.Contains(id, kind) {
			return true
		}
	}
	return false
}
