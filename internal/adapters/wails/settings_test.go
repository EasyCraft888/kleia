package wails_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

type memorySecrets map[ports.SecretRef]string

func (fake memorySecrets) Get(_ context.Context, reference ports.SecretRef) (string, error) {
	if value, ok := fake[reference]; ok {
		return value, nil
	}
	return "", errors.New("not found")
}

func (fake memorySecrets) Set(_ context.Context, reference ports.SecretRef, value string) error {
	fake[reference] = value
	return nil
}

func (fake memorySecrets) Delete(_ context.Context, reference ports.SecretRef) error {
	delete(fake, reference)
	return nil
}

func newSettings(t *testing.T) (*wails.SettingsService, *yamlconfig.Store, memorySecrets, *[]ports.Settings) {
	return newSettingsWith(t, nil)
}

func newSettingsWith(t *testing.T, modules wails.ModuleCatalog) (*wails.SettingsService, *yamlconfig.Store, memorySecrets, *[]ports.Settings) {
	t.Helper()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	secrets := memorySecrets{}
	var applied []ports.Settings
	return wails.NewSettingsService(store, secrets, func(settings ports.Settings) { applied = append(applied, settings) }, modules), store, secrets, &applied
}

func code(err error) errcode.Code {
	if coded, ok := errcode.As(err); ok {
		return coded.Code
	}
	return ""
}

