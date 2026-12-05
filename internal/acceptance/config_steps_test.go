package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"
	gokeyring "github.com/zalando/go-keyring"

	"github.com/easycraft/kleia/internal/adapters/keyring"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/domain/lightmodel"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the configuration: loading and safe mode (E5-1), secrets (E5-2),
// forbidden zones (E5-3), external changes (E5-4), module schemas (E5-5).
//
// Everything happens in a temporary folder of the scenario's own: the user's
// real configuration folder is never touched. The system keychain is
// replaced by the go-keyring double, except in the @system-keychain
// scenarios.

// changeTimeout bounds the wait for an external change detected by the file
// watch.
const changeTimeout = 5 * time.Second

type configWorld struct {
	tmp  string
	dirs appdirs.Dirs

	// Configuration.
	store    *yamlconfig.Store
	approved []byte // content approved by the user
	loaded   ports.Settings
	loadErr  error
	retired  []string // settings no longer read, removed from the file
	message  string   // last message to show the user

	// External changes.
	changes   <-chan ports.ConfigChange
	stopWatch context.CancelFunc
	change    *ports.ConfigChange

	// Modules.
	modules []module.Module

	// Secrets.
	secrets     *keyring.Store
	secretValue string
	secretErr   error
	saveErr     error
	env         map[string]*string // original values, restored after the scenario
	realRefs    []ports.SecretRef  // secrets written to the real keychain
	realKeyring bool               // @system-keychain scenario

	// Forbidden zones.
	allowed string
	guard   *fsguard.Guard
	path    string // path asked for by the files module
	target  string // what this path really points to
}

var cfg *configWorld

// keyringMocked tells that the go-keyring double has replaced the real
// keychain: go-keyring does not allow going back.
var keyringMocked bool

