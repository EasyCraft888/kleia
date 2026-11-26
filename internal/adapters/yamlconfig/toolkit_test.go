package yamlconfig_test

import (
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

func TestToolkitDefaultIsAbsent(t *testing.T) {
	s, problems := yamlconfig.Parse([]byte("version: 1\n"))
	if len(problems) != 0 || s.Toolkit != (ports.ToolkitSettings{}) {
		t.Fatalf("%v %+v", problems, s.Toolkit)
	}
	s.Toolkit.URL = ports.DefaultToolkitURL
	data, _ := yamlconfig.Marshal(s)
	if strings.Contains(string(data), "toolkit") {
		t.Errorf("default toolkit written:\n%s", data)
	}
}

func TestToolkitRoundTrip(t *testing.T) {
	s := yamlconfig.Defaults()
	s.Toolkit = ports.ToolkitSettings{URL: "https://toolkit.example.com", Trusted: true}
	data, err := yamlconfig.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || got.Toolkit != s.Toolkit {
		t.Fatalf("%v %+v\n%s", problems, got.Toolkit, data)
	}
}

func TestToolkitValidation(t *testing.T) {
	for name, yaml := range map[string]string{
		"no scheme":   "toolkit:\n  url: 127.0.0.1:8765\n",
		"ftp":         "toolkit:\n  url: ftp://127.0.0.1\n",
		"reserved id": "providers:\n  - id: kleia_toolkit\n    kind: openai\n    base_url: http://127.0.0.1:1\n",
	} {
		if _, problems := yamlconfig.Parse([]byte("version: 1\n" + yaml)); len(problems) == 0 {
			t.Errorf("%s: accepted", name)
		}
	}
}
