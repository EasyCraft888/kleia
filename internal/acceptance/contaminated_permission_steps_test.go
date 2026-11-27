package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the dedicated permission of contaminated conversations (E27-5,
// ADR 0079): "yes, always, even in contaminated conversations" answered in
// a dialog, the grants set or revoked in the settings and the conversation
// panel, in the core world and the conversations of the conversation
// permission steps.
func initContaminatedPermission(sc *godog.ScenarioContext, with convPermsStep) {
	step(sc, `^the user approves, always, even in contaminated conversations, for (this conversation|their defaults)$`, func(where string) {
		scope := ports.ScopeConversation
		if where == "their defaults" {
			scope = ports.ScopeDefaults
		}
		world.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{Verdict: ports.VerdictApproved, Scope: scope, EvenContaminated: true}, nil
		}
	})
	step(sc, `^the conversation is clean again$`, func() { world.contaminated = false })

	// The user's settings (Settings › Permissions), applied as a save does.
	step(sc, `^the user trusts "([^"]+)" even when contaminated in their settings$`, func(tool string) error {
		return world.applyDefaults(policy.WithGrant(world.contaminatedGrants, ports.Grant{Tool: tool}))
	})
	step(sc, `^the user revokes the dedicated permission of "([^"]+)" in their settings$`, func(tool string) error {
		return world.applyDefaults(slices.DeleteFunc(ports.CloneGrants(world.contaminatedGrants), func(g ports.Grant) bool { return g.Tool == tool }))
	})
	step(sc, `^the user's defaults (trust|do not trust) "([^"]+)" even when contaminated$`, func(trust, tool string) error {
		has := slices.ContainsFunc(world.contaminatedGrants, func(g ports.Grant) bool { return g.Tool == tool })
		if has != (trust == "trust") {
			return fmt.Errorf("the user's defaults hold %+v", world.contaminatedGrants)
		}
		return nil
	})
	step(sc, `^the conversation trusts "([^"]+)" even when contaminated$`, func(tool string) error {
		if world.ownGrants == nil {
			return errors.New("the scenario's conversations have their own settings: name one")
		}
		grants, err := world.ownGrants.ContaminatedGrants(context.Background(), "conversation")
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(grants, func(g ports.Grant) bool { return g.Tool == tool }) {
			return fmt.Errorf("the conversation holds %+v", grants)
		}
		return nil
	})

	step(sc, `^an incognito conversation "([^"]+)"$`, func(name string) error {
		return with(func(w *convPermsWorld) error {
			if _, exists := w.ids[name]; exists {
				return fmt.Errorf("conversation %q declared twice", name)
			}
			if err := w.hist.Activate(context.Background()); err != nil {
				return err
			}
			w.ids[name] = w.hist.Current()
			return nil
		})
	})
	step(sc, `^the conversation "([^"]+)" does not trust "([^"]+)" even when contaminated$`, func(name, tool string) error {
		return with(func(w *convPermsWorld) error {
			id, err := w.id(name)
			if err != nil {
				return err
			}
			v, err := w.svc.Get(context.Background(), string(id))
			if err != nil {
				return err
			}
			if slices.ContainsFunc(v.ContaminatedGrants, func(g wails.GrantView) bool { return g.Tool == tool }) {
				return fmt.Errorf("the panel of %q lists %+v", name, v.ContaminatedGrants)
			}
			return nil
		})
	})

	// The conversation panel (Permissions tab), through the Wails service.
	panel := func(name string, change func([]wails.GrantView) []wails.GrantView) error {
		return with(func(w *convPermsWorld) error {
			id, err := w.id(name)
			if err != nil {
				return err
			}
			ctx := context.Background()
			v, err := w.svc.Get(ctx, string(id))
			if err != nil {
				return err
			}
			return w.svc.SetContaminatedGrants(ctx, string(id), change(v.ContaminatedGrants))
		})
	}
	step(sc, `^the user trusts "([^"]+)" even when contaminated in the panel of "([^"]+)"$`, func(tool, name string) error {
		return panel(name, func(g []wails.GrantView) []wails.GrantView { return append(g, wails.GrantView{Tool: tool}) })
	})
	step(sc, `^the user revokes the dedicated permission of "([^"]+)" in the panel of "([^"]+)"$`, func(tool, name string) error {
		return panel(name, func(g []wails.GrantView) []wails.GrantView {
			return slices.DeleteFunc(g, func(v wails.GrantView) bool { return v.Tool == tool })
		})
	})
	step(sc, `^the conversation "([^"]+)" trusts "([^"]+)" even when contaminated$`, func(name, tool string) error {
		return with(func(w *convPermsWorld) error {
			id, err := w.id(name)
			if err != nil {
				return err
			}
			v, err := w.svc.Get(context.Background(), string(id))
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(v.ContaminatedGrants, func(g wails.GrantView) bool { return g.Tool == tool }) {
				return fmt.Errorf("the panel of %q lists %+v", name, v.ContaminatedGrants)
			}
			return nil
		})
	})
}
