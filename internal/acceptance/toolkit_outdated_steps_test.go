package acceptance_test

import (
	"context"
	"errors"
	"fmt"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Outdated toolkit gateway steps (E45-6, ADR 0084), on the world of the
// toolkit settings (toolkitSettingsWorld): the old toolkit is a fake
// gateway of another API revision (startOldToolkit), the current one the
// real gateway (fakeGateway), both reached by the desktop's gateway client.

// oldToolkitOf is the old toolkit of the scenario, nil when it has none.
var oldToolkitOf *oldToolkit

// probed is the failure of the last embedder test of the scenario.
var probed error

func initToolkitOutdated(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		oldToolkitOf, probed = nil, nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if oldToolkitOf != nil {
			oldToolkitOf.stop()
			oldToolkitOf = nil
		}
		return ctx, nil
	})
	world := func() (*toolkitSettingsWorld, error) {
		if tsx == nil {
			return nil, errors.New("no toolkit settings: the Background declares them")
		}
		return tsx, nil
	}
	old := func() (*oldToolkit, error) {
		if oldToolkitOf == nil {
			return nil, errors.New("no old toolkit in the scenario")
		}
		return oldToolkitOf, nil
	}

	step(sc, `^an old Kleia toolkit of API revision (\d+) is the toolkit address$`, func(revision int) error {
		w, err := world()
		if err != nil {
			return err
		}
		oldToolkitOf = startOldToolkit(uint32(revision)) //nolint:gosec // a small revision of the scenario
		s := w.store.Current()
		s.Toolkit = ports.ToolkitSettings{URL: oldToolkitOf.url}
		return w.store.Save(s)
	})
	step(sc, `^the user tests the toolkit embedder of the settings$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		_, probed = w.client.ProbeEmbeddings(ctx, w.store.Current().Toolkit, "")
		return nil
	})
	step(sc, `^Kleia tests the toolkit's index of the settings$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		// The index needs this computer's installation id (E45-5).
		c := toolkitgrpc.New(toolkitgrpc.Options{Dialer: gatewayDialer, Installation: "123e4567-e89b-42d3-a456-426614174000"})
		defer func() { _ = c.Close() }()
		probed = c.CheckIndex(ctx, w.store.Current().Toolkit)
		return nil
	})
	step(sc, `^that test fails with the code "([^"]+)"(?:, requiring the revision "([^"]+)" and finding "([^"]+)")?$`, func(code, required, found string) error {
		c, ok := errcode.As(probed)
		if !ok || string(c.Code) != code {
			return fmt.Errorf("the test answered %s, want %s", described(probed), code)
		}
		if required != "" && (c.Params["id"] != ports.KleiaToolkit || c.Params["required"] != required || c.Params["found"] != found) {
			return fmt.Errorf("the test answered %v, want {id: kleia_toolkit, required: %s, found: %s}", c.Params, required, found)
		}
		return nil
	})
	step(sc, `^the old toolkit received only "([^"]+)" calls, without credential$`, func(method string) error {
		o, err := old()
		if err != nil {
			return err
		}
		calls := o.received()
		if len(calls) == 0 {
			return errors.New("the old toolkit received no call")
		}
		for _, c := range calls {
			if methodName(c.method) != method {
				return fmt.Errorf("the old toolkit received %s", c.method)
			}
		}
		return withoutCredential(calls)
	})
	step(sc, `^the toolkit state is "outdated", for the version "([^"]+)" and the revision (\d+)$`, func(version string, revision int) error {
		w, err := world()
		if err != nil {
			return err
		}
		want := wails.ToolkitHealthView{State: wails.ToolkitOutdated, ServerVersion: version, RequiredRevision: revision}
		if w.health != want {
			return fmt.Errorf("the state is %+v, want %+v", w.health, want)
		}
		return nil
	})
	step(sc, `^the old toolkit is upgraded to the current gateway at the same address, serving vectors of (\d+) values$`, func(dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		o, err := old()
		if err != nil {
			return err
		}
		oldToolkitOf = nil
		w.fake, err = o.upgrade(dims)
		return err
	})
}
