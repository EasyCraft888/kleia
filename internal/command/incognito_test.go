package command_test

import (
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/incognitotest"
)

// TestIncognitoAuditSwitch: with incognito on and the Audit log switch in
// effect, the call is not recorded (the journal is never called, even in debug
// mode, so no entry or Detail is built, and a failing journal cannot fail the
// call); otherwise it is journaled (ADR 0036).
func TestIncognitoAuditSwitch(t *testing.T) {
	cases := []struct {
		name     string
		active   bool
		audit    bool
		recorded bool
	}{
		{"incognito off", false, true, true},
		{"switch not in effect", true, false, true},
		{"switch in effect", true, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inc := incognitotest.New()
			inc.Set(tc.active, ports.IncognitoSettings{AuditLog: tc.audit})
			e := newEnv(t, command.Deps{Debug: true, Incognito: inc}, "*", "auto")
			e.journal.Err = errors.New("disk full")
			cmd := e.wrap(t, e.handler("notes.read", command.ReadOnly, command.Trusted))
			res, err := cmd.Execute(t.Context(), inv(), []byte(`{"path":"a.md"}`))
			if res.Status != command.StatusSuccess {
				t.Fatalf("status %v", res.Status)
			}
			entries := e.journal.Entries()
			if tc.recorded {
				if err == nil || len(entries) != 1 || len(entries[0].Detail) == 0 {
					t.Errorf("expected a journaled call, err = %v, entries = %d", err, len(entries))
				}
				return
			}
			if err != nil || len(entries) != 0 {
				t.Errorf("expected an unrecorded call, err = %v, entries = %d", err, len(entries))
			}
		})
	}
}
