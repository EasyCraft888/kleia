package acceptance_test

import (
	"context"
	"time"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/modules/scratchpad"
	"github.com/easycraft/kleia/internal/modules/subagent"
	"github.com/easycraft/kleia/internal/ports"
)

// E37-1 seam: the only place the delegation steps reach what E37-1 creates
// (the subagent module), next to the scratchpad module it relies on (E36-1).
// Before the subagent module exists, the delegate bodies below return
// errSubagentNotWired and the delegation scenarios fail on it; the
// implementation replaces those bodies, and only them, with the wiring of
// cmd/assistant:
//
//	delegateTool: subagent.Name.
//	newDelegate: return subagent.New(tools, models, usage), nil — models satisfies
//	  the module-local Models (Available, LLM) through session.Models.
//	delegateDefaults: return subagent.Defaults().
//
// Nothing else in the steps names these packages.

// delegateTool is the name of the delegate tool (subagent.Name once it
// exists): the scenarios name it literally.
const delegateTool = subagent.Name

// newDelegate builds the delegate handler on the parent's tools, the
// offered models and the usage tracker (nil: the sub-agent's calls are
// neither priced nor recorded), as cmd/assistant does.
//
// E37-2 seam: the tracker is passed, so the sub-agent's calls reach the
// ledger and the answer's usage line.
func newDelegate(tools agent.Tools, models session.Models, usage session.Usage) (command.Handler, error) {
	return subagent.New(tools, models, usage), nil
}

// delegateDefaults are the default rules of the delegate tool.
func delegateDefaults() []ports.PermissionRule { return subagent.Defaults() }

// scratchpadTools are scratchpad.read and scratchpad.write on the
// conversation store, with their default rules.
func scratchpadTools(store *memstore.Store, now func() time.Time) ([]command.Handler, []ports.PermissionRule, error) {
	return scratchpad.Handlers(scratchpad.Deps{Store: store, Now: now}), scratchpad.Defaults(), nil
}

// scratchpadOf is the content of a conversation's scratchpad in the store.
func scratchpadOf(ctx context.Context, store *memstore.Store, id ports.ConversationID) (string, error) {
	p, err := store.Scratchpad(ctx, id)
	return p.Content, err
}
