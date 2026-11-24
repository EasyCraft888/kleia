package acceptance_test

import (
	"errors"
	"fmt"
	"slices"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the contamination settings (ADR 0048): which sources taint, the
// exceptions, and the session approvals in a tainted conversation.
func initContamination(sc *godog.ScenarioContext) {
	step(sc, `^the output of "([^"]+)" comes from the source "([^"]+)"$`, func(name, source string) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		src := ports.TaintSource(source)
		if !slices.Contains(ports.TaintSources(), src) {
			return fmt.Errorf("unknown source %q", source)
		}
		h.Source = src
		return nil
	})
	step(sc, `^a side-effect tool "([^"]+)" that allows "once" approvals only$`, func(name string) error {
		if _, exists := world.handlers[name]; exists {
			return fmt.Errorf("tool %q declared twice", name)
		}
		h := commandtest.NewHandler(name)
		h.Impact, h.OnceOnly = command.SideEffect, true
		world.handlers[name] = h
		world.order = append(world.order, name)
		return nil
	})
	step(sc, `^the user no longer counts the source "([^"]+)" as tainting$`, func(source string) {
		world.contamination.Ignored = append(world.contamination.Ignored, ports.TaintSource(source))
	})
	step(sc, `^the user made "([^"]+)" an exception to the taint$`, func(pattern string) {
		world.contamination.Exceptions = append(world.contamination.Exceptions, pattern)
	})
	step(sc, `^the user restored the strict rule for tainted conversations$`, func() {
		world.contamination.StrictSession = true
	})
	step(sc, `^the agent's conversation is not tainted$`, func() error {
		if flow.conv.Contaminated {
			return errors.New("conversation tainted")
		}
		return nil
	})
	step(sc, `^the validation (warns|does not warn) that the conversation is tainted$`, func(warns string) error {
		req, err := lastApproval()
		if err != nil {
			return err
		}
		if want := warns == "warns"; req.Contaminated != want {
			return fmt.Errorf("contaminated = %v, expected %v", req.Contaminated, want)
		}
		return nil
	})
}