func initConfig(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		cfg = &configWorld{env: map[string]*string{}}
		return ctx, nil
	})
	// godog keeps the step's error: the hook only returns the cleanup's.
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		return ctx, cfg.cleanup()
	})

	// Loading (E5-1).
	step(sc, `^a configuration file containing:$`, func(doc *godog.DocString) error {
		return cfg.writeConfig([]byte(doc.Content))
	})
	step(sc, `^an approved configuration file containing:$`, approveConfig)
	step(sc, `^the application loads the configuration$`, func(ctx context.Context) error {
		if err := cfg.ensureDirs(); err != nil {
			return err
		}
		cfg.stopWatching()
		cfg.store = yamlconfig.New(cfg.dirs.ConfigFile())
		cfg.loaded, cfg.loadErr = cfg.store.Load(ctx)
		if cfg.loadErr != nil {
			cfg.message = cfg.loadErr.Error()
		}
		return nil
	})
	step(sc, `^loading reports an invalid configuration that mentions "([^"]+)"$`, func(text string) error {
		var invalid *yamlconfig.InvalidError
		if !errors.As(cfg.loadErr, &invalid) {
			return fmt.Errorf("error %w, expected an invalid configuration", cfg.loadErr)
		}
		return mentions(cfg.message, text)
	})
	step(sc, `^the message mentions "([^"]+)"$`, func(text string) error { return mentions(cfg.message, text) })
	step(sc, `^the message does not contain "([^"]+)"$`, func(text string) error {
		if strings.Contains(cfg.message, text) {
			return fmt.Errorf("the message reproduces %q: %s", text, cfg.message)
		}
		return nil
	})
	step(sc, `^the application starts in safe mode$`, func() error {
		for name, s := range map[string]ports.Settings{"loaded": cfg.loaded, "in force": cfg.store.Current()} {
			if err := safeMode(s); err != nil {
				return fmt.Errorf("configuration %s: %w", name, err)
			}
		}
		return nil
	})
	step(sc, `^a component modifies the copy of the configuration it received$`, func() error {
		return tamper(cfg.loaded)
	})
	step(sc, `^the configuration in force is still the approved file's$`, func() error {
		return sameAsApproved(cfg.store.Current())
	})
	step(sc, `^a new load still gives the approved file's$`, func(ctx context.Context) error {
		s, err := cfg.store.Load(ctx)
		if err != nil {
			return fmt.Errorf("new load: %w", err)
		}
		return sameAsApproved(s)
	})

	// External changes (E5-4).
	step(sc, `^the application watches the configuration$`, func() error { return cfg.watch() })
	step(sc, `^another program replaces "([^"]+)" with "([^"]+)" in the configuration file$`, func(old, replacement string) error {
		return cfg.editExternally(old, replacement)
	})
	step(sc, `^the change is reported as external$`, func() error { return cfg.awaitChange() })
	step(sc, `^the differences show the removed line "([^"]+)" and the added line "([^"]+)"$`, func(removed, added string) error {
		if err := diffHas(cfg.change.Diff, '-', removed); err != nil {
			return err
		}
		return diffHas(cfg.change.Diff, '+', added)
	})
	step(sc, `^the change cannot be applied because "([^"]+)"$`, func(text string) error {
		if len(cfg.change.Problems) == 0 {
			return errors.New("the invalid change reports no problem")
		}
		return mentions(strings.Join(cfg.change.Problems, "\n"), text)
	})
	step(sc, `^the configuration in force still sets "([^"]+)" to "([^"]+)"$`, func(tool, word string) error {
		want, err := lookup(levels, "level", word)
		if err != nil {
			return err
		}
		p, err := policy.New(cfg.store.Current().Permissions)
		if err != nil {
			return fmt.Errorf("policy: %w", err)
		}
		if got := p.Level(tool).Level; got != want {
			return fmt.Errorf("level of %s in force %q, expected %q: change applied silently", tool, got, want)
		}
		return nil
	})

	// Module schemas (E5-5).
	step(sc, `^the module "([^"]+)" whose configuration follows the schema:$`, func(id string, schema *godog.DocString) {
		cfg.modules = append(cfg.modules, fakeModule{module.Manifest{
			ID: id, Version: "1.0.0", EnabledByDefault: true, ConfigSchema: json.RawMessage(schema.Content),
		}})
	})
	step(sc, `^the module "([^"]+)" with no particular configuration$`, func(id string) {
		cfg.modules = append(cfg.modules, fakeModule{module.Manifest{
			ID: id, Version: "1.0.0", EnabledByDefault: true, ConfigSchema: json.RawMessage(`{"type": "object"}`),
		}})
	})
	step(sc, `^the module "([^"]+)" is disabled with a message that mentions "([^"]+)"$`, func(id, text string) error {
		st, err := cfg.moduleStatus(id)
		if err != nil {
			return err
		}
		if st.Enabled {
			return fmt.Errorf("module %s active despite a non-matching configuration", id)
		}
		cfg.message = st.Problem
		return mentions(st.Problem, text)
	})
	step(sc, `^the module "([^"]+)" is active$`, func(id string) error {
		st, err := cfg.moduleStatus(id)
		if err != nil {
			return err
		}
		if !st.Enabled || st.Problem != "" {
			return fmt.Errorf("module %s: active %v, problem %q", id, st.Enabled, st.Problem)
		}
		return nil
	})

	// Secrets (E5-2).
	step(sc, `^a simulated, empty system keychain$`, func() error {
		gokeyring.MockInit()
		keyringMocked = true
		return cfg.useKeyring()
	})
	step(sc, `^an unavailable system keychain$`, func() error {
		gokeyring.MockInitWithError(errors.New("org.freedesktop.secrets not found"))
		keyringMocked = true
		return cfg.useKeyring()
	})
	step(sc, `^a failing system keychain that copies "([^"]+)" into its errors$`, func(value string) error {
		gokeyring.MockInitWithError(errors.New("access denied for " + value))
		keyringMocked = true
		return cfg.useKeyring()
	})
	step(sc, `^the real system keychain$`, func() error {
		if keyringMocked {
			return errors.New("the system keychain was replaced by a double in a previous scenario: " +
				"run this scenario alone (-godog.tags=@system-keychain)")
		}
		cfg.realKeyring = true
		return cfg.useKeyring()
	})
	step(sc, `^the environment variable "([^"]+)" is "([^"]*)"$`, func(name, value string) error {
		return cfg.setenv(name, &value)
	})
	step(sc, `^the secret "([^"]+)" is stored in the keychain with the value "([^"]+)"$`, func(ctx context.Context, ref, value string) error {
		if err := cfg.secrets.Set(ctx, ports.SecretRef(ref), value); err != nil {
			return fmt.Errorf("keychain: %w", err)
		}
		return nil
	})
	step(sc, `^the application saves the secret "([^"]+)" with the value "([^"]+)"$`, func(ctx context.Context, ref, value string) {
		if cfg.realKeyring {
			cfg.realRefs = append(cfg.realRefs, ports.SecretRef(ref))
		}
		cfg.saveErr = cfg.secrets.Set(ctx, ports.SecretRef(ref), value)
		if cfg.saveErr != nil {
			cfg.message = cfg.saveErr.Error()
		}
	})
	step(sc, `^the application deletes the secret "([^"]+)"$`, func(ctx context.Context, ref string) error {
		if err := cfg.secrets.Delete(ctx, ports.SecretRef(ref)); err != nil {
			return fmt.Errorf("deletion: %w", err)
		}
		return nil
	})
	step(sc, `^the application reads the secret "([^"]+)"$`, func(ctx context.Context, ref string) {
		cfg.secretValue, cfg.secretErr = cfg.secrets.Get(ctx, ports.SecretRef(ref))
		cfg.message = ""
		if cfg.secretErr != nil {
			cfg.message = cfg.secretErr.Error()
		}
	})
	step(sc, `^it gets the value "([^"]*)"$`, func(want string) error {
		if cfg.secretErr != nil {
			return fmt.Errorf("read: %w", cfg.secretErr)
		}
		if cfg.secretValue != want {
			return fmt.Errorf("value %q, expected %q", cfg.secretValue, want)
		}
		return nil
	})
	step(sc, `^the secret is not found$`, func() error {
		if !errors.Is(cfg.secretErr, keyring.ErrNotFound) {
			return fmt.Errorf("error %w, expected a secret not found", cfg.secretErr)
		}
		return nil
	})
	step(sc, `^saving (?:fails|is refused)$`, func() error {
		if cfg.saveErr == nil {
			return errors.New("saving succeeded")
		}
		return nil
	})
	step(sc, `^the application saves a provider "([^"]+)" whose key is "([^"]+)"$`, func(ctx context.Context, id, key string) error {
		if err := cfg.ensureDirs(); err != nil {
			return err
		}
		cfg.store = yamlconfig.New(cfg.dirs.ConfigFile())
		if _, err := cfg.store.Load(ctx); err != nil {
			return fmt.Errorf("load: %w", err)
		}
		s := yamlconfig.Defaults()
		s.Providers = []ports.ProviderConfig{{ID: id, Kind: "anthropic", APIKey: ports.SecretRef(key)}}
		cfg.saveErr = cfg.store.Save(s)
		cfg.message = ""
		if cfg.saveErr != nil {
			cfg.message = cfg.saveErr.Error()
		}
		return nil
	})
	// Retired settings (E47-5).
	step(sc, `^the configuration loads without a problem$`, func() error {
		if cfg.loadErr != nil || cfg.loaded.SafeMode {
			return fmt.Errorf("safe mode %t, error %w", cfg.loaded.SafeMode, cfg.loadErr)
		}
		return nil
	})
	step(sc, `^the application removes the settings it no longer reads$`, func() error {
		retired, err := cfg.store.DropRetired()
		cfg.retired = retired
		return err
	})
	step(sc, `^the user is told these settings were removed: "([^"]+)"$`, func(names string) error {
		if got := strings.Join(cfg.retired, ", "); got != names {
			return fmt.Errorf("removed %q, want %q", got, names)
		}
		return nil
	})
	step(sc, `^the user is told nothing$`, func() error {
		if len(cfg.retired) > 0 {
			return fmt.Errorf("removed %v", cfg.retired)
		}
		return nil
	})
	step(sc, `^the semantic index is the one on this computer$`, func() error {
		if store := cfg.loaded.Knowledge.Store; !store.Local() || !store.ConsentedAt.IsZero() {
			return fmt.Errorf("the semantic index is %+v, want the local one, with no consent", store)
		}
		return nil
	})
	step(sc, `^the semantic index is the Kleia toolkit's, consented on "([^"]+)"$`, func(date string) error {
		consented, err := time.Parse(time.RFC3339, date)
		if err != nil {
			return fmt.Errorf("date: %w", err)
		}
		if store := cfg.loaded.Knowledge.Store; store.Provider != ports.KleiaToolkit || !store.ConsentedAt.Equal(consented) {
			return fmt.Errorf("the semantic index is %+v, want the toolkit's, consented on %s", store, date)
		}
		return nil
	})
	step(sc, `^the loaded configuration holds the light model switch "([^"]+)" set to (true|false)$`, func(feature, value string) error {
		stored := lightmodel.Stored(cfg.loaded.LightModel, lightmodel.Feature(feature))
		if stored == nil || *stored != (value == "true") {
			return fmt.Errorf("switch %s loaded as %v, want %s", feature, stored, value)
		}
		return nil
	})
	// Retired keys back (F16-2): the CLI modules and the source "cli".
	step(sc, `^the loaded configuration holds the module "([^"]+)" (enabled|disabled)$`, func(id, state string) error {
		loaded, ok := cfg.loaded.Modules[id]
		if !ok {
			return fmt.Errorf("the loaded configuration holds no module %s", id)
		}
		if want := state == "enabled"; loaded.Enabled != want {
			return fmt.Errorf("module %s enabled: %t, want %t", id, loaded.Enabled, want)
		}
		return nil
	})
	step(sc, `^the loaded configuration no longer counts the source "([^"]+)" as tainting$`, func(source string) error {
		if !slices.Contains(cfg.loaded.Contamination.Ignored, ports.TaintSource(source)) {
			return fmt.Errorf("ignored sources %v, want %s in them", cfg.loaded.Contamination.Ignored, source)
		}
		return nil
	})
	step(sc, `^the configuration file (contains|does not contain) the text "([^"]+)"$`, func(verb, text string) error {
		for _, f := range []string{cfg.dirs.ConfigFile(), cfg.dirs.ConfigFile() + ".approved"} {
			data, err := os.ReadFile(f)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("reading the file: %w", err)
			}
			has := bytes.Contains(data, []byte(text))
			switch {
			case verb == "contains" && f == cfg.dirs.ConfigFile() && !has:
				return fmt.Errorf("%s does not contain %q:\n%s", filepath.Base(f), text, data)
			case verb == "does not contain" && has:
				return fmt.Errorf("%s contains %q in plain text", filepath.Base(f), text)
			}
		}
		return nil
	})

	// Forbidden zones (E5-3).
	step(sc, `^a folder allowed by the user that contains the application's folders$`, func() error { return cfg.layout() })
	step(sc, `^the files module targets the zone "([^"]+)" through (an absolute path|a relative path|a symbolic link)$`, func(zone, form string) error {
		return cfg.aim(zone, form)
	})
	step(sc, `^the files module targets an ordinary document through (an absolute path|a relative path|a symbolic link)$`, func(form string) error {
		return cfg.aim("document", form)
	})
	step(sc, `^access is denied for reading and writing, because the zone is protected$`, func() error {
		for _, access := range []fsguard.Access{fsguard.Read, fsguard.Write} {
			got, err := cfg.guard.Check(cfg.path, access)
			if !errors.Is(err, fsguard.ErrProtected) {
				return fmt.Errorf("%s (%s): access %q, error %w, expected a refusal for a protected zone", cfg.path, accessName(access), got, err)
			}
		}
		return nil
	})
	step(sc, `^access is granted for reading and writing$`, func() error {
		want, err := filepath.EvalSymlinks(cfg.target)
		if err != nil {
			return fmt.Errorf("resolving the target: %w", err)
		}
		for _, access := range []fsguard.Access{fsguard.Read, fsguard.Write} {
			got, err := cfg.guard.Check(cfg.path, access)
			if err != nil {
				return fmt.Errorf("%s (%s) refused: %w", cfg.path, accessName(access), err)
			}
			if got != want {
				return fmt.Errorf("%s (%s) resolved to %s, expected %s", cfg.path, accessName(access), got, want)
			}
		}
		return nil
	})
}

