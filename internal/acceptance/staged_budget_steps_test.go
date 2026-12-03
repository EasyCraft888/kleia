package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/modules/artifact"
)

// Steps of the shared budget of the staged outputs (F11-6, ADR 0087), over
// the world of code-files.feature, whose steps they reuse. What F11-6 adds
// is reached through staged_budget_seam_test.go only.

// stagedKept is whether a conversation the model worked in still holds the
// staged output under its handle.
func stagedKept(code *codeFiles, output string) (bool, error) {
	handle, err := code.handle(output)
	if err != nil {
		return false, err
	}
	for conversation := range code.conversations {
		if _, err := code.staged.Get(conversation, handle); err == nil {
			return true, nil
		}
	}
	return false, nil
}

func initStagedBudget(sc *godog.ScenarioContext, current func() *artifactWorld, codeOf func() *codeFiles) {
	step(sc, `^the outputs of code runs are kept up to (\d+) MiB in total$`, func(mib int) error {
		staged, err := newStagedFilesWithBudget(mib * codeFilesMiB)
		if err != nil {
			return err
		}
		codeOf().staged = staged
		return nil
	})

	step(sc, `^the model creates the artifact "([^"]+)" from the handle "([^"]+)"$`, func(ctx context.Context, name, handle string) error {
		return codeOf().call(ctx, current(), artifact.CreateName, map[string]any{"name": name, "from": handle})
	})

	step(sc, `^the output "([^"]+)" is no longer kept$`, func(output string) error {
		if _, err := current().succeeded(); err != nil {
			return err
		}
		kept, err := stagedKept(codeOf(), output)
		if err != nil {
			return err
		}
		if kept {
			return fmt.Errorf("the output %s is still kept, over a budget the newer outputs fill", output)
		}
		return nil
	})
	step(sc, `^the output "([^"]+)" is still kept$`, func(output string) error {
		if _, err := current().succeeded(); err != nil {
			return err
		}
		kept, err := stagedKept(codeOf(), output)
		if err != nil {
			return err
		}
		if !kept {
			return errors.New("the output " + output + " is no longer kept, though it is among the newest")
		}
		return nil
	})
	step(sc, `^the model is told the file is no longer kept and to run the code again$`, func() error {
		finished, err := current().last()
		if err != nil {
			return err
		}
		told := strings.ToLower(finished.Result)
		for _, want := range []string{"no longer kept", "run the code again"} {
			if !strings.Contains(told, want) {
				return fmt.Errorf("the model read %q, without %q", finished.Result, want)
			}
		}
		return nil
	})
}
