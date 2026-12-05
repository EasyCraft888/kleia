package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/modules/artifact"
	"github.com/easycraft/kleia/internal/modules/askuser"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/mailapp"
	"github.com/easycraft/kleia/internal/modules/email/mailapp/mailapptest"
	"github.com/easycraft/kleia/internal/modules/memory"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/modules/subagent"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

func switchedEmail(on bool) ports.Settings {
	return ports.Settings{Modules: map[string]ports.ModuleConfig{email.ID: {Enabled: on, Config: json.RawMessage(`{}`)}}}
}

// TestEmailToolsFollowTheSwitch: switching the email module off removes
// its tools at once, switching it on brings them back.
func TestEmailToolsFollowTheSwitch(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{})
	tools := registry.New()
	modules, err := builtinModules(env.Core, tools, func() ports.Settings { return ports.Settings{} }, emptyKeychain{}, nil, nil, nil, email.Deps{}, commandtest.NewHandler("knowledge.search"), calendar.Deps{}, contacts.Deps{}, cli.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	has := func() bool { return slices.Contains(tools.Names(), email.ToolList) }
	for _, on := range []bool{false, true, true, false, true} {
		if err := modules.Apply(switchedEmail(on)); err != nil || has() != on {
			t.Fatalf("switched %v: tools %v, err %v", on, tools.Names(), err)
		}
	}
}

func TestCatalogue(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{})
	modules, err := builtinModules(env.Core, registry.New(), func() ports.Settings { return ports.Settings{} }, emptyKeychain{}, nil, nil, nil, email.Deps{}, commandtest.NewHandler("knowledge.search"), calendar.Deps{}, contacts.Deps{}, cli.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	tester := email.NewAccountTester(email.Deps{})
	c := catalogue{Catalog: modules, testers: map[string]module.AccountTester{email.ID: tester}}
	if !slices.ContainsFunc(c.Manifests(), func(m module.Manifest) bool { return m.ID == email.ID }) {
		t.Errorf("manifests %+v", c.Manifests())
	}
	if c.Tester(email.ID) != tester || c.Tester("notes") != nil {
		t.Error("testers by module")
	}
}

func TestCheckIMAPSMTPRefusesAnInvalidAccount(t *testing.T) {
	for _, side := range []string{module.SideRead, module.SideSend} {
		if err := checkIMAPSMTP(context.Background(), side, email.Account{}, nil); err == nil {
			t.Errorf("%s: an empty account was checked", side)
		}
	}
}

// emptyKeychain holds no secret.
type emptyKeychain struct{}

func (emptyKeychain) Get(context.Context, ports.SecretRef) (string, error) {
	return "", ports.ErrSecretNotFound
}

func TestCheckGmail(t *testing.T) {
	cache := oauth.NewCache()
	signedOut := email.Account{Address: "a@gmail.test", OAuth: &email.OAuthAccount{
		ClientID: "c", RefreshToken: "module/email/accounts/a/refreshtoken",
	}}
	for _, side := range []string{module.SideRead, module.SideSend} {
		// No refresh token stored: refused before reaching Google.
		if err := checkGmail(context.Background(), side, signedOut, cache, oauth.ReadOnly(emptyKeychain{})); !errors.Is(err, email.ErrAuthFailed) {
			t.Errorf("%s: %v", side, err)
		}
		if err := checkGmail(context.Background(), side, email.Account{}, cache, oauth.ReadOnly(emptyKeychain{})); !errors.Is(err, email.ErrInvalidAccount) {
			t.Errorf("%s: not an OAuth account: %v", side, err)
		}
	}
	d := mailDeps(nil, nil, cache, func(string) error { return nil }, "")
	for _, kind := range []string{email.KindIMAPSMTP, email.KindGmail} {
		if d.Open[kind] == nil || d.OpenSender[kind] == nil || d.Check[kind] == nil {
			t.Errorf("%s is not wired", kind)
		}
	}
	if d.Connect[email.KindGmail] == nil {
		t.Error("no sign-in for gmail")
	}
	// Gmail is offered only by a build that carries Kleia's client (ADR 0042).
	if d.Available[email.KindGmail]() {
		t.Error("gmail offered without Kleia's Google client")
	}
	prev := googleClientID
	googleClientID = "kleia.apps.googleusercontent.com"
	t.Cleanup(func() { googleClientID = prev })
	if !mailDeps(nil, nil, cache, func(string) error { return nil }, "").Available[email.KindGmail]() {
		t.Error("gmail not offered with Kleia's Google client")
	}
	if _, err := d.Open[email.KindGmail](email.Account{}); err == nil {
		t.Error("a gmail mailbox without OAuth")
	}
	if _, err := d.OpenSender[email.KindGmail](email.Account{}); err == nil {
		t.Error("a gmail sender without OAuth")
	}
}