// Temporary folder and cleanup.

func (w *configWorld) ensureDirs() error {
	if w.tmp != "" {
		return nil
	}
	tmp, err := os.MkdirTemp("", "kleia-acceptance-*")
	if err != nil {
		return fmt.Errorf("temporary folder: %w", err)
	}
	w.tmp = tmp
	w.allowed = filepath.Join(tmp, "home")
	w.dirs = appdirs.In(filepath.Join(w.allowed, appdirs.Name))
	if err := os.MkdirAll(w.dirs.Config, 0o700); err != nil {
		return fmt.Errorf("configuration folder: %w", err)
	}
	return nil
}

func (w *configWorld) stopWatching() {
	if w.stopWatch != nil {
		w.stopWatch()
		// Waits for the watch to stop before deleting the folder.
		for range w.changes {
		}
		w.stopWatch, w.changes = nil, nil
	}
}

func (w *configWorld) cleanup() error {
	w.stopWatching()
	var errs []error
	for _, ref := range w.realRefs {
		if err := w.secrets.Delete(context.Background(), ref); err != nil {
			errs = append(errs, fmt.Errorf("keychain cleanup: %w", err))
		}
	}
	for name, value := range w.env {
		var err error
		if value == nil {
			err = os.Unsetenv(name)
		} else {
			err = os.Setenv(name, *value)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("restoring %s: %w", name, err))
		}
	}
	if w.tmp != "" {
		if err := os.RemoveAll(w.tmp); err != nil {
			errs = append(errs, fmt.Errorf("cleanup: %w", err))
		}
	}
	return errors.Join(errs...)
}

