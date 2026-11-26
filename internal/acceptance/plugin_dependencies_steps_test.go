package acceptance_test

import (
	"context"
	"errors"
	"fmt"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/errcode"
)

// E13-25, install side: a plugin archive declares the plugins it depends on
// (id + version range) in plugin.yaml. The user's preview of that archive
// resolves them against the installed plugins and refuses a dependency that
// is missing, installed at a version outside the range, or that closes a
// cycle, with an error code whose parameters name the dependency. The steps
// drive the real installer on the installWorld (fake Wasm host answering
// tools/list); nothing here names what the ticket creates.

// seedVersion installs a plugin at a version, with its own dependencies, as
// an earlier install left it: the archive under the plugins directory and
// the plugin enabled in the settings.
func (iw *installWorld) seedVersion(id, version string, deps []pluginDependency) error {
	iw.version = version
	iw.caps = nil
	if len(deps) > 0 {
		iw.caps = []string{"modules"}
	}
	iw.modules = nil
	iw.deps = deps
	if err := iw.writeArchive(id, nil); err != nil {
		return err
	}
	if _, err := iw.sign.Install(context.Background(), iw.source, iw.settings); err != nil {
		return err
	}
	iw.remember(id)
	return nil
}

// dependent is the unsigned archive the user picks: version 1.0.0, the
// modules capability a dependency needs, one tool "plan" and one dependency.
func (iw *installWorld) dependent(id, dep, versionRange string) error {
	iw.version = "1.0.0"
	iw.caps = []string{"modules"}
	iw.modules = nil
	iw.deps = []pluginDependency{{id: dep, version: versionRange}}
	if err := iw.writeArchive(id, nil); err != nil {
		return err
	}
	iw.host.tool = "plan"
	return nil
}

// notInstalled checks that the plugin is not on disk.
func (iw *installWorld) notInstalled(id string) error {
	if err := iw.ensure(); err != nil {
		return err
	}
	return iw.absent(id)
}

// installAttempt is the user's preview of the picked archive, kept with
// its refusal: the install screen shows the error code and its parameters.
type installAttempt struct {
	err  error
	done bool
}

func registerDependencyInstall(sc *godog.ScenarioContext, current func() *installWorld) {
	var attempt installAttempt
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		attempt = installAttempt{}
		return ctx, nil
	})
	refusal := func() (*errcode.Error, error) {
		if !attempt.done {
			return nil, errors.New("the user did not try to install the archive")
		}
		if attempt.err == nil {
			return nil, fmt.Errorf("the install preview succeeded, listing %v", current().shown.Tools)
		}
		coded, ok := errcode.As(attempt.err)
		if !ok {
			return nil, fmt.Errorf("install error %w carries no error code", attempt.err)
		}
		return coded, nil
	}

	step(sc, `^no plugin "([^"]*)" is installed$`, func(id string) error {
		return current().notInstalled(id)
	})
	step(sc, `^the plugin "([^"]*)" is installed at version "([^"]*)"$`, func(id, version string) error {
		return current().seedVersion(id, version, nil)
	})
	step(sc, `^the plugin "([^"]*)" is installed at version "([^"]*)" depending on "([^"]*)" "([^"]*)"$`, func(id, version, dep, versionRange string) error {
		return current().seedVersion(id, version, []pluginDependency{{id: dep, version: versionRange}})
	})
	step(sc, `^an unsigned archive of "([^"]*)" depending on "([^"]*)" "([^"]*)"$`, func(id, dep, versionRange string) error {
		return current().dependent(id, dep, versionRange)
	})
	step(sc, `^the user tries to install that archive$`, func() error {
		attempt.err = current().preview()
		attempt.done = true
		return nil
	})
	step(sc, `^the install fails with the code "([^"]*)"$`, func(code string) error {
		coded, err := refusal()
		if err != nil {
			return err
		}
		if string(coded.Code) != code {
			return fmt.Errorf("install refused with %s %v, want %s", coded.Code, coded.Params, code)
		}
		return nil
	})
	step(sc, `^the failure parameter "([^"]*)" is "([^"]*)"$`, func(key, value string) error {
		coded, err := refusal()
		if err != nil {
			return err
		}
		if coded.Params[key] != value {
			return fmt.Errorf("install refused with %s %v, want %s=%s", coded.Code, coded.Params, key, value)
		}
		return nil
	})
}
