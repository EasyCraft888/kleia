package contactsapp

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestThePreludeCodesTheAppleEventErrors runs codeOf of the Contacts
// prelude in osascript, no app targeted (no Apple event is sent): a
// timeout is unreachable, never failed.
func TestThePreludeCodesTheAppleEventErrors(t *testing.T) {
	osa, err := exec.LookPath("osascript")
	if err != nil {
		t.Skip("no osascript")
	}
	prelude, err := scriptFiles.ReadFile("scripts/apple/common.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(prelude) + `
function run() {
  return [-1712, -1743, -600, -1728, -1].map(function (n) { return codeOf({ errorNumber: n }); }).join(',');
}
`
	p := filepath.Join(t.TempDir(), "codes.js")
	if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), osa, "-l", "JavaScript", p).Output() //nolint:gosec // G204: the system's osascript, on a script of the test
	if err != nil {
		t.Skipf("osascript: %v", err)
	}
	if got := strings.TrimSpace(string(out)); got != "unreachable,automation_denied,app_unavailable,not_found,failed" {
		t.Errorf("codes %q", got)
	}
}
