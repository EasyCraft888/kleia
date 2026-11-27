package acceptance_test

import (
	"fmt"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the permission requests and grants in the journal (E27-6, ADR
// 0079), on the core world's journal.
func initPermissionJournal(sc *godog.ScenarioContext) {
	step(sc, `^the journal records the request for "([^"]+)" at the level "([^"]+)" answered "([^"]+)"(?: for the scope "([^"]+)")?$`,
		func(tool, level, status, scope string) error {
			e, err := lastEntryOf(command.PermissionRequestName)
			if err != nil {
				return err
			}
			want := map[string]string{"level": level, "status": status}
			// The name of an unknown tool is not kept.
			if status != string(command.RequestUnknownTool) {
				want["tool"] = tool
			}
			if scope != "" {
				want["scope"] = scope
			}
			if !mapsEqual(e.Facts, want) {
				return fmt.Errorf("the request is journaled with %v, expected %v", e.Facts, want)
			}
			return nil
		})
	step(sc, `^the journal records the request's grant of "([^"]+)" at the level "([^"]+)" for the scope "([^"]+)"( even when contaminated)?(?: inside the folder "([^"]+)")?$`,
		func(tool, level, scope, even, folder string) error {
			e, err := lastEntryOf(command.PermissionRequestName)
			if err != nil {
				return err
			}
			g := e.Grant
			if g == nil || g.Tool != tool || string(g.Level) != level || string(g.Scope) != scope || g.EvenContaminated != (even != "") {
				return fmt.Errorf("the request records the grant %+v", g)
			}
			if folder == "" && g.Constraints != nil || folder != "" && (g.Constraints == nil || !slices.Equal(g.Constraints.Folders, []string{featurePath(folder)})) {
				return fmt.Errorf("the grant's constraints are %+v", g.Constraints)
			}
			return nil
		})
	step(sc, `^the journal records no grant for the request$`, func() error {
		e, err := lastEntryOf(command.PermissionRequestName)
		if err != nil {
			return err
		}
		if e.Grant != nil {
			return fmt.Errorf("the request records the grant %+v", e.Grant)
		}
		return nil
	})
	step(sc, `^the journal records the call of "([^"]+)" with the decision "([^"]+)" (?:for the scope "([^"]+)"( even when contaminated)?|and no grant)$`,
		func(tool, word, scope, even string) error {
			decision, err := lookup(decisions, "decision", word)
			if err != nil {
				return err
			}
			e, err := lastEntryOf(tool)
			if err != nil {
				return err
			}
			if e.Decision != decision {
				return fmt.Errorf("the call is journaled with the decision %q, expected %q", e.Decision, decision)
			}
			if scope == "" {
				if e.Grant != nil {
					return fmt.Errorf("the call records the grant %+v", e.Grant)
				}
				return nil
			}
			if g := e.Grant; g == nil || g.Tool != tool || string(g.Scope) != scope || g.EvenContaminated != (even != "") {
				return fmt.Errorf("the call records the grant %+v", e.Grant)
			}
			return nil
		})
	step(sc, `^the journal never holds "([^"]+)"$`, func(text string) error {
		for _, e := range world.journal.Entries() {
			if dump := fmt.Sprintf("%+v %+v %s", e, e.Grant, e.Detail); strings.Contains(dump, text) {
				return fmt.Errorf("the journal holds %q: %s", text, dump)
			}
		}
		return nil
	})
}

// lastEntryOf is the journal's last entry for tool.
func lastEntryOf(tool string) (ports.JournalEntry, error) {
	entries := world.journal.Entries()
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Tool == tool {
			return entries[i], nil
		}
	}
	return ports.JournalEntry{}, fmt.Errorf("no journal entry for %q among %d", tool, len(entries))
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}