func TestCheckOutlook(t *testing.T) {
	cache := oauth.NewCache()
	signedOut := email.Account{Address: "a@contoso.test", OAuth: &email.OAuthAccount{
		ClientID: "c", Tenant: "common", RefreshToken: "module/email/accounts/a/refreshtoken",
	}}
	for _, side := range []string{module.SideRead, module.SideSend} {
		// No refresh token stored: refused before reaching Microsoft.
		if err := checkOutlook(context.Background(), side, signedOut, cache, oauth.ReadOnly(emptyKeychain{})); !errors.Is(err, email.ErrAuthFailed) {
			t.Errorf("%s: %v", side, err)
		}
		if err := checkOutlook(context.Background(), side, email.Account{}, cache, oauth.ReadOnly(emptyKeychain{})); !errors.Is(err, email.ErrInvalidAccount) {
			t.Errorf("%s: not an OAuth account: %v", side, err)
		}
	}
	d := mailDeps(nil, nil, cache, func(string) error { return nil }, "")
	if d.Open[email.KindOutlook] == nil || d.OpenSender[email.KindOutlook] == nil || d.Check[email.KindOutlook] == nil || d.Connect[email.KindOutlook] == nil {
		t.Error("outlook is not wired")
	}
	if _, err := d.Open[email.KindOutlook](email.Account{}); err == nil {
		t.Error("an outlook mailbox without OAuth")
	}
	if _, err := d.OpenSender[email.KindOutlook](email.Account{}); err == nil {
		t.Error("an outlook sender without OAuth")
	}
	if err := d.Check[email.KindOutlook](context.Background(), module.SideRead, email.Account{}, emptyKeychain{}); !errors.Is(err, email.ErrInvalidAccount) {
		t.Errorf("check without OAuth: %v", err)
	}
}

