package yamlconfig_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

// TestConstraintsRoundTrip: a rule's constraints are written under the rule
// and read back as they were (ADR 0079).
func TestConstraintsRoundTrip(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "Projects")
	settings := yamlconfig.Defaults()
	settings.Permissions = []ports.PermissionRule{
		{Pattern: "notes.*", Level: ports.LevelAuto},
		{Pattern: "files.*", Level: ports.LevelAuto, Constraints: &ports.Constraints{Folders: []string{directory}, Outside: ports.LevelForbidden}},
		{Pattern: "email.send", Level: ports.LevelConfirm, Constraints: &ports.Constraints{
			Accounts: []string{"work"}, Recipients: []string{"@example.org", "bob@friends.net"}, Outside: ports.LevelConfirm,
		}},
	}
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "constraints:") || strings.Count(string(data), "constraints:") != 2 {
		t.Errorf("constraints not written under their rules:\n%s", data)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || !reflect.DeepEqual(got.Permissions, settings.Permissions) {
		t.Fatalf("%v\n%+v\n%s", problems, got.Permissions, data)
	}
}

// TestConstraintsFoldersExpandHome: "~" is expanded and the folder
// cleaned, an unset outside is confirm.
func TestConstraintsFoldersExpandHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home folder:", err)
	}
	settings, problems := yamlconfig.Parse([]byte("permissions:\n  - pattern: files.*\n    level: auto\n    constraints:\n      folders: [\"~/Projects/\"]\n"))
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	constraints := settings.Permissions[0].Constraints
	if constraints == nil || !reflect.DeepEqual(constraints.Folders, []string{filepath.Join(home, "Projects")}) || constraints.Outside != ports.LevelConfirm {
		t.Fatalf("constraints %+v", constraints)
	}
}

func TestInvalidConstraintsAreRefused(t *testing.T) {
	cases := map[string]string{
		"relative folder": "permissions:\n  - pattern: files.*\n    level: auto\n    constraints: {folders: [Projects]}\n",
		"forbidden rule":  "permissions:\n  - pattern: files.*\n    level: forbidden\n    constraints: {folders: [/p]}\n",
		"outside auto":    "permissions:\n  - pattern: files.*\n    level: auto\n    constraints: {folders: [/p], outside: auto}\n",
		"empty":           "permissions:\n  - pattern: files.*\n    level: auto\n    constraints: {}\n",
		"bad recipient":   "permissions:\n  - pattern: email.send\n    level: auto\n    constraints: {recipients: [bob]}\n",
	}
	for name, document := range cases {
		t.Run(name, func(t *testing.T) {
			_, problems := yamlconfig.Parse([]byte(document))
			if len(problems) != 1 || !strings.Contains(problems[0], "permissions[0]") || !strings.Contains(problems[0], "settings.invalid_constraint") {
				t.Errorf("problems %q", problems)
			}
		})
	}
}
