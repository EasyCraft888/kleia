package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

type formsWorld struct {
	dir       string
	manifests []module.Manifest
	statuses  []module.Status
	store     *yamlconfig.Store
	secrets   keychain
	saveErr   error
	handler   *commandtest.Handler
	result    command.Result
}

type manifestList []module.Manifest

func (m manifestList) Manifests() []module.Manifest { return m }

func (manifestList) Tester(string) module.AccountTester { return nil }

type manifestModule struct{ m module.Manifest }

func (x manifestModule) Manifest() module.Manifest { return x.m }

// scriptedApprover approves with fixed edited arguments.
type scriptedApprover struct{ edited json.RawMessage }

func (a scriptedApprover) Approve(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
	return ports.Decision{Verdict: ports.VerdictApproved, EditedArgs: a.edited, Scope: ports.ScopeOnce}, nil
}

func (w *formsWorld) settings() (*wails.SettingsService, error) {
	if w.store == nil {
		w.store = yamlconfig.New(filepath.Join(w.dir, "config.yaml"))
		if _, err := w.store.Load(context.Background()); err != nil {
			return nil, err
		}
	}
	return wails.NewSettingsService(w.store, w.secrets, nil, manifestList(w.manifests)), nil
}

func initForms(sc *godog.ScenarioContext) {
	var w *formsWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		dir, err := os.MkdirTemp("", "kleia-forms")
		w = &formsWorld{dir: dir, secrets: keychain{}}
		return ctx, err
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		_ = os.RemoveAll(w.dir)
		return ctx, nil
	})
	step(sc, `^a module "([^"]+)" whose configuration schema uses "([^"]+)"$`, func(id, keyword string) {
		w.manifests = append(w.manifests, module.Manifest{
			ID: id, EnabledByDefault: true,
			ConfigSchema: json.RawMessage(`{"type":"object","properties":{"a":{"type":"string","` + keyword + `":[]}}}`),
		})
	})
	step(sc, `^a module "([^"]+)" with a required "host" and a "retention" of at least 1 day$`, func(id string) {
		w.manifests = append(w.manifests, module.Manifest{
			ID: id, EnabledByDefault: true,
			ConfigSchema: json.RawMessage(`{"type":"object","required":["host"],"properties":{
				"host":{"type":"string","minLength":1},
				"retention":{"type":"integer","minimum":1},
				"token":{"type":"string","format":"password"}}}`),
		})
	})
	step(sc, `^the modules are loaded$`, func() {
		mods := make([]module.Module, 0, len(w.manifests))
		for _, m := range w.manifests {
			mods = append(mods, manifestModule{m})
		}
		w.statuses = module.Resolve(mods, ports.Settings{})
	})
	step(sc, `^the module "([^"]+)" is disabled with the error code "([^"]+)" for "([^"]+)"$`, func(id, code, keyword string) error {
		for _, st := range w.statuses {
			if st.ID == id {
				if st.Enabled || st.Error == nil || string(st.Error.Code) != code || st.Error.Params["keyword"] != keyword {
					return fmt.Errorf("status %+v", st)
				}
				return nil
			}
		}
		return fmt.Errorf("module %s not loaded", id)
	})
	step(sc, `^the user saves the configuration (\{.*\})$`, func(config string) error {
		svc, err := w.settings()
		if err != nil {
			return err
		}
		w.saveErr = svc.SaveModuleConfig(context.Background(), w.manifests[0].ID, json.RawMessage(config), true)
		return nil
	})
	step(sc, `^the save is refused with the error code "([^"]+)"$`, func(code string) error {
		if c, ok := errcode.As(w.saveErr); !ok || string(c.Code) != code {
			return fmt.Errorf("save: %w", w.saveErr)
		}
		return nil
	})
	step(sc, `^the field "([^"]+)" has the error "([^"]+)" with the limit "([^"]+)"$`, func(path, keyword, limit string) error {
		c, _ := errcode.As(w.saveErr)
		for _, f := range c.Fields {
			if f.InstancePath == path && f.Keyword == keyword && f.Params["limit"] == limit {
				return nil
			}
		}
		return fmt.Errorf("fields %+v", c.Fields)
	})
	step(sc, `^the keychain holds "([^"]+)" under "([^"]+)"$`, func(value, ref string) error {
		if w.saveErr != nil {
			return w.saveErr
		}
		if w.secrets[ports.SecretRef(ref)] != value {
			return fmt.Errorf("keychain %v", w.secrets)
		}
		return nil
	})
	step(sc, `^the configuration file does not contain "([^"]+)"$`, func(text string) error {
		data, err := os.ReadFile(w.store.Path())
		if err != nil {
			return err
		}
		if strings.Contains(string(data), text) {
			return fmt.Errorf("file:\n%s", data)
		}
		return nil
	})
	var edited json.RawMessage
	var cmdName string
	step(sc, `^the tool "([^"]+)" requires a "title" of at least 3 characters and asks for validation$`, func(name string) {
		cmdName = name
	})
	step(sc, `^the user approves it with the edited arguments (\{.*\})$`, func(args string) error {
		edited = json.RawMessage(args)
		core, err := command.NewCore(command.Deps{
			Policy:   mustPolicy(commandtest.Rules(cmdName, "confirm")),
			Approver: scriptedApprover{edited: edited},
			Journal:  &commandtest.Journal{Log: &commandtest.Log{}},
		})
		if err != nil {
			return err
		}
		w.handler = commandtest.NewHandler(cmdName)
		w.handler.Schema = `{"type":"object","required":["title"],"properties":{"title":{"type":"string","minLength":3}}}`
		cmd, err := core.Wrap(w.handler)
		if err != nil {
			return err
		}
		w.result, err = cmd.Execute(context.Background(), command.Invocation{Conversation: "c1"}, json.RawMessage(`{"title":"Agenda"}`))
		return err
	})
	step(sc, `^the call ends with the status "([^"]+)"$`, func(status string) error {
		if string(w.result.Status) != status {
			return fmt.Errorf("result %+v", w.result)
		}
		return nil
	})
	step(sc, `^the tool did not run$`, func() error {
		if n := len(w.handler.Calls()); n != 0 {
			return fmt.Errorf("ran %d times", n)
		}
		return nil
	})
}