func TestMailAppsAreWiredOnTheBridgeAndTheDetection(t *testing.T) {
	d := mailDeps(nil, nil, oauth.NewCache(), func(string) error { return nil }, "")
	if d.Open[email.KindAppleMail] == nil || d.Available[email.KindAppleMail] == nil {
		t.Fatal("apple_mail is not wired")
	}
	b, err := mailapptest.FromDir("../../internal/modules/email/mailapp/testdata")
	if err != nil {
		t.Fatal(err)
	}
	if d.Open[email.KindOutlookClassic] == nil || d.Available[email.KindOutlookClassic] == nil || d.Connect[email.KindOutlookClassic] == nil {
		t.Fatal("outlook_classic is not wired")
	}
	installed := false
	withMailApps(&d, map[string]mailapp.Bridge{email.KindAppleMail: b, email.KindOutlookClassic: b},
		func() map[string]bool { return map[string]bool{email.KindAppleMail: installed} }, "")
	if email.KindAvailable(d)(email.KindOutlookClassic) {
		t.Error("classic Outlook is available where it is not detected")
	}
	pc := email.Account{Address: "alice@corp.test", App: &email.AppAccount{AccountID: "0000000038A1BB1005E5101AA1BB08002B2A56C2"}}
	if mb, err := d.Open[email.KindOutlookClassic](pc); err != nil || mb == nil {
		t.Errorf("open outlook_classic: %v", err)
	}
	if ids, err := d.Connect[email.KindOutlookClassic](context.Background(), "pc", email.Account{}, nil); err != nil || len(ids) != 1 {
		t.Errorf("connect outlook_classic %+v, %v", ids, err)
	}
	if runs := b.Runs(); len(runs) != 1 || runs[0].Script != mailapp.OutlookAccounts {
		t.Errorf("runs %+v", runs)
	}
	b, _ = mailapptest.FromDir("../../internal/modules/email/mailapp/testdata")
	withMailApps(&d, map[string]mailapp.Bridge{email.KindAppleMail: b, email.KindOutlookClassic: b},
		func() map[string]bool { return map[string]bool{email.KindAppleMail: installed} }, "")
	if email.KindAvailable(d)(email.KindAppleMail) {
		t.Error("available where it is not installed")
	}
	installed = true
	if !email.KindAvailable(d)(email.KindAppleMail) || len(b.Runs()) != 0 {
		t.Errorf("the detection ran %d scripts", len(b.Runs()))
	}
	acc := email.Account{Address: "alice@icloud.test", App: &email.AppAccount{AccountID: "5D1C2B7E-0F4A-4C9E-9B1D-3A8E6F2C4D10"}}
	for _, side := range []string{module.SideRead, module.SideSend} {
		if err := d.Check[email.KindAppleMail](context.Background(), side, acc, nil); err != nil {
			t.Errorf("%s: %v", side, err)
		}
		if err := d.Check[email.KindAppleMail](context.Background(), side, email.Account{}, nil); !errors.Is(err, email.ErrInvalidAccount) {
			t.Errorf("%s without an app account: %v", side, err)
		}
	}
	if _, err := d.Open[email.KindAppleMail](acc); err != nil {
		t.Error(err)
	}
	if _, err := d.OpenSender[email.KindAppleMail](acc); err != nil {
		t.Error(err)
	}
	if ids, err := d.Connect[email.KindAppleMail](context.Background(), "mac", email.Account{}, nil); err != nil || len(ids) != 2 {
		t.Errorf("connect %+v, %v", ids, err)
	}
	if (catalogue{available: map[string]func(string) bool{email.ID: email.KindAvailable(d)}}).KindAvailable(email.ID) == nil {
		t.Error("the catalogue tells no availability")
	}
}

// The senders of the mail apps stage the attachments in the outgoing
// folder they are given (ADR 0085).
func TestMailAppSendersStageInTheOutgoingFolder(t *testing.T) {
	d := mailDeps(nil, nil, oauth.NewCache(), func(string) error { return nil }, "")
	b, err := mailapptest.FromDir("../../internal/modules/email/mailapp/testdata")
	if err != nil {
		t.Fatal(err)
	}
	outgoing := filepath.Join(t.TempDir(), "outgoing")
	withMailApps(&d, map[string]mailapp.Bridge{email.KindAppleMail: b}, func() map[string]bool { return nil }, outgoing)
	acc := email.Account{Address: "alice@icloud.test", App: &email.AppAccount{AccountID: "5D1C2B7E-0F4A-4C9E-9B1D-3A8E6F2C4D10"}}
	s, err := d.OpenSender[email.KindAppleMail](acc)
	if err != nil {
		t.Fatal(err)
	}
	draft := email.Draft{
		From: email.Address{Email: "alice@icloud.test"}, To: []email.Address{{Email: "bob@example.test"}},
		Attachments: []email.OutgoingAttachment{{Name: "report.pdf", ContentType: "application/pdf", Content: []byte("%PDF")}},
	}
	if _, err := s.Send(context.Background(), draft); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(outgoing); err != nil || len(entries) != 1 {
		t.Errorf("outgoing holds %v, %v: want one send folder", entries, err)
	}
}

