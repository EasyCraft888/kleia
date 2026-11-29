package gateway

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/ports"
)

// MinKeyLength is the shortest KLEIA_TOOLKIT_API_KEY the gateway accepts.
const MinKeyLength = 32

// DefaultListen is the gateway's address when KLEIA_TOOLKIT_LISTEN is unset.
const DefaultListen = ":8765"

// DefaultCollection is the base of the index's collections when
// KLEIA_TOOLKIT_QDRANT_COLLECTION is unset.
const DefaultCollection = "kleia"

// maxCollection bounds the length of KLEIA_TOOLKIT_QDRANT_COLLECTION.
const maxCollection = 64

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
	// QdrantURL is Qdrant's gRPC address, e.g. http://qdrant:6334
	// (KLEIA_TOOLKIT_QDRANT_URL); empty: no semantic index.
	QdrantURL string
	// QdrantAPIKey is Qdrant's key, if it requires one
	// (KLEIA_TOOLKIT_QDRANT_API_KEY).
	QdrantAPIKey string
	// QdrantCollection is the base of the collections' names: letters,
	// digits, "_" and "-", at most 64 characters
	// (KLEIA_TOOLKIT_QDRANT_COLLECTION, default DefaultCollection).
	QdrantCollection string
	// DoclingURL is docling-serve's base URL, e.g. http://docling:5001
	// (KLEIA_TOOLKIT_DOCLING_URL): the documents but books.
	DoclingURL string
	// PandocURL is pandoc-server's base URL, posted to as is, e.g.
	// http://pandoc:3030 (KLEIA_TOOLKIT_PANDOC_URL): the EPUB books.
	PandocURL string
	// SpeachesURL is speaches' base URL, e.g. http://speaches:8000
	// (KLEIA_TOOLKIT_SPEACHES_URL): transcription.
	SpeachesURL string
	// TranscriptionModel is the one transcription model served
	// (KLEIA_TOOLKIT_TRANSCRIPTION_MODEL); empty is
	// ports.ToolkitTranscriptionModel.
	TranscriptionModel string
	// RedisURL is the jobs' and uploads' store, redis:// or rediss://
	// (KLEIA_TOOLKIT_REDIS_URL); cmd/toolkit-gateway requires it.
	RedisURL string
	// UploadDir is where the uploads' bytes are kept
	// (KLEIA_TOOLKIT_UPLOAD_DIR, default DefaultUploadDir).
	UploadDir string
	// Limits are read from KLEIA_TOOLKIT_UPLOAD_BUDGET_BYTES,
	// KLEIA_TOOLKIT_AUDIO_MAX_BYTES and
	// KLEIA_TOOLKIT_<DOCLING|PANDOC|SPEACHES>_<WORKERS|QUEUE|TIMEOUT>; a
	// field left zero is its default (gateway.DefaultLimits).
	Limits Limits
}

// DefaultUploadDir is where the uploads' bytes are kept when
// KLEIA_TOOLKIT_UPLOAD_DIR is unset.
const DefaultUploadDir = "/var/lib/kleia-toolkit/uploads"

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
	c.QdrantURL = strings.TrimRight(strings.TrimSpace(getenv("KLEIA_TOOLKIT_QDRANT_URL")), "/")
	c.QdrantAPIKey = getenv("KLEIA_TOOLKIT_QDRANT_API_KEY")
	c.QdrantCollection = strings.TrimSpace(getenv("KLEIA_TOOLKIT_QDRANT_COLLECTION"))
	if c.Listen == "" {
		c.Listen = DefaultListen
	}
	if c.EmbeddingModel == "" {
		c.EmbeddingModel = ports.ToolkitEmbeddingModel
	}
	if c.QdrantCollection == "" {
		c.QdrantCollection = DefaultCollection
	}
	var problems []error
	if c.APIKey != "" && utf8.RuneCountInString(c.APIKey) < MinKeyLength {
		problems = append(problems, fmt.Errorf("KLEIA_TOOLKIT_API_KEY: at least %d characters are required", MinKeyLength))
	}
	if err := upstreamURL("KLEIA_TOOLKIT_EMBEDDINGS_URL", c.EmbeddingsURL); err != nil {
		problems = append(problems, err)
	}
	if err := upstreamURL("KLEIA_TOOLKIT_QDRANT_URL", c.QdrantURL); err != nil {
		problems = append(problems, err)
	}
	if !collectionName(c.QdrantCollection) {
		problems = append(problems, fmt.Errorf("KLEIA_TOOLKIT_QDRANT_COLLECTION: letters, digits, _ and - only, at most %d characters", maxCollection))
	}
	problems = append(problems, c.loadJobs(getenv)...)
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

