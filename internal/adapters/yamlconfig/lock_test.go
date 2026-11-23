package yamlconfig_test

import (
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
)

func TestLockDeclineRoundTrip(t *testing.T) {
	s := yamlconfig.Defaults()
	data, err := yamlconfig.Marshal(s)
	if err != nil || strings.Contains(string(data), "lock") {
		t.Fatalf("an undeclined lock writes no section: %v\n%s", err, data)
	}
	s.Lock.Declined = true
	data, err = yamlconfig.Marshal(s)
	if err != nil || !strings.Contains(string(data), "lock:\n    declined: true\n") {
		t.Fatalf("the decline is written: %v\n%s", err, data)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || !got.Lock.Declined {
		t.Fatalf("%v %+v\n%s", problems, got.Lock, data)
	}
}

func TestLockSectionValidation(t *testing.T) {
	if s, problems := yamlconfig.Parse([]byte("lock: {}\n")); len(problems) != 0 || s.Lock.Declined {
		t.Errorf("an empty section: %v %+v", problems, s.Lock)
	}
	for name, doc := range map[string]string{
		"a passphrase in the file": "lock:\n  passphrase: hunter22\n",
		"not a boolean":            "lock:\n  declined: maybe\n",
	} {
		if _, problems := yamlconfig.Parse([]byte(doc)); len(problems) == 0 {
			t.Errorf("%s accepted", name)
		}
	}
}
