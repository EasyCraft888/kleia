package gateway_test

import (
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
)

func environment(variables map[string]string) func(string) string {
	return func(name string) string { return variables[name] }
}

func TestLoadConfigDefaults(t *testing.T) {
	config, err := gateway.LoadConfig(environment(nil))
	if err != nil {
		t.Fatal(err)
	}
	if config != (gateway.Config{Listen: ":8765", HealthListen: ":8766", EmbeddingModel: ports.ToolkitEmbeddingModel, QdrantCollection: gateway.DefaultCollection,
		UploadDirectory: gateway.DefaultUploadDirectory, LightModelRate: gateway.DefaultLightModelRate}) {
		t.Errorf("defaults %+v", config)
	}
}

func TestLoadConfigReadsTheEnvironment(t *testing.T) {
	key := strings.Repeat("a", gateway.MinKeyLength)
	config, err := gateway.LoadConfig(environment(map[string]string{
		"KLEIA_TOOLKIT_LISTEN":          "127.0.0.1:9000",
		"KLEIA_TOOLKIT_HEALTH_LISTEN":   " 127.0.0.1:9001 ",
		"KLEIA_TOOLKIT_API_KEY":         key,
		"KLEIA_TOOLKIT_EMBEDDINGS_URL":  " http://embeddings:8080/ ",
		"KLEIA_TOOLKIT_EMBEDDING_MODEL": "other",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := gateway.Config{Listen: "127.0.0.1:9000", HealthListen: "127.0.0.1:9001", APIKey: key, EmbeddingsURL: "http://embeddings:8080", EmbeddingModel: "other"}
	want.QdrantCollection, want.UploadDirectory = gateway.DefaultCollection, gateway.DefaultUploadDirectory
	want.LightModelRate = gateway.DefaultLightModelRate
	if config != want {
		t.Errorf("config %+v, want %+v", config, want)
	}
}

func TestLoadConfigTrimsTheKey(t *testing.T) {
	key := strings.Repeat("k", gateway.MinKeyLength)
	config, err := gateway.LoadConfig(environment(map[string]string{"KLEIA_TOOLKIT_API_KEY": " " + key + "\r\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if config.APIKey != key {
		t.Errorf("key %q, want %q", config.APIKey, key)
	}
	// Padding does not make a short key long enough.
	short := strings.Repeat("k", gateway.MinKeyLength-1)
	if _, err := gateway.LoadConfig(environment(map[string]string{"KLEIA_TOOLKIT_API_KEY": short + "   "})); err == nil {
		t.Error("a short key padded with spaces accepted")
	}
	// Blank is no key.
	if config, err := gateway.LoadConfig(environment(map[string]string{"KLEIA_TOOLKIT_API_KEY": " \n"})); err != nil || config.APIKey != "" {
		t.Errorf("blank key: %q, %v", config.APIKey, err)
	}
}

func TestLoadConfigRefuses(t *testing.T) {
	for name, variables := range map[string]map[string]string{
		"a short key":                          {"KLEIA_TOOLKIT_API_KEY": strings.Repeat("a", gateway.MinKeyLength-1)},
		"a non-http URL":                       {"KLEIA_TOOLKIT_EMBEDDINGS_URL": "ftp://embeddings"},
		"a URL with no host":                   {"KLEIA_TOOLKIT_EMBEDDINGS_URL": "http://"},
		"an unparsable URL":                    {"KLEIA_TOOLKIT_EMBEDDINGS_URL": "http://%zz"},
		"a non-http light model URL":           {"KLEIA_TOOLKIT_LIGHT_MODEL_URL": "ftp://light-model"},
		"a light model rate of 0":              {"KLEIA_TOOLKIT_LIGHT_MODEL_RATE": "0"},
		"a negative light model rate":          {"KLEIA_TOOLKIT_LIGHT_MODEL_RATE": "-5"},
		"a light model rate that is no number": {"KLEIA_TOOLKIT_LIGHT_MODEL_RATE": "fast"},
	} {
		if _, err := gateway.LoadConfig(environment(variables)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestLoadConfigReadsTheIndex(t *testing.T) {
	config, err := gateway.LoadConfig(environment(map[string]string{
		"KLEIA_TOOLKIT_QDRANT_URL":        " http://qdrant:6334/ ",
		"KLEIA_TOOLKIT_QDRANT_API_KEY":    "secret",
		"KLEIA_TOOLKIT_QDRANT_COLLECTION": "Team_index-2",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if config.QdrantURL != "http://qdrant:6334" || config.QdrantAPIKey != "secret" || config.QdrantCollection != "Team_index-2" {
		t.Errorf("config %+v", config)
	}
	for name, variables := range map[string]map[string]string{
		"a non-http Qdrant URL":       {"KLEIA_TOOLKIT_QDRANT_URL": "grpc://qdrant:6334"},
		"a collection with a dot":     {"KLEIA_TOOLKIT_QDRANT_COLLECTION": "kleia.v1"},
		"a collection with a space":   {"KLEIA_TOOLKIT_QDRANT_COLLECTION": "my index"},
		"a collection too long":       {"KLEIA_TOOLKIT_QDRANT_COLLECTION": strings.Repeat("k", 65)},
		"a collection with an accent": {"KLEIA_TOOLKIT_QDRANT_COLLECTION": "clé"},
	} {
		if _, err := gateway.LoadConfig(environment(variables)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := gateway.LoadConfig(environment(map[string]string{"KLEIA_TOOLKIT_QDRANT_COLLECTION": strings.Repeat("k", 64)})); err != nil {
		t.Errorf("64 characters: %v", err)
	}
}

func TestLoadConfigReadsTheJobs(t *testing.T) {
	config, err := gateway.LoadConfig(environment(map[string]string{
		"KLEIA_TOOLKIT_DOCLING_URL":         "http://docling:5001/",
		"KLEIA_TOOLKIT_PANDOC_URL":          "http://pandoc:3030",
		"KLEIA_TOOLKIT_REDIS_URL":           "redis://:secret@redis:6379/0",
		"KLEIA_TOOLKIT_UPLOAD_DIR":          "/data/uploads",
		"KLEIA_TOOLKIT_UPLOAD_BUDGET_BYTES": "1073741824",
		"KLEIA_TOOLKIT_DOCLING_WORKERS":     "2",
		"KLEIA_TOOLKIT_DOCLING_QUEUE":       "8",
		"KLEIA_TOOLKIT_DOCLING_TIMEOUT":     "120s",
		"KLEIA_TOOLKIT_PANDOC_TIMEOUT":      "90",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if config.DoclingURL != "http://docling:5001" || config.PandocURL != "http://pandoc:3030" || config.RedisURL != "redis://:secret@redis:6379/0" ||
		config.UploadDirectory != "/data/uploads" {
		t.Errorf("config %+v", config)
	}
	want := gateway.Limits{
		BudgetBytes: 1 << 30,
		Documents:   gateway.Queue{Workers: 2, Size: 8, Timeout: 120 * time.Second},
		Books:       gateway.Queue{Timeout: 90 * time.Second},
	}
	if config.Limits != want {
		t.Errorf("limits %+v, want %+v", config.Limits, want)
	}
}

func TestLoadConfigRefusesWrongJobs(t *testing.T) {
	for name, variables := range map[string]map[string]string{
		"a non-redis URL":     {"KLEIA_TOOLKIT_REDIS_URL": "http://redis:6379"},
		"a redis URL no host": {"KLEIA_TOOLKIT_REDIS_URL": "redis://"},
		"a non-http docling":  {"KLEIA_TOOLKIT_DOCLING_URL": "ftp://docling"},
		"a zero budget":       {"KLEIA_TOOLKIT_UPLOAD_BUDGET_BYTES": "0"},
		"workers in words":    {"KLEIA_TOOLKIT_PANDOC_WORKERS": "two"},
		"a huge queue":        {"KLEIA_TOOLKIT_DOCLING_QUEUE": "99999999"},
		"a negative timeout":  {"KLEIA_TOOLKIT_DOCLING_TIMEOUT": "-5s"},
		"a timeout in words":  {"KLEIA_TOOLKIT_PANDOC_TIMEOUT": "soon"},
	} {
		if _, err := gateway.LoadConfig(environment(variables)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestLoadConfigReadsTheLightModel(t *testing.T) {
	config, err := gateway.LoadConfig(environment(map[string]string{
		"KLEIA_TOOLKIT_LIGHT_MODEL_URL":  " http://light-model:8080/ ",
		"KLEIA_TOOLKIT_LIGHT_MODEL_RATE": " 12 ",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if config.LightModelURL != "http://light-model:8080" || config.LightModelRate != 12 {
		t.Errorf("light model %q at %d a minute", config.LightModelURL, config.LightModelRate)
	}
}