func TestMask(t *testing.T) {
	cases := map[string]string{
		"sk-ant-api03-abcdefgh7f3a": "sk-ant-••••7f3a",
		"sk-or-v1-0123456789abcd":   "sk-or-v1-••••abcd",
		"short":                     "••••",
		"abcdefghijklmnop":          "••••mnop",
	}
	for input, want := range cases {
		if got := wails.Mask(input); got != want {
			t.Errorf("Mask(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestProvidersAndKeys(t *testing.T) {
	ctx := context.Background()
	service, store, secrets, _ := newSettings(t)
	view := service.Get(ctx)
	openaiProvider := view.Providers[1]
	lmstudio := view.Providers[3]
	ollama := view.Providers[4]
	if len(view.Providers) != 5 || view.Providers[0].Configured || openaiProvider.ID != "openai" || openaiProvider.BaseURL != "https://api.openai.com/v1" || !openaiProvider.KeyRequired || openaiProvider.Local || !lmstudio.Local || lmstudio.KeyRequired || ollama.ID != "ollama" || ollama.BaseURL != "http://localhost:11434/v1" || !ollama.Local || ollama.KeyRequired {
		t.Fatalf("providers %+v", view.Providers)
	}
	if _, err := service.SaveProviderKey(ctx, "anthropic", "sk-ant-api03-abcdefgh7f3a"); err != nil {
		t.Fatal(err)
	}
	if secrets["provider/anthropic"] != "sk-ant-api03-abcdefgh7f3a" {
		t.Errorf("secret %v", secrets)
	}
	if provider := store.Current().Providers; len(provider) != 1 || provider[0].APIKey != "provider/anthropic" {
		t.Errorf("config %+v", provider)
	}
	view = service.Get(ctx)
	if !view.Providers[0].Configured || view.Providers[0].KeyMasked != "sk-ant-••••7f3a" {
		t.Errorf("view %+v", view.Providers[0])
	}
	if err := service.SaveProviderModels("lmstudio", []string{"qwen3-32b", " ", "qwen3-32b"}); err != nil {
		t.Fatal(err)
	}
	if err := service.SaveDefaultModel("lmstudio/qwen3-32b"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SaveProviderKey(ctx, "mystery", "x"); code(err) != errcode.SettingsUnknownProvider {
		t.Error("unknown provider accepted")
	}
	current := store.Current()
	if current.DefaultModel != "lmstudio/qwen3-32b" || len(current.Providers) != 2 || len(current.Providers[1].Models) != 1 {
		t.Errorf("settings %+v", current)
	}
}

func TestSaveProviderURL(t *testing.T) {
	service, store, _, _ := newSettings(t)
	if err := service.SaveProviderURL("ollama", "http://192.168.1.8:11434/v1/"); err != nil {
		t.Fatal(err)
	}
	provider := store.Current().Providers
	if len(provider) != 1 || provider[0].ID != "ollama" || provider[0].BaseURL != "http://192.168.1.8:11434/v1" || !provider[0].Local {
		t.Fatalf("config %+v", provider)
	}
	if code(service.SaveProviderURL("ollama", "nas:11434")) != errcode.SettingsInvalidURL {
		t.Error("invalid address accepted")
	}
	if store.Current().Providers[0].BaseURL != "http://192.168.1.8:11434/v1" {
		t.Error("invalid address was saved")
	}
	if code(service.SaveProviderURL("ollama", "")) != errcode.SettingsInvalidURL {
		t.Error("empty address accepted for an OpenAI-compatible provider")
	}
	if code(service.SaveProviderURL("mystery", "http://localhost:1")) != errcode.SettingsUnknownProvider {
		t.Error("unknown provider accepted")
	}
}

func TestOpenAIKeyEnablesTheProvider(t *testing.T) {
	ctx := context.Background()
	service, store, secrets, _ := newSettings(t)
	if _, err := service.SaveProviderKey(ctx, "openai", "sk-proj-abcdefghij7f3a"); err != nil {
		t.Fatal(err)
	}
	if secrets["provider/openai"] != "sk-proj-abcdefghij7f3a" {
		t.Errorf("secret %v", secrets)
	}
	provider := store.Current().Providers
	if len(provider) != 1 || provider[0].ID != "openai" || provider[0].Kind != "openai" || provider[0].BaseURL != "https://api.openai.com/v1" || provider[0].APIKey != "provider/openai" {
		t.Errorf("config %+v", provider)
	}
	if got := service.Get(ctx).Providers[0]; !got.Configured || got.KeyMasked != "sk-proj-••••7f3a" {
		t.Errorf("view %+v", got)
	}
}

func TestPermissionsAreValidatedAndApplied(t *testing.T) {
	service, store, _, applied := newSettings(t)
	if err := service.SavePermissions([]wails.PermissionView{{Pattern: "tasks.*", Level: "auto"}, {Pattern: "files.delete", Level: "confirm"}}); err != nil {
		t.Fatal(err)
	}
	if len(*applied) != 1 || len((*applied)[0].Permissions) != 2 || len(store.Current().Permissions) != 2 {
		t.Errorf("applied %+v", *applied)
	}
	if code(service.SavePermissions([]wails.PermissionView{{Pattern: "x*y", Level: "auto"}})) != errcode.SettingsInvalidPattern {
		t.Error("invalid pattern accepted")
	}
	if len(store.Current().Permissions) != 2 {
		t.Error("invalid rules saved")
	}
}

func TestFoldersNotificationsBudget(t *testing.T) {
	service, store, _, _ := newSettings(t)
	if err := service.SaveFolders([]string{"~/Documents", "~/Documents", "~/Desktop"}); err != nil {
		t.Fatal(err)
	}
	if code(service.SaveFolders([]string{" "})) != errcode.SettingsInvalidFolder {
		t.Error("empty folder accepted")
	}
	if err := service.SaveNotifications(wails.NotificationsView{Native: false, Sources: map[string]bool{"budget": true}}); err != nil {
		t.Fatal(err)
	}
	if err := service.SaveBudget(wails.BudgetView{MonthlyLimit: 20, Currency: "EUR"}); err != nil {
		t.Fatal(err)
	}
	if code(service.SaveBudget(wails.BudgetView{MonthlyLimit: -1})) != errcode.SettingsInvalidBudget {
		t.Error("negative budget accepted")
	}
	current := store.Current()
	if len(current.AllowedFolders) != 2 || current.Notifications.Native || !current.Notifications.Sources["budget"] || current.Budget.MonthlyLimit != 20 {
		t.Errorf("%+v", current)
	}
	view := service.Get(context.Background())
	if view.Budget.MonthlyLimit != 20 || len(view.AllowedFolders) != 2 {
		t.Errorf("view %+v", view)
	}
	if err := service.SaveBudget(wails.BudgetView{}); err != nil || store.Current().Budget != nil {
		t.Errorf("budget not removed: %v", err)
	}
}

// The number of sub-agents at once: 3 until the user chooses, 1 to 8,
// anything else refused with its maximum and nothing saved.
func TestSaveSubAgents(t *testing.T) {
	service, store, _, _ := newSettings(t)
	if view := service.Get(context.Background()).SubAgents; view.MaxParallel != ports.DefaultSubAgentsParallel {
		t.Fatalf("default view %+v", view)
	}
	if err := service.SaveSubAgents(wails.SubAgentsView{MaxParallel: 5}); err != nil {
		t.Fatal(err)
	}
	if store.Current().SubAgents.MaxParallel != 5 || service.Get(context.Background()).SubAgents.MaxParallel != 5 {
		t.Fatalf("saved %+v", store.Current().SubAgents)
	}
	for _, maxParallel := range []int{0, 9, -1} {
		err := service.SaveSubAgents(wails.SubAgentsView{MaxParallel: maxParallel})
		if coded := wails.Classify(err); coded == nil || coded.Code != errcode.SettingsInvalidSubAgents || coded.Params["max"] != "8" {
			t.Errorf("%d: %v", maxParallel, err)
		}
	}
	if store.Current().SubAgents.MaxParallel != 5 {
		t.Fatalf("a refused number changed the setting: %+v", store.Current().SubAgents)
	}
}

func TestSaveContamination(t *testing.T) {
	service, store, _, applied := newSettings(t)
	view := service.Get(context.Background()).Contamination
	if len(view.Sources) != len(ports.TaintSources()) || !view.SessionApproval || len(view.Exceptions) != 0 {
		t.Fatalf("default view %+v", view)
	}
	for source, on := range view.Sources {
		if !on {
			t.Errorf("source %s off by default", source)
		}
	}
	view.Sources["web_search"] = false
	view.Exceptions = []string{" notion.* ", "notion.*"}
	view.SessionApproval = false
	if err := service.SaveContamination(view); err != nil {
		t.Fatal(err)
	}
	current := store.Current().Contamination
	if !slices.Equal(current.Ignored, []ports.TaintSource{ports.SourceWebSearch}) ||
		!slices.Equal(current.Exceptions, []string{"notion.*"}) || !current.StrictSession {
		t.Errorf("saved %+v", current)
	}
	if len(*applied) != 1 {
		t.Errorf("applied %d", len(*applied))
	}
	got := service.Get(context.Background()).Contamination
	if got.Sources["web_search"] || !got.Sources["mcp"] || got.SessionApproval {
		t.Errorf("view after save %+v", got)
	}
}

func TestSaveContaminationInvalidException(t *testing.T) {
	service, store, _, applied := newSettings(t)
	err := service.SaveContamination(wails.ContaminationView{Exceptions: []string{"Not A Pattern"}, SessionApproval: true})
	if err == nil || !strings.Contains(err.Error(), "settings.invalid_pattern") {
		t.Fatalf("err = %v", err)
	}
	if len(*applied) != 0 || len(store.Current().Contamination.Exceptions) != 0 {
		t.Error("an invalid exception must save nothing")
	}
}

func TestSaveIncognito(t *testing.T) {
	service, store, _, applied := newSettings(t)
	if got := service.Get(context.Background()).Incognito; got != (wails.IncognitoView{AuditLog: true, History: true, Logs: true}) {
		t.Fatalf("default switches %+v", got)
	}
	before := store.Current()
	if err := service.SaveIncognito(wails.IncognitoView{AuditLog: true, History: false, Logs: true}); err != nil {
		t.Fatal(err)
	}
	current := store.Current()
	if current.Incognito != (ports.IncognitoSettings{AuditLog: true, History: false, Logs: true}) {
		t.Errorf("saved %+v", current.Incognito)
	}
	if current.DefaultModel != before.DefaultModel || current.Notifications.Native != before.Notifications.Native {
		t.Errorf("another section changed: %+v", current)
	}
	if len(*applied) != 1 || service.Get(context.Background()).Incognito.History {
		t.Errorf("applied %d, view %+v", len(*applied), service.Get(context.Background()).Incognito)
	}
}

func TestExplainCommandsSwitch(t *testing.T) {
	service, store, _, _ := newSettings(t)
	if !service.Get(context.Background()).ExplainCommands {
		t.Fatal("off by default")
	}
	if err := service.SaveExplainCommands(false); err != nil {
		t.Fatal(err)
	}
	if store.Current().ExplainsCommands() || service.Get(context.Background()).ExplainCommands {
		t.Fatal("still on")
	}
}

// TestPermissionsKeepTheirConstraints: a rule's constraints are saved, "~"
// expanded, shown back, and invalid ones refused with their code (ADR 0079).
func TestPermissionsKeepTheirConstraints(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home folder:", err)
	}
	service, store, _, _ := newSettings(t)
	rule := wails.PermissionView{Pattern: "files.*", Level: "auto", Constraints: &wails.ConstraintsView{Folders: []string{"~/Projects"}, Outside: "forbidden"}}
	if err := service.SavePermissions([]wails.PermissionView{rule}); err != nil {
		t.Fatal(err)
	}
	constraints := store.Current().Permissions[0].Constraints
	if constraints == nil || constraints.Folders[0] != filepath.Join(home, "Projects") || constraints.Outside != ports.LevelForbidden {
		t.Fatalf("saved %+v", constraints)
	}
	if got := service.Get(context.Background()).Permissions[0].Constraints; got == nil || got.Folders[0] != filepath.Join(home, "Projects") || got.Outside != "forbidden" {
		t.Fatalf("view %+v", got)
	}
	// Set to Forbidden, the rule loses its constraints instead of being
	// refused.
	rule.Level = "forbidden"
	if err := service.SavePermissions([]wails.PermissionView{rule}); err != nil {
		t.Fatalf("a constrained rule set to forbidden: %v", err)
	}
	if got := store.Current().Permissions[0]; got.Level != ports.LevelForbidden || got.Constraints != nil {
		t.Fatalf("saved %+v", got)
	}
	bad := wails.PermissionView{Pattern: "files.*", Level: "auto", Constraints: &wails.ConstraintsView{Folders: []string{"rel"}}}
	err = service.SavePermissions([]wails.PermissionView{bad})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInvalidConstraint || coded.Params["pattern"] != "files.*" || coded.Params["kind"] != "folders" {
		t.Fatalf("invalid constraints: %v", err)
	}
}

func TestSettingsPickFolder(t *testing.T) {
	service, _, _, _ := newSettings(t)
	if got, err := service.PickFolder(); got != "" || err != nil {
		t.Fatalf("no picker: %q, %v", got, err)
	}
	wails.WithFolderPicker(service, func() (string, error) { return "/picked", nil })
	if got, err := service.PickFolder(); got != "/picked" || err != nil {
		t.Fatalf("picked %q, %v", got, err)
	}
	wails.WithFolderPicker(service, func() (string, error) { return "", errors.New("dialog") })
	if _, err := service.PickFolder(); err == nil {
		t.Fatal("picker failure: no error")
	}
}

// TestPermissionsKinds: a rule shows the kinds the registered tools of its
// pattern declare, and a kind none of them declares is refused at save.
func TestPermissionsKinds(t *testing.T) {
	service, _, _, _ := newSettings(t)
	wails.WithTargetKinds(service, func() map[string][]string {
		return map[string][]string{"files.create": {"folders"}, "email.send": {"accounts", "recipients"}, "email.list": {"accounts"}, "notes.read": {}}
	})
	rules := []wails.PermissionView{
		{Pattern: "files.*", Level: "auto"}, {Pattern: "email.*", Level: "confirm"},
		{Pattern: "notes.*", Level: "auto"}, {Pattern: "*", Level: "confirm"},
	}
	if err := service.SavePermissions(rules); err != nil {
		t.Fatal(err)
	}
	got := service.Get(context.Background()).Permissions
	want := []struct {
		kinds   []string
		partial bool
	}{{[]string{"folders"}, false}, {[]string{"accounts", "recipients"}, true}, {nil, false}, {[]string{"folders", "accounts", "recipients"}, true}}
	for i, expected := range want {
		if !slices.Equal(got[i].Kinds, expected.kinds) || got[i].PartialKinds != expected.partial {
			t.Errorf("%s: %v %v", got[i].Pattern, got[i].Kinds, got[i].PartialKinds)
		}
	}
	rules[0].Constraints = &wails.ConstraintsView{Accounts: []string{"work"}}
	err := service.SavePermissions(rules)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInvalidConstraint || coded.Params["pattern"] != "files.*" || coded.Params["kind"] != "accounts" {
		t.Fatalf("kind: %v", err)
	}
}

// The dedicated grants of contaminated conversations (ADR 0079): listed
// apart from the rules with the tools they may name, saved and applied.
func TestSaveContaminatedGrants(t *testing.T) {
	service, store, _, applied := newSettings(t)
	if view := service.Get(context.Background()); len(view.ContaminatedGrants) != 0 || view.Tools == nil || len(view.Tools) != 0 {
		t.Fatalf("default view %+v %+v", view.ContaminatedGrants, view.Tools)
	}
	service = wails.WithTools(service, func() []string { return []string{"email.send", "files.write"} })
	if err := service.SaveContaminatedGrants([]wails.GrantView{{Tool: "email.send", Recipients: []string{"@work.test"}}}); err != nil {
		t.Fatal(err)
	}
	grants := store.Current().ContaminatedGrants
	if len(grants) != 1 || grants[0].Tool != "email.send" || grants[0].Constraints == nil || grants[0].Constraints.Recipients[0] != "@work.test" || len(*applied) != 1 {
		t.Fatalf("saved %+v, applied %d", grants, len(*applied))
	}
	view := service.Get(context.Background())
	if len(view.ContaminatedGrants) != 1 || view.ContaminatedGrants[0].Recipients[0] != "@work.test" || !slices.Equal(view.Tools, []string{"email.send", "files.write"}) {
		t.Fatalf("view %+v %+v", view.ContaminatedGrants, view.Tools)
	}
	err := service.SaveContaminatedGrants([]wails.GrantView{{Tool: "email.send"}, {Tool: "email.send"}})
	if err == nil || !strings.Contains(err.Error(), "settings.invalid_grant") || len(*applied) != 1 {
		t.Fatalf("twice: %v", err)
	}
}

// pendingStore is a configuration with an external change awaiting
// approval.
type pendingStore struct {
	settings ports.Settings
	pending  bool
}

func (fake *pendingStore) Current() ports.Settings { return fake.settings.Clone() }
func (fake *pendingStore) Save(settings ports.Settings) error {
	fake.settings = settings.Clone()
	return nil
}
func (fake *pendingStore) Pending() (ports.ConfigChange, bool) {
	return ports.ConfigChange{}, fake.pending
}

// A grant saved from a dialog to the user's defaults (ADR 0079): applied at
// once, serialised with the other saves so none is lost, refused while an
// external change waits for approval.
func TestSaveDefaultGrant(t *testing.T) {
	store := &pendingStore{}
	var mu sync.Mutex
	var last ports.Settings
	service := wails.NewSettingsService(store, memorySecrets{}, func(settings ports.Settings) { mu.Lock(); last = settings; mu.Unlock() }, nil)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := wails.SaveDefaultGrant(service, ports.Grant{Tool: fmt.Sprintf("notes.t%d", i)}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if count := len(store.settings.ContaminatedGrants); count != 20 || len(last.ContaminatedGrants) != 20 {
		t.Fatalf("%d grants saved, %d applied", count, len(last.ContaminatedGrants))
	}
	store.pending = true
	err := wails.SaveDefaultGrant(service, ports.Grant{Tool: "files.write"})
	if code(err) != errcode.SettingsChangePending || len(store.settings.ContaminatedGrants) != 20 {
		t.Fatalf("pending: %v", err)
	}
	store.pending = false
	if err := wails.SaveDefaultGrant(service, ports.Grant{Tool: "files.*"}); code(err) != errcode.SettingsInvalidGrant {
		t.Fatalf("a pattern: %v", err)
	}
}

// Settings changed from outside the settings window (the viewer's "don't
// ask again", F7-12) are read, changed and saved under the lock of every
// save, so a change concurrent with another save is never lost; applied
// at once, and refused while an external change waits for approval.
func TestUpdateSettings(t *testing.T) {
	store := &pendingStore{}
	var mu sync.Mutex
	var last ports.Settings
	service := wails.NewSettingsService(store, memorySecrets{}, func(settings ports.Settings) { mu.Lock(); last = settings; mu.Unlock() }, nil)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			err := wails.UpdateSettings(service, func(settings *ports.Settings) error {
				settings.Permissions = append(settings.Permissions, ports.PermissionRule{Pattern: fmt.Sprintf("notes.t%d", i), Level: ports.LevelAuto})
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if err := wails.SaveDefaultGrant(service, ports.Grant{Tool: fmt.Sprintf("notes.t%d", i)}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if rules, grants := len(store.settings.Permissions), len(store.settings.ContaminatedGrants); rules != 20 || grants != 20 || len(last.Permissions) != 20 {
		t.Fatalf("%d rules and %d grants saved, %d rules applied", rules, grants, len(last.Permissions))
	}
	failed := errors.New("refused")
	if err := wails.UpdateSettings(service, func(settings *ports.Settings) error { settings.Permissions = nil; return failed }); !errors.Is(err, failed) || len(store.settings.Permissions) != 20 {
		t.Fatalf("a refused change: %v", err)
	}
	store.pending = true
	err := wails.UpdateSettings(service, func(settings *ports.Settings) error { settings.Permissions = nil; return nil })
	if code(err) != errcode.SettingsChangePending || len(store.settings.Permissions) != 20 {
		t.Fatalf("pending: %v", err)
	}
}

// A tool a dedicated grant may not name is refused when added; one already
// held is kept so the others can be revoked.
func TestSaveContaminatedGrantsRefusesUngrantableTools(t *testing.T) {
	service, store, _, _ := newSettings(t)
	service = wails.WithTools(service, func() []string { return []string{"files.write"} })
	err := service.SaveContaminatedGrants([]wails.GrantView{{Tool: "mail.send"}})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInvalidGrant || coded.Params["tool"] != "mail.send" {
		t.Fatalf("%v", err)
	}
	settings := store.Current()
	settings.ContaminatedGrants = []ports.Grant{{Tool: "mail.send"}, {Tool: "files.write"}}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	if err := service.SaveContaminatedGrants([]wails.GrantView{{Tool: "mail.send"}}); err != nil {
		t.Fatalf("revoking files.write: %v", err)
	}
}

func TestArtifactsFolderSetting(t *testing.T) {
	service, store, _, _ := newSettings(t)
	folder := filepath.Join(t.TempDir(), "Made by Kleia")
	if err := service.SaveArtifactsFolder(" " + folder + " "); err != nil {
		t.Fatal(err)
	}
	if store.Current().ArtifactsFolder != folder || service.Get(context.Background()).ArtifactsFolder != folder {
		t.Errorf("saved %q", store.Current().ArtifactsFolder)
	}
	for _, invalid := range []string{"", "  ", "relative/folder"} {
		if code(service.SaveArtifactsFolder(invalid)) != errcode.SettingsInvalidFolder {
			t.Errorf("%q accepted", invalid)
		}
	}
	if store.Current().ArtifactsFolder != folder {
		t.Error("an invalid folder was saved")
	}
}

// The default presentation template (F7-10): a .pptx or .potx inside the
// allowed folders, "" clears it; a refused path leaves the setting as it
// was. A template a removed folder leaves outside is kept, shown with
// settings.template_outside_folders.
func TestPresentationTemplateSetting(t *testing.T) {
	service, store, _, _ := newSettings(t)
	root := t.TempDir()
	projects := filepath.Join(root, "Projects")
	if err := service.SaveFolders([]string{projects}); err != nil {
		t.Fatal(err)
	}
	template := filepath.Join(projects, "brand.potx")
	if err := service.SavePresentationTemplate(" " + template + " "); err != nil {
		t.Fatal(err)
	}
	view := service.Get(context.Background())
	if store.Current().PresentationTemplate != template || view.PresentationTemplate != template || view.PresentationTemplateError != nil {
		t.Errorf("saved %q, shown %+v", store.Current().PresentationTemplate, view)
	}
	refusals := map[string]errcode.Code{
		filepath.Join(projects, "notes.txt"):       errcode.SettingsTemplateNotPresentation,
		filepath.Join(root, "Downloads", "x.pptx"): errcode.SettingsTemplateOutsideFolders,
	}
	for path, want := range refusals {
		err := service.SavePresentationTemplate(path)
		if coded, ok := errcode.As(err); !ok || coded.Code != want || coded.Params["path"] != path {
			t.Errorf("%q: %v, want %s", path, err, want)
		}
	}
	if store.Current().PresentationTemplate != template {
		t.Errorf("a refused template was saved: %q", store.Current().PresentationTemplate)
	}

	if err := service.SaveFolders([]string{filepath.Join(root, "Other")}); err != nil {
		t.Fatal(err)
	}
	view = service.Get(context.Background())
	if view.PresentationTemplate != template || view.PresentationTemplateError == nil ||
		view.PresentationTemplateError.Code != errcode.SettingsTemplateOutsideFolders || view.PresentationTemplateError.Params["path"] != template {
		t.Errorf("outside after a folder was removed: %+v", view)
	}

	if err := service.SavePresentationTemplate(""); err != nil || store.Current().PresentationTemplate != "" {
		t.Errorf("cleared: %q %v", store.Current().PresentationTemplate, err)
	}
}

// The file dialog of the template keeps to presentations (F7-10); without a
// dialog, nothing is picked.
func TestPresentationTemplatePicker(t *testing.T) {
	if wails.PresentationTemplateFilter.Pattern != "*.pptx;*.potx" {
		t.Errorf("filter %q", wails.PresentationTemplateFilter.Pattern)
	}
	service, _, _, _ := newSettings(t)
	if path, err := service.PickPresentationTemplate(); path != "" || err != nil {
		t.Errorf("no dialog: %q %v", path, err)
	}
	wails.WithTemplatePicker(service, func() (string, error) { return "/Users/ada/brand.potx", nil })
	if path, err := service.PickPresentationTemplate(); path != "/Users/ada/brand.potx" || err != nil {
		t.Errorf("picked: %q %v", path, err)
	}
	wails.WithTemplatePicker(service, func() (string, error) { return "", errors.New("dialog failed") })
	if _, err := service.PickPresentationTemplate(); code(err) != errcode.Internal {
		t.Errorf("a failed dialog: %v", err)
	}
}
