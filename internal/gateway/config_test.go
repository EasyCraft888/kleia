package gateway_test

import (
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadConfigDefaults(t *testing.T) {
	c, err := gateway.LoadConfig(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c != (gateway.Config{Listen: ":8765", EmbeddingModel: ports.ToolkitEmbeddingModel}) {
		t.Errorf("defaults %+v", c)
	}
}

func TestLoadConfigReadsTheEnvironment(t *testing.T) {
	key := strings.Repeat("a", gateway.MinKeyLength)
	c, err := gateway.LoadConfig(env(map[string]string{
		"KLEIA_TOOLKIT_LISTEN":          "127.0.0.1:9000",
		"KLEIA_TOOLKIT_API_KEY":         key,
		"KLEIA_TOOLKIT_EMBEDDINGS_URL":  " http://embeddings:8080/ ",
		"KLEIA_TOOLKIT_EMBEDDING_MODEL": "other",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := gateway.Config{Listen: "127.0.0.1:9000", APIKey: key, EmbeddingsURL: "http://embeddings:8080", EmbeddingModel: "other"}
	if c != want {
		t.Errorf("config %+v, want %+v", c, want)
	}
}

func TestLoadConfigRefuses(t *testing.T) {
	for name, m := range map[string]map[string]string{
		"a short key":        {"KLEIA_TOOLKIT_API_KEY": strings.Repeat("a", gateway.MinKeyLength-1)},
		"a non-http URL":     {"KLEIA_TOOLKIT_EMBEDDINGS_URL": "ftp://embeddings"},
		"a URL with no host": {"KLEIA_TOOLKIT_EMBEDDINGS_URL": "http://"},
		"an unparsable URL":  {"KLEIA_TOOLKIT_EMBEDDINGS_URL": "http://%zz"},
	} {
		if _, err := gateway.LoadConfig(env(m)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