// Configuration.

func (w *configWorld) writeConfig(data []byte) error {
	if err := w.ensureDirs(); err != nil {
		return err
	}
	if err := os.WriteFile(w.dirs.ConfigFile(), data, 0o600); err != nil {
		return fmt.Errorf("writing the file: %w", err)
	}
	return nil
}

// approveConfig writes the file then has it approved, as the user would at
// the first start.
func approveConfig(ctx context.Context, doc *godog.DocString) error {
	data := []byte(doc.Content)
	if err := cfg.writeConfig(data); err != nil {
		return err
	}
	cfg.store = yamlconfig.New(cfg.dirs.ConfigFile())
	if _, err := cfg.store.Load(ctx); err != nil {
		return fmt.Errorf("load: %w", err)
	}
	if _, err := cfg.store.Approve(); err != nil {
		return fmt.Errorf("approval: %w", err)
	}
	cfg.approved = data
	return nil
}

func mentions(msg, text string) error {
	if msg == "" {
		return errors.New("no message")
	}
	if !strings.Contains(msg, text) {
		return fmt.Errorf("the message does not mention %q: %s", text, msg)
	}
	return nil
}

// safeMode checks the fallback configuration: nothing enabled, no allowed
// folder, no rule (everything is to be confirmed).
func safeMode(s ports.Settings) error {
	switch {
	case !s.SafeMode:
		return errors.New("not in safe mode")
	case len(s.Providers) > 0:
		return fmt.Errorf("%d provider(s) configured", len(s.Providers))
	case len(s.AllowedFolders) > 0:
		return fmt.Errorf("allowed folders: %v", s.AllowedFolders)
	case len(s.Permissions) > 0:
		return fmt.Errorf("rules applied: %v", s.Permissions)
	}
	for id, m := range s.Modules {
		if m.Enabled {
			return fmt.Errorf("module %s enabled", id)
		}
	}
	return nil
}

