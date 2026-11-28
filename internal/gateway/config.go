package gateway

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/ports"
)

// MinKeyLength is the shortest KLEIA_TOOLKIT_API_KEY the gateway accepts.
const MinKeyLength = 32

// DefaultListen is the gateway's address when KLEIA_TOOLKIT_LISTEN is unset.
const DefaultListen = ":8765"

// Config is the gateway's environment. Every upstream is read from
// KLEIA_TOOLKIT_<UPSTREAM>_URL (plus _API_KEY or _COLLECTION where one is
// needed); an empty URL leaves its capability unconfigured.
type Config struct {
	// Listen is the address served, h2c (KLEIA_TOOLKIT_LISTEN).
	Listen string
	// APIKey is the key callers present, trimmed of the spaces and line
	// ends around it as the presented key is; empty requires none
	// (KLEIA_TOOLKIT_API_KEY).
	APIKey string
	// EmbeddingsURL is llama-server's base URL, e.g.
	// http://embeddings:8080 (KLEIA_TOOLKIT_EMBEDDINGS_URL).
	EmbeddingsURL string
	// EmbeddingModel is the one model served
	// (KLEIA_TOOLKIT_EMBEDDING_MODEL, default ports.ToolkitEmbeddingModel).
	EmbeddingModel string
}

// LoadConfig reads the configuration through getenv (os.Getenv). A key
// shorter than MinKeyLength or an upstream URL that is not http(s) is an
// error: the gateway does not start.
func LoadConfig(getenv func(string) string) (Config, error) {
	c := Config{
		Listen:         strings.TrimSpace(getenv("KLEIA_TOOLKIT_LISTEN")),
		APIKey:         strings.TrimSpace(getenv("KLEIA_TOOLKIT_API_KEY")),
		EmbeddingsURL:  strings.TrimRight(strings.TrimSpace(getenv("KLEIA_TOOLKIT_EMBEDDINGS_URL")), "/"),
		EmbeddingModel: strings.TrimSpace(getenv("KLEIA_TOOLKIT_EMBEDDING_MODEL")),
	}
	if c.Listen == "" {
		c.Listen = DefaultListen
	}
	if c.EmbeddingModel == "" {
		c.EmbeddingModel = ports.ToolkitEmbeddingModel
	}
	var problems []error
	if c.APIKey != "" && utf8.RuneCountInString(c.APIKey) < MinKeyLength {
		problems = append(problems, fmt.Errorf("KLEIA_TOOLKIT_API_KEY: at least %d characters are required", MinKeyLength))
	}
	if err := upstreamURL("KLEIA_TOOLKIT_EMBEDDINGS_URL", c.EmbeddingsURL); err != nil {
		problems = append(problems, err)
	}
	if err := errors.Join(problems...); err != nil {
		return Config{}, fmt.Errorf("gateway: configuration: %w", err)
	}
	return c, nil
}

// upstreamURL checks an upstream's base URL: empty, or http(s) with a host.
func upstreamURL(name, raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%s: an http or https URL is required", name)
	}
	return nil
}
