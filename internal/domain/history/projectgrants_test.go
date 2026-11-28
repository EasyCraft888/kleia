package history_test

import (
	"context"
	"testing"

	"github.com/easycraft/kleia/internal/domain/history"
	"github.com/easycraft/kleia/internal/domain/incognito"
	"github.com/easycraft/kleia/internal/ports"
)

// The history keeps no project: "this project" goes through project.Grants
// (ADR 0082), never through the history's grants.
func TestTheHistorySavesNoProjectGrant(t *testing.T) {
	h, err := history.New(history.Deps{Persisted: newFake(), Memory: newFake(),
		Mode: incognito.New(func() ports.Settings { return ports.Settings{} })})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := h.Grants().GrantProjectRule(ctx, "c", ports.PermissionRule{Pattern: "a.b", Level: ports.LevelAuto}); err == nil {
		t.Fatal("a project rule saved by the history")
	}
	if err := h.Grants().GrantContaminated(ctx, "c", ports.Grant{Tool: "a.b"}, ports.ScopeProject); err == nil {
		t.Fatal("a project grant saved by the history")
	}
}
