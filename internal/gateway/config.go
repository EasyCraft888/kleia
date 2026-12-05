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

// DefaultHealthListen is the address of the gateway's one HTTP route when
// KLEIA_TOOLKIT_HEALTH_LISTEN is unset.
const DefaultHealthListen = ":8766"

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
	// HealthListen is the address of GET /health, the gateway's one HTTP
	// route, on a port of its own (KLEIA_TOOLKIT_HEALTH_LISTEN).
	HealthListen string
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
	// DefaultTranscriptionModel.
	TranscriptionModel string
	// LightModelURL is the light model's llama-server base URL, e.g.
	// http://light-model:8080 (KLEIA_TOOLKIT_LIGHT_MODEL_URL, ADR 0098).
	LightModelURL string
	// LightModelRate is the light model calls one identity may make per
	// minute (KLEIA_TOOLKIT_LIGHT_MODEL_RATE, default
	// DefaultLightModelRate).
	LightModelRate int
	// RedisURL is the jobs' and uploads' store, redis:// or rediss://
	// (KLEIA_TOOLKIT_REDIS_URL); cmd/toolkit-gateway requires it.
	RedisURL string
	// UploadDirectory is where the uploads' bytes are kept
	// (KLEIA_TOOLKIT_UPLOAD_DIR, default DefaultUploadDirectory).
	UploadDirectory string
	// Limits are read from KLEIA_TOOLKIT_UPLOAD_BUDGET_BYTES,
	// KLEIA_TOOLKIT_AUDIO_MAX_BYTES and
	// KLEIA_TOOLKIT_<DOCLING|PANDOC|SPEACHES>_<WORKERS|QUEUE|TIMEOUT>; a
	// field left zero is its default (gateway.DefaultLimits).
	Limits Limits
}

// DefaultUploadDirectory is where the uploads' bytes are kept when
// KLEIA_TOOLKIT_UPLOAD_DIR is unset.
const DefaultUploadDirectory = "/var/lib/kleia-toolkit/uploads"

// LoadConfig reads the configuration through getenv (os.Getenv). A key
// shorter than MinKeyLength or an upstream URL that is not http(s) is an
// error: the gateway does not start.
func LoadConfig(getenv func(string) string) (Config, error) {
	config := Config{
		Listen:         strings.TrimSpace(getenv("KLEIA_TOOLKIT_LISTEN")),
		APIKey:         strings.TrimSpace(getenv("KLEIA_TOOLKIT_API_KEY")),
		EmbeddingsURL:  strings.TrimRight(strings.TrimSpace(getenv("KLEIA_TOOLKIT_EMBEDDINGS_URL")), "/"),
		EmbeddingModel: strings.TrimSpace(getenv("KLEIA_TOOLKIT_EMBEDDING_MODEL")),
	}
	config.QdrantURL = strings.TrimRight(strings.TrimSpace(getenv("KLEIA_TOOLKIT_QDRANT_URL")), "/")
	config.QdrantAPIKey = getenv("KLEIA_TOOLKIT_QDRANT_API_KEY")
	config.QdrantCollection = strings.TrimSpace(getenv("KLEIA_TOOLKIT_QDRANT_COLLECTION"))
	if config.Listen == "" {
		config.Listen = DefaultListen
	}
	config.HealthListen = strings.TrimSpace(getenv("KLEIA_TOOLKIT_HEALTH_LISTEN"))
	if config.HealthListen == "" {
		config.HealthListen = DefaultHealthListen
	}
	if config.EmbeddingModel == "" {
		config.EmbeddingModel = ports.ToolkitEmbeddingModel
	}
	if config.QdrantCollection == "" {
		config.QdrantCollection = DefaultCollection
	}
	var problems []error
	if config.APIKey != "" && utf8.RuneCountInString(config.APIKey) < MinKeyLength {
		problems = append(problems, fmt.Errorf("KLEIA_TOOLKIT_API_KEY: at least %d characters are required", MinKeyLength))
	}
	if err := upstreamURL("KLEIA_TOOLKIT_EMBEDDINGS_URL", config.EmbeddingsURL); err != nil {
		problems = append(problems, err)
	}
	if err := upstreamURL("KLEIA_TOOLKIT_QDRANT_URL", config.QdrantURL); err != nil {
		problems = append(problems, err)
	}
	problems = append(problems, config.loadLightModel(getenv)...)
	if !collectionName(config.QdrantCollection) {
		problems = append(problems, fmt.Errorf("KLEIA_TOOLKIT_QDRANT_COLLECTION: letters, digits, _ and - only, at most %d characters", maxCollection))
	}
	problems = append(problems, config.loadJobs(getenv)...)
	if err := errors.Join(problems...); err != nil {
		return Config{}, fmt.Errorf("gateway: configuration: %w", err)
	}
	return config, nil
}

// maxLightModelRate bounds KLEIA_TOOLKIT_LIGHT_MODEL_RATE.
const maxLightModelRate = 1 << 16

