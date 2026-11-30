package yamlconfig_test

import (
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

func TestToolkitDefaultIsAbsent(t *testing.T) {
	settings, problems := yamlconfig.Parse([]byte("version: 1\n"))
	if len(problems) != 0 || settings.Toolkit != (ports.ToolkitSettings{}) {
		t.Fatalf("%v %+v", problems, settings.Toolkit)
	}
	settings.Toolkit.URL = ports.DefaultToolkitURL
	data, _ := yamlconfig.Marshal(settings)
	if strings.Contains(string(data), "toolkit") {
		t.Errorf("default toolkit written:\n%s", data)
	}
}

func TestToolkitRoundTrip(t *testing.T) {
	settings := yamlconfig.Defaults()
	settings.Toolkit = ports.ToolkitSettings{URL: "https://toolkit.example.com", Trusted: true}
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || got.Toolkit != settings.Toolkit {
		t.Fatalf("%v %+v\n%s", problems, got.Toolkit, data)
	}
}

// TestToolkitKeyRoundTrip: the file keeps the key's reference and the
// address it was saved for, never the key; a binding without a key is not
// written.
func TestToolkitKeyRoundTrip(t *testing.T) {
	settings := yamlconfig.Defaults()
	ref := ports.ToolkitKeyRef(ports.DefaultToolkitURL)
	settings.Toolkit = ports.ToolkitSettings{APIKey: ref, APIKeyFor: ports.DefaultToolkitURL}
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "api_key: "+string(ref)) || !strings.Contains(string(data), "api_key_for: "+ports.DefaultToolkitURL) {
		t.Fatalf("written:\n%s", data)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || got.Toolkit != settings.Toolkit {
		t.Fatalf("%v %+v\n%s", problems, got.Toolkit, data)
	}
	settings.Toolkit = ports.ToolkitSettings{APIKeyFor: "https://stale.example.com"}
	if data, _ := yamlconfig.Marshal(settings); strings.Contains(string(data), "toolkit") {
		t.Errorf("a binding without a key written:\n%s", data)
	}
}

func TestToolkitValidation(t *testing.T) {
	for name, yaml := range map[string]string{
		"no scheme": "toolkit:\n  url: 127.0.0.1:8765\n",
		"ftp":       "toolkit:\n  url: ftp://127.0.0.1\n",
		"clear key": "toolkit:\n  api_key: sk live key\n",
		// the section writes and deletes the reference it names: never
		// another provider's
		"other provider's key": "toolkit:\n  api_key: provider/openai\n",
		"bare prefix":          "toolkit:\n  api_key: provider/kleia_toolkit\n",
		"reserved id":          "providers:\n  - id: kleia_toolkit\n    kind: openai\n    base_url: http://127.0.0.1:1\n",
	} {
		if _, problems := yamlconfig.Parse([]byte("version: 1\n" + yaml)); len(problems) == 0 {
			t.Errorf("%s: accepted", name)
		}
	}
}