// tamper modifies in place everything a copy might share with the loaded
// configuration: slices, maps, raw configurations.
func tamper(s ports.Settings) error {
	if len(s.Permissions) == 0 || len(s.AllowedFolders) == 0 || len(s.Modules) == 0 {
		return errors.New("the scenario's configuration must declare rules, folders and modules")
	}
	s.Permissions[0].Level = ports.LevelAuto
	s.AllowedFolders[0] = filepath.Dir(s.AllowedFolders[0])
	for id, m := range s.Modules {
		for i := range m.Config {
			m.Config[i] = ' '
		}
		m.Enabled = !m.Enabled
		s.Modules[id] = m
	}
	s.Modules["intruder"] = ports.ModuleConfig{Enabled: true}
	s.Notifications.Sources["intruder"] = true
	return nil
}

func sameAsApproved(s ports.Settings) error {
	want, problems := yamlconfig.Parse(cfg.approved)
	if len(problems) > 0 {
		return fmt.Errorf("invalid approved file: %v", problems)
	}
	a, err := yamlconfig.Marshal(want)
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}
	b, err := yamlconfig.Marshal(s)
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}
	if !bytes.Equal(a, b) {
		return fmt.Errorf("configuration modified:\n%s", yamlconfig.Diff(string(a), string(b)))
	}
	return nil
}

