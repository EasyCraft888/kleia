package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

type keychain map[ports.SecretRef]string

func (k keychain) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if v, ok := k[ref]; ok {
		return v, nil
	}
	return "", errors.New("not found")
}

func (k keychain) Set(_ context.Context, ref ports.SecretRef, v string) error {
	k[ref] = v
	return nil
}

func (k keychain) Delete(_ context.Context, ref ports.SecretRef) error {
	delete(k, ref)
	return nil
}

type settingsWorld struct {
	dir      string
	store    *yamlconfig.Store
	service  *wails.SettingsService
	secrets  keychain
	approver *commandtest.Approver
	cmd      *command.Command
	refused  error
}

func initSettings(sc *godog.ScenarioContext) {
	var w *settingsWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		dir, err := os.MkdirTemp("", "kleia-settings")
		w = &settingsWorld{dir: dir, secrets: keychain{}}
		return ctx, err
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		_ = os.RemoveAll(w.dir)
		return ctx, nil
	})
	step(sc, `^the settings set "([^"]+)" to "([^"]+)"$`, func(pattern, level string) error {
		w.store = yamlconfig.New(filepath.Join(w.dir, "config.yaml"))
		if _, err := w.store.Load(context.Background()); err != nil {
			return err
		}
		s := w.store.Current()
		s.Permissions = commandtest.Rules(pattern, level)
		if err := w.store.Save(s); err != nil {
			return err
		}
		w.approver = &commandtest.Approver{Log: &commandtest.Log{}}
		core, err := command.NewCore(command.Deps{
			Policy: mustPolicy(s.Permissions), Approver: w.approver, Journal: &commandtest.Journal{Log: &commandtest.Log{}},
		})
		if err != nil {
			return err
		}
		w.cmd, err = core.Wrap(commandtest.NewHandler(pattern))
		if err != nil {
			return err
		}
		w.service = wails.NewSettingsService(w.store, w.secrets, func(s ports.Settings) {
			if p, err := policy.New(s.Permissions); err == nil {
				core.SetPolicy(p)
			}
		}, nil)
		return nil
	})
	step(sc, `^the user sets "([^"]+)" to "([^"]+)" in the settings$`, func(pattern, level string) error {
		return w.service.SavePermissions([]wails.PermissionView{{Pattern: pattern, Level: level}})
	})
	step(sc, `^the user saves the pattern "([^"]+)" in the settings$`, func(pattern string) {
		w.refused = w.service.SavePermissions([]wails.PermissionView{{Pattern: pattern, Level: "auto"}})
	})
	step(sc, `^the next call to "[^"]+" runs without validation$`, func() error {
		res, err := w.cmd.Execute(context.Background(), command.Invocation{Conversation: "c1"}, nil)
		if err != nil {
			return err
		}
		if res.Status != command.StatusSuccess || len(w.approver.Requests()) != 0 {
			return fmt.Errorf("result %+v, %d validations", res, len(w.approver.Requests()))
		}
		return nil
	})
	step(sc, `^the configuration file holds the rule "([^"]+)" at "([^"]+)"$`, func(pattern, level string) error {
		reloaded := yamlconfig.New(w.store.Path())
		s, err := reloaded.Load(context.Background())
		if err != nil {
			return err
		}
		if len(s.Permissions) != 1 || s.Permissions[0].Pattern != pattern || string(s.Permissions[0].Level) != level {
			return fmt.Errorf("permissions %+v", s.Permissions)
		}
		return nil
	})
	step(sc, `^the settings refuse it with the error code "([^"]+)"$`, func(code string) error {
		if got := wails.Classify(w.refused); got == nil || string(got.Code) != code {
			return fmt.Errorf("refusal %w", w.refused)
		}
		return nil
	})
	step(sc, `^the user saves the key "([^"]+)" for "([^"]+)"$`, func(key, id string) error {
		// The key is saved whatever its connection test says (F1-4).
		_, err := w.service.SaveProviderKey(context.Background(), id, key)
		return err
	})
	step(sc, `^the keychain holds the key under "([^"]+)"$`, func(ref string) error {
		if w.secrets[ports.SecretRef(ref)] == "" {
			return fmt.Errorf("keychain %v", w.secrets)
		}
		return nil
	})
	step(sc, `^the configuration file references "([^"]+)" without the key$`, func(ref string) error {
		data, err := os.ReadFile(w.store.Path())
		if err != nil {
			return err
		}
		if !strings.Contains(string(data), ref) || strings.Contains(string(data), "abcdefgh") {
			return fmt.Errorf("file:\n%s", data)
		}
		return nil
	})
	step(sc, `^the settings show the key as "([^"]+)"$`, func(masked string) error {
		for _, p := range w.service.Get(context.Background()).Providers {
			if p.ID == "anthropic" && p.KeyMasked == masked {
				return nil
			}
		}
		return errors.New("masked key not shown")
	})
}
