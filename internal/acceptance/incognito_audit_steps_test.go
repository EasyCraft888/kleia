package acceptance_test

import (
	"context"
	"errors"
	"fmt"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/incognitotest"
)

// Steps of the Audit log switch (E15-2): they drive the shared core world
// (core_steps_test.go) with the incognito fake, in English.

// auditIncognito returns the scenario's incognito fake, handed to the core
// the first time it is needed.
func auditIncognito() *incognitotest.Incognito {
	if f, ok := world.incognito.(*incognitotest.Incognito); ok {
		return f
	}
	f := incognitotest.New()
	world.incognito = f
	return f
}

func initIncognitoAudit(sc *godog.ScenarioContext) {
	sc.Step(`^these tools, each with the user's permission:$`, func(table *godog.Table) error {
		for _, row := range table.Rows[1:] {
			name, permission := row.Cells[0].Value, row.Cells[1].Value
			level := map[string]ports.PermissionLevel{
				"auto": ports.LevelAuto, "confirm": ports.LevelConfirm, "forbidden": ports.LevelForbidden,
			}[permission]
			if level == "" {
				return fmt.Errorf("unknown permission %q", permission)
			}
			h := commandtest.NewHandler(name)
			h.Impact = command.ReadOnly
			if level != ports.LevelAuto {
				h.Impact = command.SideEffect
			}
			world.rules = append(world.rules, ports.PermissionRule{Pattern: name, Level: level})
			world.handlers[name] = h
			world.order = append(world.order, name)
		}
		return nil
	})
	sc.Step(`^the tool "([^"]+)" expects arguments matching the schema:$`, func(name string, schema *godog.DocString) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		h.Schema = schema.Content
		return nil
	})

	sc.Step(`^incognito is not turned on$`, func() {
		auditIncognito().Set(false, ports.IncognitoSettings{AuditLog: true, History: true, Logs: true})
	})
	sc.Step(`^incognito is on with the Audit log switch in effect$`, func() {
		auditIncognito().Set(true, ports.IncognitoSettings{AuditLog: true, History: true, Logs: true})
	})
	sc.Step(`^incognito is on with the Audit log switch not in effect$`, func() {
		auditIncognito().Set(true, ports.IncognitoSettings{AuditLog: false, History: true, Logs: true})
	})
	sc.Step(`^the user switched incognito off$`, func(ctx context.Context) error {
		return auditIncognito().Deactivate(ctx)
	})
	sc.Step(`^the journal cannot be written$`, func() { world.journal.Err = errors.New("disk full") })

	sc.Step(`^the user approves any request$`, func() {
		world.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce}, nil
		}
	})
	sc.Step(`^the user rejects any request$`, func() {
		world.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{Verdict: ports.VerdictRejected}, nil
		}
	})

	sc.Step(`^the model called "([^"]+)"$`, func(ctx context.Context, name string) error { return world.execute(ctx, name, "{}") })
	sc.Step(`^the model calls "([^"]+)"$`, func(ctx context.Context, name string) error { return world.execute(ctx, name, "{}") })
	sc.Step(`^the model calls "(files\.[a-z]+)" with (\{.*\})$`, func(ctx context.Context, name, args string) error {
		return world.execute(ctx, name, args)
	})

	sc.Step(`^the call ends as "([^"]+)"$`, func(want string) error {
		if !world.called {
			return errors.New("no tool call in the scenario")
		}
		if got := world.result.Status; got != command.Status(want) {
			return fmt.Errorf("call ended as %q, expected %q (note: %q)", got, want, world.result.Note)
		}
		return nil
	})
	sc.Step(`^the call returns no error$`, func() error {
		if world.execErr != nil {
			return fmt.Errorf("the call returned an error: %w", world.execErr)
		}
		return nil
	})
	sc.Step(`^the tool "([^"]+)" was run (\d+) time\(s\)$`, func(name string, n int) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		if got := len(h.Calls()); got != n {
			return fmt.Errorf("tool run %d time(s), expected %d", got, n)
		}
		return nil
	})
	sc.Step(`^(\d+) approval request\(s\) were made$`, func(n int) error {
		if got := len(world.approver.Requests()); got != n {
			return fmt.Errorf("%d approval request(s), expected %d", got, n)
		}
		return nil
	})
	sc.Step(`^the journal holds no entry$`, func() error {
		if got := world.journal.Entries(); len(got) != 0 {
			return fmt.Errorf("%d journal entries, expected none: %+v", len(got), got)
		}
		return nil
	})
	sc.Step(`^the journal holds one entry with the decision "([^"]+)" and the outcome "([^"]+)"$`, func(decision, outcome string) error {
		entries := world.journal.Entries()
		if len(entries) != 1 {
			return fmt.Errorf("%d journal entries, expected 1", len(entries))
		}
		if e := entries[0]; e.Decision != ports.DecisionKind(decision) || e.Outcome != ports.Outcome(outcome) {
			return fmt.Errorf("journal: decision %q and outcome %q, expected %q and %q", e.Decision, e.Outcome, decision, outcome)
		}
		return nil
	})
}