// External changes.

func (w *configWorld) watch() error {
	if w.store == nil {
		return errors.New("no configuration loaded")
	}
	w.store.SetPollInterval(10 * time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	ch, err := w.store.Watch(ctx)
	if err != nil {
		cancel()
		return fmt.Errorf("watch: %w", err)
	}
	w.changes, w.stopWatch = ch, cancel
	return nil
}

func (w *configWorld) editExternally(old, replacement string) error {
	data, err := os.ReadFile(w.dirs.ConfigFile())
	if err != nil {
		return fmt.Errorf("reading the file: %w", err)
	}
	edited := strings.Replace(string(data), old, replacement, 1)
	if edited == string(data) {
		return fmt.Errorf("%q not in the file", old)
	}
	return w.writeConfig([]byte(edited))
}

func (w *configWorld) awaitChange() error {
	var change ports.ConfigChange
	if w.changes != nil {
		select {
		case c, ok := <-w.changes:
			if !ok {
				return errors.New("watch stopped")
			}
			change = c
		case <-time.After(changeTimeout):
			return errors.New("external change not detected")
		}
	} else {
		c, ok := w.store.Pending()
		if !ok {
			return errors.New("no pending change")
		}
		change = c
	}
	if !change.External {
		return errors.New("change not marked as external")
	}
	if change.Diff == "" {
		return errors.New("no difference to show")
	}
	w.change = &change
	return nil
}

// diffHas looks for a removed (-) or added (+) line in the differences.
func diffHas(diff string, op byte, text string) error {
	for _, line := range strings.Split(diff, "\n") {
		if len(line) > 1 && line[0] == op && strings.TrimSpace(line[1:]) == text {
			return nil
		}
	}
	return fmt.Errorf("line %c %q missing from the differences:\n%s", op, text, diff)
}

// Modules.

type fakeModule struct{ m module.Manifest }

func (f fakeModule) Manifest() module.Manifest { return f.m }

func (w *configWorld) moduleStatus(id string) (module.Status, error) {
	for _, st := range module.Resolve(w.modules, w.store.Current()) {
		if st.ID == id {
			return st, nil
		}
	}
	return module.Status{}, fmt.Errorf("module %q not declared in the scenario", id)
}

// Secrets.

// useKeyring creates the keychain and removes from the environment every
// secret of the machine (KLEIA_SECRET_…, ANTHROPIC_API_KEY…): the scenario
// only sees what it declares.
func (w *configWorld) useKeyring() error {
	w.secrets = keyring.New()
	names := map[string]bool{}
	for _, v := range keyring.Aliases {
		names[v] = true
	}
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "KLEIA_SECRET_") {
			names[name] = true
		}
	}
	for name := range names {
		if err := w.setenv(name, nil); err != nil {
			return err
		}
	}
	return nil
}

