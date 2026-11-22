package toolname_test

import (
	"regexp"
	"testing"

	"github.com/easycraft/kleia/internal/modules/providers/toolname"
)

var apiName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func TestRoundTrip(t *testing.T) {
	for _, name := range []string{"files.read", "docker.list_containers", "plugin.docker.images.prune"} {
		enc := toolname.Encode(name)
		if !apiName.MatchString(enc) {
			t.Errorf("%s → %s: rejected by the APIs", name, enc)
		}
		if dec := toolname.Decode(enc); dec != name {
			t.Errorf("%s → %s → %s", name, enc, dec)
		}
	}
}