// The core tools are Automatic by default; a rule of the user wins.
func TestCorePolicyDefaults(t *testing.T) {
	p, err := corePolicy(nil, ports.ContaminationSettings{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{askuser.Name, command.PermissionRequestName, subagent.Name, subagent.WaitName, subagent.StopName, memory.SaveName, memory.SearchName} {
		if got := p.Level(tool).Level; got != ports.LevelAuto {
			t.Errorf("%s: level %s, want auto by default", tool, got)
		}
	}
	for _, tool := range []string{email.ToolList, email.ToolRead} {
		if got := p.Level(tool).Level; got != ports.LevelAuto {
			t.Errorf("%s: level %s, want auto by default", tool, got)
		}
	}
	if got := p.Level(email.ToolSend).Level; got != policy.DefaultLevel {
		t.Errorf("email.send: level %s, want the default", got)
	}
	if got := p.Level("websearch.search").Level; got != policy.DefaultLevel {
		t.Errorf("websearch.search: level %s, want the default", got)
	}
	p, err = corePolicy([]ports.PermissionRule{{Pattern: "memory.*", Level: ports.LevelConfirm}}, ports.ContaminationSettings{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Level(memory.SaveName).Level; got != ports.LevelConfirm {
		t.Errorf("memory.save with the user's rule memory.*: level %s, want confirm", got)
	}
}

// A page's request runs on the Command once the core wrapped it; before,
// it fails, and nothing is sent.
func TestPageFetchRunsOnceWrapped(t *testing.T) {
	fetch := &pageFetch{}
	if _, err := fetch.Execute(context.Background(), command.Invocation{}, json.RawMessage(`{"url":"https://example.org/"}`)); err == nil {
		t.Error("a request ran before the core wrapped artifact.fetch")
	}
	env := commandtest.NewEnv(t, command.Deps{}, artifact.FetchName, string(ports.LevelForbidden))
	wrapped, err := env.Core.Wrap(artifact.NewFetch(artifact.FetchDeps{}))
	if err != nil {
		t.Fatal(err)
	}
	fetch.command = wrapped
	result, err := fetch.Execute(context.Background(), command.Invocation{}, json.RawMessage(`{"url":"https://example.org/"}`))
	if err != nil || result.Status != command.StatusForbidden {
		t.Errorf("result %+v, %v", result, err)
	}
	p, err := corePolicy(nil, ports.ContaminationSettings{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Level(artifact.FetchName).Level; got != ports.LevelAuto {
		t.Errorf("artifact.fetch: level %s, want auto by default", got)
	}
}

// Only a save that changes what the indexer reads restarts its pass.
func TestKnowledgeInputsChangeOnlyWithTheirSettings(t *testing.T) {
	k := &knowledgeEngine{}
	base := ports.Settings{
		Providers: []ports.ProviderConfig{{ID: "ollama", BaseURL: "http://127.0.0.1:11434"}, {ID: "openai"}},
		Knowledge: ports.KnowledgeSettings{
			Scopes: []ports.KnowledgeScope{{ID: "default", Name: "Default", Sources: []ports.KnowledgeScopeSource{
				{Kind: ports.KnowledgeFile, Ref: "/Users/me/notes"},
			}}},
			DefaultScope: "default",
			Embedder:     ports.KnowledgeEmbedder{CapabilityChoice: ports.CapabilityChoice{Provider: "ollama", Model: "nomic"}, Dimensions: 768},
		},
	}
	k.remember(base.Clone())

	unrelated := base.Clone()
	unrelated.Permissions = []ports.PermissionRule{{Pattern: "files.*", Level: ports.LevelConfirm}}
	unrelated.Providers[1].BaseURL = "https://api.openai.example"
	if k.remember(unrelated) {
		t.Error("a permission or another provider changed: want no new pass")
	}

	renamed := unrelated.Clone()
	renamed.Knowledge.Scopes[0].Name = "Mine"
	renamed.Knowledge.Scopes = append(renamed.Knowledge.Scopes, ports.KnowledgeScope{ID: "empty", Name: "Empty"})
	if k.remember(renamed) {
		t.Error("a scope renamed, an empty scope added: the same files, want no new pass")
	}

	excluded := renamed.Clone()
	excluded.Knowledge.Scopes[0].Sources[0].Exclude = []ports.KnowledgeRule{{Dimension: ports.RulePath, Value: "/Users/me/notes/private"}}
	if !k.remember(excluded) {
		t.Error("a folder excluded: want a new pass")
	}

	source := excluded.Clone()
	source.Knowledge.Scopes[0].Sources = nil
	if !k.remember(source) {
		t.Error("a source removed: want a new pass")
	}

	address := source.Clone()
	address.Providers[0].BaseURL = "http://127.0.0.1:11435"
	if !k.remember(address) {
		t.Error("the embedder's provider moved: want a new pass")
	}
	if k.remember(address.Clone()) {
		t.Error("the same settings saved again: want no new pass")
	}

	// A new key keeps its reference: the settings saved after it are equal.
	keyed := address.Clone()
	keyed.Providers[0].APIKey = "provider/ollama"
	k.remember(keyed)
	k.written("provider/openai")
	if k.remember(keyed.Clone()) {
		t.Error("another provider's key written: want no new pass")
	}
	k.written("provider/ollama")
	if !k.remember(keyed.Clone()) {
		t.Error("the embedder's provider got a new key: want a new pass")
	}

	empty := keyed.Clone()
	empty.Knowledge.Scopes[0].Sources = []ports.KnowledgeScopeSource{}
	k.remember(empty)
	if k.remember(keyed.Clone()) {
		t.Error("no source, nil or empty: want no new pass")
	}

	// The Kleia toolkit (E38-14): its URL is the embedder's address.
	toolkit := keyed.Clone()
	toolkit.Knowledge.Embedder = ports.KnowledgeEmbedder{CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit}, Dimensions: 768}
	k.remember(toolkit)
	moved := toolkit.Clone()
	moved.Toolkit.URL = "http://127.0.0.1:9876"
	if !k.remember(moved) {
		t.Error("the toolkit chosen as the embedder moved: want a new pass")
	}
	if k.remember(moved.Clone()) {
		t.Error("the same toolkit saved again: want no new pass")
	}
	local := moved.Clone()
	local.Knowledge.Embedder = ports.KnowledgeEmbedder{}
	k.remember(local)
	local.Toolkit.URL = "http://127.0.0.1:8765"
	if k.remember(local) {
		t.Error("the toolkit moved while the local embedder is chosen: want no new pass")
	}
}

// TestNoToolExposesIncognito: the model can neither read nor change
// incognito (ADR 0036), whatever the modules enabled.
func TestNoToolExposesIncognito(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{})
	tools := registry.New()
	modules, err := builtinModules(env.Core, tools, func() ports.Settings { return ports.Settings{} }, emptyKeychain{}, nil, nil, nil, email.Deps{}, commandtest.NewHandler("knowledge.search"), calendar.Deps{}, contacts.Deps{}, cli.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	if err := modules.Apply(switchedEmail(true)); err != nil {
		t.Fatal(err)
	}
	for _, name := range tools.Names() {
		if strings.Contains(strings.ToLower(name), "incognito") {
			t.Errorf("tool %q exposes incognito", name)
		}
	}
	for _, spec := range tools.Tools(context.Background(), "") {
		if strings.Contains(strings.ToLower(spec.Name+spec.Description), "incognito") {
			t.Errorf("tool %q mentions incognito", spec.Name)
		}
	}
}