// collectionName tells whether name is a base of collections' names:
// letters, digits, "_" and "-", at most maxCollection characters.
func collectionName(name string) bool {
	if name == "" || len(name) > maxCollection {
		return false
	}
	for _, r := range name {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

// loadJobs reads the documents' and transcription's upstreams, Redis, the
// upload directory and the jobs' limits into c.
func (c *Config) loadJobs(getenv func(string) string) []error {
	trimmed := func(k string) string { return strings.TrimRight(strings.TrimSpace(getenv(k)), "/") }
	c.DoclingURL, c.PandocURL = trimmed("KLEIA_TOOLKIT_DOCLING_URL"), trimmed("KLEIA_TOOLKIT_PANDOC_URL")
	c.SpeachesURL = trimmed("KLEIA_TOOLKIT_SPEACHES_URL")
	c.TranscriptionModel = strings.TrimSpace(getenv("KLEIA_TOOLKIT_TRANSCRIPTION_MODEL"))
	c.RedisURL = strings.TrimSpace(getenv("KLEIA_TOOLKIT_REDIS_URL"))
	c.UploadDir = strings.TrimSpace(getenv("KLEIA_TOOLKIT_UPLOAD_DIR"))
	if c.UploadDir == "" {
		c.UploadDir = DefaultUploadDir
	}
	problems := []error{
		upstreamURL("KLEIA_TOOLKIT_DOCLING_URL", c.DoclingURL),
		upstreamURL("KLEIA_TOOLKIT_PANDOC_URL", c.PandocURL),
		upstreamURL("KLEIA_TOOLKIT_SPEACHES_URL", c.SpeachesURL),
		redisURL(c.RedisURL),
	}
	var err error
	if c.Limits.BudgetBytes, err = positive(getenv, "KLEIA_TOOLKIT_UPLOAD_BUDGET_BYTES", math.MaxInt64); err != nil {
		problems = append(problems, err)
	}
	if c.Limits.AudioBytes, err = positive(getenv, "KLEIA_TOOLKIT_AUDIO_MAX_BYTES", math.MaxInt64); err != nil {
		problems = append(problems, err)
	}
	for _, q := range []struct {
		name string
		into *Queue
	}{{"DOCLING", &c.Limits.Documents}, {"PANDOC", &c.Limits.Books}, {"SPEACHES", &c.Limits.Transcriptions}} {
		problems = append(problems, loadQueue(getenv, "KLEIA_TOOLKIT_"+q.name, q.into)...)
	}
	return problems
}

// maxQueue bounds a queue's workers and size.
const maxQueue = 1 << 16

// loadQueue reads <prefix>_WORKERS, _QUEUE and _TIMEOUT (a duration such
// as 300s, or whole seconds).
func loadQueue(getenv func(string) string, prefix string, q *Queue) []error {
	var problems []error
	workers, err := positive(getenv, prefix+"_WORKERS", maxQueue)
	problems = append(problems, err)
	size, err := positive(getenv, prefix+"_QUEUE", maxQueue)
	problems = append(problems, err)
	q.Workers, q.Size = int(workers), int(size) //nolint:gosec // bounded by maxQueue
	if raw := strings.TrimSpace(getenv(prefix + "_TIMEOUT")); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil {
			if secs, serr := strconv.ParseInt(raw, 10, 32); serr == nil {
				d, err = time.Duration(secs)*time.Second, nil
			}
		}
		if err != nil || d <= 0 {
			problems = append(problems, fmt.Errorf("%s_TIMEOUT: a positive duration is required", prefix))
		}
		q.Timeout = d
	}
	return problems
}

// positive reads a positive integer up to limit; unset is 0.
func positive(getenv func(string) string, name string, limit int64) (int64, error) {
	raw := strings.TrimSpace(getenv(name))
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 || n > limit {
		return 0, fmt.Errorf("%s: an integer from 1 to %d is required", name, limit)
	}
	return n, nil
}

// redisURL checks Redis' URL: empty, or redis(s):// with a host.
func redisURL(raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "redis" && u.Scheme != "rediss") || u.Host == "" {
		return errors.New("KLEIA_TOOLKIT_REDIS_URL: a redis:// or rediss:// URL is required")
	}
	return nil
}
