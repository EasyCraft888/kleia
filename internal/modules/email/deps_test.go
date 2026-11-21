package email_test

import (
	"os/exec"
	"strings"
	"testing"
)

// TestPortIsProtocolNeutral: the port and its types depend on no mail
// protocol library and on none of their adapters, even transitively.
func TestPortIsProtocolNeutral(t *testing.T) {
	out, err := exec.CommandContext(t.Context(), "go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	forbidden := []string{
		"github.com/emersion/",
		"github.com/easycraft/kleia/internal/modules/email/",
		"github.com/easycraft/kleia/internal/adapters",
	}
	deps := strings.Fields(string(out))
	if len(deps) == 0 {
		t.Fatal("go list returned no package")
	}
	for _, dep := range deps {
		for _, f := range forbidden {
			if strings.HasPrefix(dep, f) {
				t.Errorf("package email depends on %s", dep)
			}
		}
	}
}
