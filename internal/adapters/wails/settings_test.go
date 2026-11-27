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

type memSecrets map[ports.SecretRef]string

func (m memSecrets) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if v, ok := m[ref]; ok {
		return v, nil
	}
	return "", errors.New("not found")
}

func (m memSecrets) Set(_ context.Context, ref ports.SecretRef, v string) error {
	m[ref] = v
	return nil
}

func (m memSecrets) Delete(_ context.Context, ref ports.SecretRef) error {
	delete(m, ref)
	return nil
}

func newSettings(t *testing.T) (*wails.SettingsService, *yamlconfig.Store, memSecrets, *[]ports.Settings) {
	return newSettingsWith(t, nil)
}

func newSettingsWith(t *testing.T, modules wails.ModuleCatalog) (*wails.SettingsService, *yamlconfig.Store, memSecrets, *[]ports.Settings) {
	t.Helper()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	secrets := memSecrets{}
	var applied []ports.Settings
	return wails.NewSettingsService(store, secrets, func(s ports.Settings) { applied = append(applied, s) }, modules), store, secrets, &applied
}

func code(err error) errcode.Code {
	if c, ok := errcode.As(err); ok {
		return c.Code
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
	for in, want := range cases {
		if got := wails.Mask(in); got != want {
			t.Errorf("Mask(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProvidersAndKeys(t *testing.T) {
	ctx := context.Background()
	svc, store, secrets, _ := newSettings(t)
	v := svc.Get(ctx)
	openaiProvider := v.Providers[1]
	lmstudio := v.Providers[3]
	ollama := v.Providers[4]
	if len(v.Providers) != 5 || v.Providers[0].Configured || openaiProvider.ID != "openai" || openaiProvider.BaseURL != "https://api.openai.com/v1" || !openaiProvider.KeyRequired || openaiProvider.Local || !lmstudio.Local || lmstudio.KeyRequired || ollama.ID != "ollama" || ollama.BaseURL != "http://localhost:11434/v1" || !ollama.Local || ollama.KeyRequired {
		t.Fatalf("providers %+v", v.Providers)
	}
	if err := svc.SaveProviderKey(ctx, "anthropic", "sk-ant-api03-abcdefgh7f3a"); err != nil {
		t.Fatal(err)
	}
	if secrets["provider/anthropic"] != "sk-ant-api03-abcdefgh7f3a" {
		t.Errorf("secret %v", secrets)
	}
	if p := store.Current().Providers; len(p) != 1 || p[0].APIKey != "provider/anthropic" {
		t.Errorf("config %+v", p)
	}
	v = svc.Get(ctx)
	if !v.Providers[0].Configured || v.Providers[0].KeyMasked != "sk-ant-••••7f3a" {
		t.Errorf("view %+v", v.Providers[0])
	}
	if err := svc.SaveProviderModels("lmstudio", []string{"qwen3-32b", " ", "qwen3-32b"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveDefaultModel("lmstudio/qwen3-32b"); err != nil {
		t.Fatal(err)
	}
	if code(svc.SaveProviderKey(ctx, "mystery", "x")) != errcode.SettingsUnknownProvider {
		t.Error("unknown provider accepted")
	}
	cur := store.Current()
	if cur.DefaultModel != "lmstudio/qwen3-32b" || len(cur.Providers) != 2 || len(cur.Providers[1].Models) != 1 {
		t.Errorf("settings %+v", cur)
	}
}

func TestSaveProviderURL(t *testing.T) {
	svc, store, _, _ := newSettings(t)
	if err := svc.SaveProviderURL("ollama", "http://192.168.1.8:11434/v1/"); err != nil {
		t.Fatal(err)
	}
	p := store.Current().Providers
	if len(p) != 1 || p[0].ID != "ollama" || p[0].BaseURL != "http://192.168.1.8:11434/v1" || !p[0].Local {
		t.Fatalf("config %+v", p)
	}
	if code(svc.SaveProviderURL("ollama", "nas:11434")) != errcode.SettingsInvalidURL {
		t.Error("invalid address accepted")
	}
	if store.Current().Providers[0].BaseURL != "http://192.168.1.8:11434/v1" {
		t.Error("invalid address was saved")
	}
	if code(svc.SaveProviderURL("ollama", "")) != errcode.SettingsInvalidURL {
		t.Error("empty address accepted for an OpenAI-compatible provider")
	}
	if code(svc.SaveProviderURL("mystery", "http://localhost:1")) != errcode.SettingsUnknownProvider {
		t.Error("unknown provider accepted")
	}
}

func TestOpenAIKeyEnablesTheProvider(t *testing.T) {
	ctx := context.Background()
	svc, store, secrets, _ := newSettings(t)
	if err := svc.SaveProviderKey(ctx, "openai", "sk-proj-abcdefghij7f3a"); err != nil {
		t.Fatal(err)
	}
	if secrets["provider/openai"] != "sk-proj-abcdefghij7f3a" {
		t.Errorf("secret %v", secrets)
	}
	p := store.Current().Providers
	if len(p) != 1 || p[0].ID != "openai" || p[0].Kind != "openai" || p[0].BaseURL != "https://api.openai.com/v1" || p[0].APIKey != "provider/openai" {
		t.Errorf("config %+v", p)
	}
	if got := svc.Get(ctx).Providers[0]; !got.Configured || got.KeyMasked != "sk-proj-••••7f3a" {
		t.Errorf("view %+v", got)
	}
}

func TestPermissionsAreValidatedAndApplied(t *testing.T) {
	svc, store, _, applied := newSettings(t)
	if err := svc.SavePermissions([]wails.PermissionView{{Pattern: "tasks.*", Level: "auto"}, {Pattern: "files.delete", Level: "confirm"}}); err != nil {
		t.Fatal(err)
	}
	if len(*applied) != 1 || len((*applied)[0].Permissions) != 2 || len(store.Current().Permissions) != 2 {
		t.Errorf("applied %+v", *applied)
	}
	if code(svc.SavePermissions([]wails.PermissionView{{Pattern: "x*y", Level: "auto"}})) != errcode.SettingsInvalidPattern {
		t.Error("invalid pattern accepted")
	}
	if len(store.Current().Permissions) != 2 {
		t.Error("invalid rules saved")
	}
}

func TestFoldersNotificationsBudget(t *testing.T) {
	svc, store, _, _ := newSettings(t)
	if err := svc.SaveFolders([]string{"~/Documents", "~/Documents", "~/Desktop"}); err != nil {
		t.Fatal(err)
	}
	if code(svc.SaveFolders([]string{" "})) != errcode.SettingsInvalidFolder {
		t.Error("empty folder accepted")
	}
	if err := svc.SaveNotifications(wails.NotificationsView{Native: false, Sources: map[string]bool{"budget": true}}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveBudget(wails.BudgetView{MonthlyLimit: 20, Currency: "EUR"}); err != nil {
		t.Fatal(err)
	}
	if code(svc.SaveBudget(wails.BudgetView{MonthlyLimit: -1})) != errcode.SettingsInvalidBudget {
		t.Error("negative budget accepted")
	}
	cur := store.Current()
	if len(cur.AllowedFolders) != 2 || cur.Notifications.Native || !cur.Notifications.Sources["budget"] || cur.Budget.MonthlyLimit != 20 {
		t.Errorf("%+v", cur)
	}
	v := svc.Get(context.Background())
	if v.Budget.MonthlyLimit != 20 || len(v.AllowedFolders) != 2 {
		t.Errorf("view %+v", v)
	}
	if err := svc.SaveBudget(wails.BudgetView{}); err != nil || store.Current().Budget != nil {
		t.Errorf("budget not removed: %v", err)
	}
}

// The number of sub-agents at once: 3 until the user chooses, 1 to 8,
// anything else refused with its maximum and nothing saved.
func TestSaveSubAgents(t *testing.T) {
	svc, store, _, _ := newSettings(t)
	if v := svc.Get(context.Background()).SubAgents; v.MaxParallel != ports.DefaultSubAgentsParallel {
		t.Fatalf("default view %+v", v)
	}
	if err := svc.SaveSubAgents(wails.SubAgentsView{MaxParallel: 5}); err != nil {
		t.Fatal(err)
	}
	if store.Current().SubAgents.MaxParallel != 5 || svc.Get(context.Background()).SubAgents.MaxParallel != 5 {
		t.Fatalf("saved %+v", store.Current().SubAgents)
	}
	for _, n := range []int{0, 9, -1} {
		err := svc.SaveSubAgents(wails.SubAgentsView{MaxParallel: n})
		if c := wails.Classify(err); c == nil || c.Code != errcode.SettingsInvalidSubAgents || c.Params["max"] != "8" {
			t.Errorf("%d: %v", n, err)
		}
	}
	if store.Current().SubAgents.MaxParallel != 5 {
		t.Fatalf("a refused number changed the setting: %+v", store.Current().SubAgents)
	}
}

func TestSaveContamination(t *testing.T) {
	svc, store, _, applied := newSettings(t)
	view := svc.Get(context.Background()).Contamination
	if len(view.Sources) != len(ports.TaintSources()) || !view.SessionApproval || len(view.Exceptions) != 0 {
		t.Fatalf("default view %+v", view)
	}
	for src, on := range view.Sources {
		if !on {
			t.Errorf("source %s off by default", src)
		}
	}
	view.Sources["web_search"] = false
	view.Exceptions = []string{" notion.* ", "notion.*"}
	view.SessionApproval = false
	if err := svc.SaveContamination(view); err != nil {
		t.Fatal(err)
	}
	cur := store.Current().Contamination
	if !slices.Equal(cur.Ignored, []ports.TaintSource{ports.SourceWebSearch}) ||
		!slices.Equal(cur.Exceptions, []string{"notion.*"}) || !cur.StrictSession {
		t.Errorf("saved %+v", cur)
	}
	if len(*applied) != 1 {
		t.Errorf("applied %d", len(*applied))
	}
	got := svc.Get(context.Background()).Contamination
	if got.Sources["web_search"] || !got.Sources["mcp"] || got.SessionApproval {
		t.Errorf("view after save %+v", got)
	}
}

func TestSaveContaminationInvalidException(t *testing.T) {
	svc, store, _, applied := newSettings(t)
	err := svc.SaveContamination(wails.ContaminationView{Exceptions: []string{"Not A Pattern"}, SessionApproval: true})
	if err == nil || !strings.Contains(err.Error(), "settings.invalid_pattern") {
		t.Fatalf("err = %v", err)
	}
	if len(*applied) != 0 || len(store.Current().Contamination.Exceptions) != 0 {
		t.Error("an invalid exception must save nothing")
	}
}

func TestSaveIncognito(t *testing.T) {
	svc, store, _, applied := newSettings(t)
	if got := svc.Get(context.Background()).Incognito; got != (wails.IncognitoView{AuditLog: true, History: true, Logs: true}) {
		t.Fatalf("default switches %+v", got)
	}
	before := store.Current()
	if err := svc.SaveIncognito(wails.IncognitoView{AuditLog: true, History: false, Logs: true}); err != nil {
		t.Fatal(err)
	}
	cur := store.Current()
	if cur.Incognito != (ports.IncognitoSettings{AuditLog: true, History: false, Logs: true}) {
		t.Errorf("saved %+v", cur.Incognito)
	}
	if cur.DefaultModel != before.DefaultModel || cur.Notifications.Native != before.Notifications.Native {
		t.Errorf("another section changed: %+v", cur)
	}
	if len(*applied) != 1 || svc.Get(context.Background()).Incognito.History {
		t.Errorf("applied %d, view %+v", len(*applied), svc.Get(context.Background()).Incognito)
	}
}

func TestExplainCommandsSwitch(t *testing.T) {
	svc, store, _, _ := newSettings(t)
	if !svc.Get(context.Background()).ExplainCommands {
		t.Fatal("off by default")
	}
	if err := svc.SaveExplainCommands(false); err != nil {
		t.Fatal(err)
	}
	if store.Current().ExplainsCommands() || svc.Get(context.Background()).ExplainCommands {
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
	svc, store, _, _ := newSettings(t)
	rule := wails.PermissionView{Pattern: "files.*", Level: "auto", Constraints: &wails.ConstraintsView{Folders: []string{"~/Projects"}, Outside: "forbidden"}}
	if err := svc.SavePermissions([]wails.PermissionView{rule}); err != nil {
		t.Fatal(err)
	}
	c := store.Current().Permissions[0].Constraints
	if c == nil || c.Folders[0] != filepath.Join(home, "Projects") || c.Outside != ports.LevelForbidden {
		t.Fatalf("saved %+v", c)
	}
	if got := svc.Get(context.Background()).Permissions[0].Constraints; got == nil || got.Folders[0] != filepath.Join(home, "Projects") || got.Outside != "forbidden" {
		t.Fatalf("view %+v", got)
	}
	// Set to Forbidden, the rule loses its constraints instead of being
	// refused.
	rule.Level = "forbidden"
	if err := svc.SavePermissions([]wails.PermissionView{rule}); err != nil {
		t.Fatalf("a constrained rule set to forbidden: %v", err)
	}
	if got := store.Current().Permissions[0]; got.Level != ports.LevelForbidden || got.Constraints != nil {
		t.Fatalf("saved %+v", got)
	}
	bad := wails.PermissionView{Pattern: "files.*", Level: "auto", Constraints: &wails.ConstraintsView{Folders: []string{"rel"}}}
	err = svc.SavePermissions([]wails.PermissionView{bad})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInvalidConstraint || coded.Params["pattern"] != "files.*" || coded.Params["kind"] != "folders" {
		t.Fatalf("invalid constraints: %v", err)
	}
}

func TestSettingsPickFolder(t *testing.T) {
	svc, _, _, _ := newSettings(t)
	if got, err := svc.PickFolder(); got != "" || err != nil {
		t.Fatalf("no picker: %q, %v", got, err)
	}
	wails.WithFolderPicker(svc, func() (string, error) { return "/picked", nil })
	if got, err := svc.PickFolder(); got != "/picked" || err != nil {
		t.Fatalf("picked %q, %v", got, err)
	}
	wails.WithFolderPicker(svc, func() (string, error) { return "", errors.New("dialog") })
	if _, err := svc.PickFolder(); err == nil {
		t.Fatal("picker failure: no error")
	}
}

// TestPermissionsKinds: a rule shows the kinds the registered tools of its
// pattern declare, and a kind none of them declares is refused at save.
func TestPermissionsKinds(t *testing.T) {
	svc, _, _, _ := newSettings(t)
	wails.WithTargetKinds(svc, func() map[string][]string {
		return map[string][]string{"files.create": {"folders"}, "email.send": {"accounts", "recipients"}, "email.list": {"accounts"}, "notes.read": {}}
	})
	rules := []wails.PermissionView{
		{Pattern: "files.*", Level: "auto"}, {Pattern: "email.*", Level: "confirm"},
		{Pattern: "notes.*", Level: "auto"}, {Pattern: "*", Level: "confirm"},
	}
	if err := svc.SavePermissions(rules); err != nil {
		t.Fatal(err)
	}
	got := svc.Get(context.Background()).Permissions
	want := []struct {
		kinds   []string
		partial bool
	}{{[]string{"folders"}, false}, {[]string{"accounts", "recipients"}, true}, {nil, false}, {[]string{"folders", "accounts", "recipients"}, true}}
	for i, w := range want {
		if !slices.Equal(got[i].Kinds, w.kinds) || got[i].PartialKinds != w.partial {
			t.Errorf("%s: %v %v", got[i].Pattern, got[i].Kinds, got[i].PartialKinds)
		}
	}
	rules[0].Constraints = &wails.ConstraintsView{Accounts: []string{"work"}}
	err := svc.SavePermissions(rules)
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsInvalidConstraint || c.Params["pattern"] != "files.*" || c.Params["kind"] != "accounts" {
		t.Fatalf("kind: %v", err)
	}
}

// The dedicated grants of contaminated conversations (ADR 0079): listed
// apart from the rules with the tools they may name, saved and applied.
func TestSaveContaminatedGrants(t *testing.T) {
	svc, store, _, applied := newSettings(t)
	if v := svc.Get(context.Background()); len(v.ContaminatedGrants) != 0 || v.Tools == nil || len(v.Tools) != 0 {
		t.Fatalf("default view %+v %+v", v.ContaminatedGrants, v.Tools)
	}
	svc = wails.WithTools(svc, func() []string { return []string{"email.send", "files.write"} })
	if err := svc.SaveContaminatedGrants([]wails.GrantView{{Tool: "email.send", Recipients: []string{"@work.test"}}}); err != nil {
		t.Fatal(err)
	}
	cur := store.Current().ContaminatedGrants
	if len(cur) != 1 || cur[0].Tool != "email.send" || cur[0].Constraints == nil || cur[0].Constraints.Recipients[0] != "@work.test" || len(*applied) != 1 {
		t.Fatalf("saved %+v, applied %d", cur, len(*applied))
	}
	v := svc.Get(context.Background())
	if len(v.ContaminatedGrants) != 1 || v.ContaminatedGrants[0].Recipients[0] != "@work.test" || !slices.Equal(v.Tools, []string{"email.send", "files.write"}) {
		t.Fatalf("view %+v %+v", v.ContaminatedGrants, v.Tools)
	}
	err := svc.SaveContaminatedGrants([]wails.GrantView{{Tool: "email.send"}, {Tool: "email.send"}})
	if err == nil || !strings.Contains(err.Error(), "settings.invalid_grant") || len(*applied) != 1 {
		t.Fatalf("twice: %v", err)
	}
}

// pendingStore is a configuration with an external change awaiting
// approval.
type pendingStore struct {
	s       ports.Settings
	pending bool
}

func (p *pendingStore) Current() ports.Settings { return p.s.Clone() }
func (p *pendingStore) Save(s ports.Settings) error {
	p.s = s.Clone()
	return nil
}
func (p *pendingStore) Pending() (ports.ConfigChange, bool) { return ports.ConfigChange{}, p.pending }

// A grant saved from a dialog to the user's defaults (ADR 0079): applied at
// once, serialised with the other saves so none is lost, refused while an
// external change waits for approval.
func TestSaveDefaultGrant(t *testing.T) {
	store := &pendingStore{}
	var mu sync.Mutex
	var last ports.Settings
	svc := wails.NewSettingsService(store, memSecrets{}, func(s ports.Settings) { mu.Lock(); last = s; mu.Unlock() }, nil)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := wails.SaveDefaultGrant(svc, ports.Grant{Tool: fmt.Sprintf("notes.t%d", i)}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := len(store.s.ContaminatedGrants); n != 20 || len(last.ContaminatedGrants) != 20 {
		t.Fatalf("%d grants saved, %d applied", n, len(last.ContaminatedGrants))
	}
	store.pending = true
	err := wails.SaveDefaultGrant(svc, ports.Grant{Tool: "files.write"})
	if code(err) != errcode.SettingsChangePending || len(store.s.ContaminatedGrants) != 20 {
		t.Fatalf("pending: %v", err)
	}
	store.pending = false
	if err := wails.SaveDefaultGrant(svc, ports.Grant{Tool: "files.*"}); code(err) != errcode.SettingsInvalidGrant {
		t.Fatalf("a pattern: %v", err)
	}
}

// A tool a dedicated grant may not name is refused when added; one already
// held is kept so the others can be revoked.
func TestSaveContaminatedGrantsRefusesUngrantableTools(t *testing.T) {
	svc, store, _, _ := newSettings(t)
	svc = wails.WithTools(svc, func() []string { return []string{"files.write"} })
	err := svc.SaveContaminatedGrants([]wails.GrantView{{Tool: "mail.send"}})
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsInvalidGrant || c.Params["tool"] != "mail.send" {
		t.Fatalf("%v", err)
	}
	s := store.Current()
	s.ContaminatedGrants = []ports.Grant{{Tool: "mail.send"}, {Tool: "files.write"}}
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveContaminatedGrants([]wails.GrantView{{Tool: "mail.send"}}); err != nil {
		t.Fatalf("revoking files.write: %v", err)
	}
}
