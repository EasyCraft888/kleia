package yamlconfig_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
)

func TestLanguageOverride(t *testing.T) {
	for _, c := range []struct {
		yaml    string
		want    string
		invalid bool
	}{
		{yaml: "version: 1\n", want: ""},
		{yaml: "version: 1\nlanguage: fr\n", want: "fr"},
		{yaml: "version: 1\nlanguage: en\n", want: "en"},
		{yaml: "version: 1\nlanguage: de\n", invalid: true},
	} {
		s, problems := yamlconfig.Parse([]byte(c.yaml))
		if c.invalid {
			if len(problems) == 0 {
				t.Errorf("%q: unsupported language accepted", c.yaml)
			}
			continue
		}
		if len(problems) > 0 || s.Language != c.want {
			t.Errorf("%q: language %q, problems %v", c.yaml, s.Language, problems)
		}
	}
}

func TestLanguageRoundTrip(t *testing.T) {
	s := yamlconfig.Defaults()
	s.Language = "fr"
	data, err := yamlconfig.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) > 0 || got.Language != "fr" {
		t.Fatalf("language %q, problems %v", got.Language, problems)
	}
}
