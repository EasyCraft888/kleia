package yamlconfig_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
)

func TestLanguageOverride(t *testing.T) {
	for _, testCase := range []struct {
		yaml    string
		want    string
		invalid bool
	}{
		{yaml: "version: 1\n", want: ""},
		{yaml: "version: 1\nlanguage: fr\n", want: "fr"},
		{yaml: "version: 1\nlanguage: en\n", want: "en"},
		{yaml: "version: 1\nlanguage: de\n", invalid: true},
	} {
		settings, problems := yamlconfig.Parse([]byte(testCase.yaml))
		if testCase.invalid {
			if len(problems) == 0 {
				t.Errorf("%q: unsupported language accepted", testCase.yaml)
			}
			continue
		}
		if len(problems) > 0 || settings.Language != testCase.want {
			t.Errorf("%q: language %q, problems %v", testCase.yaml, settings.Language, problems)
		}
	}
}

func TestLanguageRoundTrip(t *testing.T) {
	settings := yamlconfig.Defaults()
	settings.Language = "fr"
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) > 0 || got.Language != "fr" {
		t.Fatalf("language %q, problems %v", got.Language, problems)
	}
}
