package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/sandboxtest"
)

// Steps of the sandbox contract (E20-1): the sandboxtest fake records each
// Start without spawning, and the four sandbox error codes are catalogued and
// translated.

type sandboxWorld struct {
	fake *sandboxtest.Sandbox
	run  ports.SandboxRun
	err  error
}

var sbx *sandboxWorld

func initSandbox(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		sbx = &sandboxWorld{}
		return ctx, nil
	})

	sc.Step(`^a sandbox fake$`, func() { sbx.fake = sandboxtest.New() })
	sc.Step(`^the sandbox fails to start with the error code "([^"]+)"$`, func(code string) {
		sbx.fake.Fail(errcode.New(errcode.Code(code)))
	})
	sc.Step(`^the sandbox fails to start with the error code "([^"]+)" and the parameter "([^"]+)" = "([^"]+)"$`,
		func(code, key, value string) {
			sbx.fake.Fail(errcode.New(errcode.Code(code), key, value))
		})
	sc.Step(`^the caller started the sandbox with the executable "([^"]*)"$`, func(ctx context.Context, exe string) error {
		return sbx.start(ctx, ports.SandboxSpec{Executable: exe})
	})
	sc.Step(`^the caller starts the sandbox with the executable "([^"]*)", the arguments "([^"]*)", the model "([^"]*)" and the scratch folder "([^"]*)"$`,
		func(ctx context.Context, exe, args, model, scratch string) {
			_ = sbx.start(ctx, ports.SandboxSpec{
				Executable: exe, Args: strings.Fields(args), ModelPath: model, ScratchDir: scratch,
			})
		})
	sc.Step(`^the caller stops the run$`, func(ctx context.Context) error {
		if sbx.run.Stop == nil {
			return errors.New("the run has no Stop")
		}
		return sbx.run.Stop(ctx)
	})

	sc.Step(`^the start succeeds$`, func() error { return sbx.err })
	sc.Step(`^the fake recorded (\d+) starts?$`, func(n int) error {
		if got := len(sbx.fake.Starts()); got != n {
			return fmt.Errorf("recorded %d starts, want %d", got, n)
		}
		return nil
	})
	sc.Step(`^the fake recorded (\d+) stops?$`, func(n int) error {
		if got := sbx.fake.Stops(); got != n {
			return fmt.Errorf("recorded %d stops, want %d", got, n)
		}
		return nil
	})
	sc.Step(`^the recorded start has the executable "([^"]*)", the arguments "([^"]*)", the model "([^"]*)" and the scratch folder "([^"]*)"$`,
		func(exe, args, model, scratch string) error {
			starts := sbx.fake.Starts()
			if len(starts) == 0 {
				return errors.New("no start recorded")
			}
			got := starts[0]
			if got.Executable != exe || got.ModelPath != model || got.ScratchDir != scratch ||
				!slices.Equal(got.Args, strings.Fields(args)) {
				return fmt.Errorf("recorded %+v", got)
			}
			return nil
		})
	sc.Step(`^the run gives an endpoint and an empty token$`, func() error {
		if sbx.run.Endpoint == "" {
			return errors.New("empty endpoint")
		}
		if sbx.run.Token != "" {
			return fmt.Errorf("token %q, want empty", sbx.run.Token)
		}
		return nil
	})
	sc.Step(`^the start fails with the error code "([^"]+)"$`, func(code string) error {
		coded, ok := errcode.As(sbx.err)
		if !ok {
			return fmt.Errorf("error %w is not coded", sbx.err)
		}
		if string(coded.Code) != code {
			return fmt.Errorf("code %q, want %q", coded.Code, code)
		}
		return nil
	})
	sc.Step(`^the start error parameter "([^"]+)" is "([^"]*)"$`, func(key, want string) error {
		coded, ok := errcode.As(sbx.err)
		if !ok {
			return fmt.Errorf("error %w is not coded", sbx.err)
		}
		if coded.Params[key] != want {
			return fmt.Errorf("parameter %s = %q, want %q", key, coded.Params[key], want)
		}
		return nil
	})

	sc.Step(`^the catalogue contains the error code "([^"]+)"$`, func(code string) error {
		if !slices.Contains(errcode.Catalogue(), errcode.Code(code)) {
			return fmt.Errorf("%s is not in the catalogue", code)
		}
		return nil
	})
	sc.Step(`^the error code "([^"]+)" has an "([^"]+)" and a "([^"]+)" translation$`, func(code, first, second string) error {
		dir := filepath.Join("..", "..", "frontend", "src", "shared", "i18n", "locales")
		for _, locale := range []string{first, second} {
			data, err := os.ReadFile(filepath.Join(dir, locale+".json"))
			if err != nil {
				return err
			}
			var tree map[string]any
			if err := json.Unmarshal(data, &tree); err != nil {
				return err
			}
			var node any = tree
			for _, part := range strings.Split("errors."+code, ".") {
				m, _ := node.(map[string]any)
				node = m[part]
			}
			if s, _ := node.(string); s == "" {
				return fmt.Errorf("%s: no translation for %s", locale, code)
			}
		}
		return nil
	})
}

func (w *sandboxWorld) start(ctx context.Context, spec ports.SandboxSpec) error {
	w.run, w.err = w.fake.Start(ctx, spec)
	return w.err
}