// setenv changes a variable (nil: removes it) and keeps its original value
// to restore it after the scenario.
func (w *configWorld) setenv(name string, value *string) error {
	if _, saved := w.env[name]; !saved {
		if old, ok := os.LookupEnv(name); ok {
			w.env[name] = &old
		} else {
			w.env[name] = nil
		}
	}
	var err error
	if value == nil {
		err = os.Unsetenv(name)
	} else {
		err = os.Setenv(name, *value)
	}
	if err != nil {
		return fmt.Errorf("variable %s: %w", name, err)
	}
	return nil
}

// Forbidden zones.

// layout prepares an allowed folder that contains the application's folders,
// populated, and an ordinary document.
func (w *configWorld) layout() error {
	if err := w.ensureDirs(); err != nil {
		return err
	}
	docs := filepath.Join(w.allowed, "docs")
	for _, d := range []string{w.dirs.Data, w.dirs.Journal, w.dirs.Models, docs} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return fmt.Errorf("creating %s: %w", d, err)
		}
	}
	for _, f := range []string{
		w.dirs.ConfigFile(), w.dirs.Database, w.dirs.Knowledge,
		filepath.Join(w.dirs.Models, "model.gguf"),
		filepath.Join(w.dirs.Journal, "actions.log"),
		filepath.Join(docs, "notes.txt"),
	} {
		if err := os.WriteFile(f, []byte("content"), 0o600); err != nil {
			return fmt.Errorf("creating %s: %w", f, err)
		}
	}
	g, err := fsguard.New([]string{w.allowed}, w.dirs.Protected())
	if err != nil {
		return fmt.Errorf("guard: %w", err)
	}
	w.guard = g
	return nil
}

func (w *configWorld) zone(name string) (string, error) {
	zones := map[string]string{
		"configuration": w.dirs.ConfigFile(),
		"database":      w.dirs.Database,
		"journal":       w.dirs.Journal,
		"document":      filepath.Join(w.allowed, "docs", "notes.txt"),
		// E16-2: the knowledge index and the downloaded models.
		"knowledge index": w.dirs.Knowledge,
		"models":          filepath.Join(w.dirs.Models, "model.gguf"),
	}
	p, ok := zones[name]
	if !ok {
		return "", fmt.Errorf("unknown zone %q", name)
	}
	return p, nil
}

// aim builds the path the files module asks for to reach a target: absolute,
// relative to the allowed folder (going through ".."), or through a symbolic
// link to its parent folder.
func (w *configWorld) aim(name, form string) error {
	target, err := w.zone(name)
	if err != nil {
		return err
	}
	w.target = target
	switch form {
	case "an absolute path":
		w.path = target
	case "a relative path":
		rel, err := filepath.Rel(w.allowed, target)
		if err != nil {
			return fmt.Errorf("relative path: %w", err)
		}
		// No filepath.Join: it would erase the "..".
		w.path = strings.Join([]string{"docs", "..", rel}, string(filepath.Separator))
	case "a symbolic link":
		links := filepath.Join(w.allowed, "docs", "shortcuts")
		if err := os.MkdirAll(links, 0o700); err != nil {
			return fmt.Errorf("links folder: %w", err)
		}
		link := filepath.Join(links, name)
		if err := os.Symlink(filepath.Dir(target), link); err != nil {
			// Windows without privilege: no symbolic link possible.
			return godog.ErrSkip
		}
		w.path = filepath.Join(link, filepath.Base(target))
	default:
		return fmt.Errorf("unknown form %q", form)
	}
	return nil
}

func accessName(a fsguard.Access) string {
	if a == fsguard.Write {
		return "write"
	}
	return "read"
}