// loadLightModel reads the light model's upstream and rate into config.
func (config *Config) loadLightModel(getenv func(string) string) []error {
	var problems []error
	config.LightModelURL = strings.TrimRight(strings.TrimSpace(getenv("KLEIA_TOOLKIT_LIGHT_MODEL_URL")), "/")
	if err := upstreamURL("KLEIA_TOOLKIT_LIGHT_MODEL_URL", config.LightModelURL); err != nil {
		problems = append(problems, err)
	}
	rate, err := positive(getenv, "KLEIA_TOOLKIT_LIGHT_MODEL_RATE", maxLightModelRate)
	if err != nil {
		problems = append(problems, err)
	}
	config.LightModelRate = int(rate) //nolint:gosec // bounded by maxLightModelRate
	if config.LightModelRate == 0 {
		config.LightModelRate = DefaultLightModelRate
	}
	return problems
}

// upstreamURL checks an upstream's base URL: empty, or http(s) with a host.
func upstreamURL(name, raw string) error {
	if raw == "" {
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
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
	for _, character := range name {
		if (character < 'a' || character > 'z') && (character < 'A' || character > 'Z') && (character < '0' || character > '9') && character != '_' && character != '-' {
			return false
		}
	}
	return true
}

// loadJobs reads the documents' and transcription's upstreams, Redis, the
// upload directory and the jobs' limits into config.
func (config *Config) loadJobs(getenv func(string) string) []error {
	trimmed := func(name string) string { return strings.TrimRight(strings.TrimSpace(getenv(name)), "/") }
	config.DoclingURL, config.PandocURL = trimmed("KLEIA_TOOLKIT_DOCLING_URL"), trimmed("KLEIA_TOOLKIT_PANDOC_URL")
	config.SpeachesURL = trimmed("KLEIA_TOOLKIT_SPEACHES_URL")
	config.TranscriptionModel = strings.TrimSpace(getenv("KLEIA_TOOLKIT_TRANSCRIPTION_MODEL"))
	config.RedisURL = strings.TrimSpace(getenv("KLEIA_TOOLKIT_REDIS_URL"))
	config.UploadDirectory = strings.TrimSpace(getenv("KLEIA_TOOLKIT_UPLOAD_DIR"))
	if config.UploadDirectory == "" {
		config.UploadDirectory = DefaultUploadDirectory
	}
	problems := []error{
		upstreamURL("KLEIA_TOOLKIT_DOCLING_URL", config.DoclingURL),
		upstreamURL("KLEIA_TOOLKIT_PANDOC_URL", config.PandocURL),
		upstreamURL("KLEIA_TOOLKIT_SPEACHES_URL", config.SpeachesURL),
		redisURL(config.RedisURL),
	}
	var err error
	if config.Limits.BudgetBytes, err = positive(getenv, "KLEIA_TOOLKIT_UPLOAD_BUDGET_BYTES", math.MaxInt64); err != nil {
		problems = append(problems, err)
	}
	if config.Limits.AudioBytes, err = positive(getenv, "KLEIA_TOOLKIT_AUDIO_MAX_BYTES", math.MaxInt64); err != nil {
		problems = append(problems, err)
	}
	for _, upstream := range []struct {
		name string
		into *Queue
	}{{"DOCLING", &config.Limits.Documents}, {"PANDOC", &config.Limits.Books}, {"SPEACHES", &config.Limits.Transcriptions}} {
		problems = append(problems, loadQueue(getenv, "KLEIA_TOOLKIT_"+upstream.name, upstream.into)...)
	}
	return problems
}

// maxQueue bounds a queue's workers and size.
const maxQueue = 1 << 16

// loadQueue reads <prefix>_WORKERS, _QUEUE and _TIMEOUT (a duration such
// as 300s, or whole seconds).
func loadQueue(getenv func(string) string, prefix string, queue *Queue) []error {
	var problems []error
	workers, err := positive(getenv, prefix+"_WORKERS", maxQueue)
	problems = append(problems, err)
	size, err := positive(getenv, prefix+"_QUEUE", maxQueue)
	problems = append(problems, err)
	queue.Workers, queue.Size = int(workers), int(size) //nolint:gosec // bounded by maxQueue
	if raw := strings.TrimSpace(getenv(prefix + "_TIMEOUT")); raw != "" {
		interval, err := time.ParseDuration(raw)
		if err != nil {
			if seconds, parseErr := strconv.ParseInt(raw, 10, 32); parseErr == nil {
				interval, err = time.Duration(seconds)*time.Second, nil
			}
		}
		if err != nil || interval <= 0 {
			problems = append(problems, fmt.Errorf("%s_TIMEOUT: a positive duration is required", prefix))
		}
		queue.Timeout = interval
	}
	return problems
}

// positive reads a positive integer up to limit; unset is 0.
func positive(getenv func(string) string, name string, limit int64) (int64, error) {
	raw := strings.TrimSpace(getenv(name))
	if raw == "" {
		return 0, nil
	}
	total, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || total <= 0 || total > limit {
		return 0, fmt.Errorf("%s: an integer from 1 to %d is required", name, limit)
	}
	return total, nil
}

// redisURL checks Redis' URL: empty, or redis(s):// with a host.
func redisURL(raw string) error {
	if raw == "" {
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "redis" && parsed.Scheme != "rediss") || parsed.Host == "" {
		return errors.New("KLEIA_TOOLKIT_REDIS_URL: a redis:// or rediss:// URL is required")
	}
	return nil
}
