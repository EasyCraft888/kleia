package wails_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/mcpcatalog"
	"github.com/easycraft/kleia/internal/adapters/mcpclient"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

type fakeMCPManager struct {
	status    []mcpclient.Status
	applied   [][]ports.MCPServerConfig
	signIn    error
	signOut   error
	signedIn  []string
	cancelled []string
	signedOut []string
}

func (f *fakeMCPManager) SignIn(_ context.Context, id string) error {
	f.signedIn = append(f.signedIn, id)
	return f.signIn
}

func (f *fakeMCPManager) CancelSignIn(id string) { f.cancelled = append(f.cancelled, id) }

func (f *fakeMCPManager) SignOut(_ context.Context, id string) error {
	f.signedOut = append(f.signedOut, id)
	return f.signOut
}

func (f *fakeMCPManager) Servers() []mcpclient.Status { return f.status }

func (f *fakeMCPManager) Apply(s []ports.MCPServerConfig) { f.applied = append(f.applied, s) }

func newMCP(t *testing.T) (*wails.MCPService, *yamlconfig.Store, memSecrets, *fakeMCPManager) {
	t.Helper()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	secrets, manager := memSecrets{}, &fakeMCPManager{}
	return wails.NewMCPService(store, secrets, manager), store, secrets, manager
}

func TestMCPAddKeepsSecretsInTheKeychain(t *testing.T) {
	svc, store, secrets, manager := newMCP(t)
	ctx := context.Background()
	err := svc.Add(ctx, wails.MCPServerDraft{
		ID: "github", Name: "GitHub", Transport: ports.MCPStdio, Command: "github-mcp", Args: []string{"serve"}, Enabled: true,
		Env: []wails.MCPVariableView{{Name: "GITHUB_TOKEN", Value: "ghp_secret", Secret: true}, {Name: "LOG", Value: "debug"}, {}},
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "ghp_secret") {
		t.Errorf("the secret is in the file:\n%s", data)
	}
	if secrets["mcp/github/env/github_token"] != "ghp_secret" {
		t.Errorf("keychain %v", secrets)
	}
	if len(manager.applied) != 1 || len(manager.applied[0]) != 1 {
		t.Errorf("applied %v", manager.applied)
	}
	manager.status = []mcpclient.Status{{
		Config: store.Current().MCPServers[0], State: mcpclient.StateFailed, Error: errcode.New(errcode.MCPCrashed, "id", "github"),
		Tools: []mcpclient.Tool{{Server: "x", Name: "github.x", Error: errcode.New(errcode.MCPInvalidSchema, "tool", "x")}, {Server: "y", Name: "github.y"}},
	}}
	list := svc.List(ctx)
	if len(list) != 1 {
		t.Fatalf("list %+v", list)
	}
	v := list[0]
	if v.State != "failed" || v.Error.Code != errcode.MCPCrashed || v.Remote || len(v.Tools) != 2 || v.Tools[0].Error.Code != errcode.MCPInvalidSchema || v.Tools[1].Error != nil {
		t.Errorf("view %+v", v)
	}
	if v.Env[0].Value != "" || !v.Env[0].Stored || v.Env[1].Value != "debug" {
		t.Errorf("env %+v", v.Env)
	}

	if err := svc.SetEnabled("github", false); err != nil || store.Current().MCPServers[0].Enabled {
		t.Errorf("disable: %v", err)
	}
	if err := svc.Remove(ctx, "github"); err != nil {
		t.Fatal(err)
	}
	if len(store.Current().MCPServers) != 0 || len(secrets) != 0 {
		t.Errorf("after removal: %v, %v", store.Current().MCPServers, secrets)
	}
}

func TestMCPRefusals(t *testing.T) {
	svc, _, _, _ := newMCP(t)
	ctx := context.Background()
	remote := wails.MCPServerDraft{ID: "linear", Transport: ports.MCPHTTP, URL: "https://mcp.linear.app/mcp", Enabled: true}
	if err := svc.Add(ctx, remote); err != nil {
		t.Fatal(err)
	}
	if list := svc.List(ctx); !list[0].Remote || list[0].State != "disabled" {
		t.Errorf("a server without status is shown disabled, remote: %+v", list[0])
	}
	cases := map[string]struct {
		draft wails.MCPServerDraft
		code  errcode.Code
		field string
	}{
		"bad id":         {wails.MCPServerDraft{ID: "Git Hub", Transport: ports.MCPStdio, Command: "x"}, errcode.MCPInvalidServer, "id"},
		"no command":     {wails.MCPServerDraft{ID: "a", Transport: ports.MCPStdio}, errcode.MCPInvalidServer, "command"},
		"bad url":        {wails.MCPServerDraft{ID: "a", Transport: ports.MCPHTTP, URL: "ftp://x"}, errcode.MCPInvalidServer, "url"},
		"no transport":   {wails.MCPServerDraft{ID: "a"}, errcode.MCPInvalidServer, "transport"},
		"duplicate":      {remote, errcode.MCPDuplicateServer, ""},
		"missing secret": {wails.MCPServerDraft{ID: "a", Transport: ports.MCPHTTP, URL: "https://x", Headers: []wails.MCPVariableView{{Name: "Authorization", Secret: true}}}, errcode.MCPMissingSecret, ""},
		"missing env":    {wails.MCPServerDraft{ID: "a", Transport: ports.MCPStdio, Command: "x", Env: []wails.MCPVariableView{{Name: "T", Secret: true}}}, errcode.MCPMissingSecret, ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := svc.Add(ctx, c.draft)
			coded, ok := errcode.As(err)
			if !ok || coded.Code != c.code || (c.field != "" && coded.Params["field"] != c.field) {
				t.Errorf("error %v, want %s %s", err, c.code, c.field)
			}
		})
	}
	if code(svc.SetEnabled("nope", true)) != errcode.MCPUnknownServer || code(svc.Remove(ctx, "nope")) != errcode.MCPUnknownServer {
		t.Error("an unknown server is refused")
	}
}

func TestMCPWithoutKeychain(t *testing.T) {
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	svc := wails.NewMCPService(store, nil, &fakeMCPManager{})
	err := svc.Add(context.Background(), wails.MCPServerDraft{
		ID: "a", Transport: ports.MCPHTTP, URL: "https://x", Headers: []wails.MCPVariableView{{Name: "Authorization", Value: "t", Secret: true}},
	})
	if code(err) != errcode.SettingsKeychainUnavailable {
		t.Errorf("error %v", err)
	}
}

func noRuntime(string) (string, error) { return "", os.ErrNotExist }

func TestMCPPresets(t *testing.T) {
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	secrets := memSecrets{}
	svc := wails.NewMCPService(store, secrets, &fakeMCPManager{}, wails.WithLookPath(func(name string) (string, error) {
		if name == "npx" {
			return "/usr/local/bin/npx", nil
		}
		return noRuntime(name)
	}))
	ctx := context.Background()
	if err := svc.AddPreset(ctx, "github_token", map[string]string{"Authorization": " ghp_1 "}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddPreset(ctx, "linear", nil); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddPreset(ctx, "asana", map[string]string{"clientId": " app-1 ", "clientSecret": "shh"}); err != nil {
		t.Fatal(err)
	}
	if secrets["mcp/github_token/header/authorization"] != "Bearer ghp_1" || secrets["mcp/asana/oauth/clientsecret"] != "shh" {
		t.Errorf("keychain %v", secrets)
	}
	servers := store.Current().MCPServers
	if servers[1].ID != "linear" || !servers[1].OAuth() || servers[1].OAuthClientID != "" ||
		servers[2].OAuthClientID != "app-1" || !servers[2].OAuth() {
		t.Errorf("oauth servers %+v", servers[1:])
	}
	got := map[string]wails.MCPPresetView{}
	for _, p := range svc.Presets() {
		got[p.ID] = p
	}
	if gh := got["github_token"]; !gh.Added || got["notion"].Added || !gh.Remote || gh.RuntimeMissing || gh.OAuth {
		t.Errorf("github_token %+v, notion %+v", gh, got["notion"])
	}
	if _, ok := got["github"]; ok {
		t.Error("a build without Kleia's GitHub app offers github")
	}
	if code(svc.AddPreset(ctx, "github", nil)) != errcode.MCPUnknownPreset {
		t.Error("a build without Kleia's GitHub app adds github")
	}
	withApp := wails.NewMCPService(store, secrets, &fakeMCPManager{},
		wails.WithKleiaClients(mcpclient.KleiaClients{mcpcatalog.GitHubURL: {ID: "kleia-gh"}}))
	for _, p := range withApp.Presets() {
		if p.ID == "github" && (!p.OAuth || p.NeedsClient || len(p.Inputs) != 0) {
			t.Errorf("github %+v", p)
		}
	}
	if got["notion_local"].RuntimeMissing || !got["time"].RuntimeMissing || got["time"].Runtime != "uvx" {
		t.Errorf("runtimes: notion %+v, time %+v", got["notion_local"], got["time"])
	}
	if n := got["notion"]; !n.OAuth || n.NeedsClient || len(n.Inputs) != 0 || n.Draft.Auth != ports.MCPAuthOAuth {
		t.Errorf("notion %+v", n)
	}
	if a := got["asana"]; !a.OAuth || !a.NeedsClient || a.Redirect != "http://127.0.0.1:53134" || len(a.Inputs) != 2 {
		t.Errorf("asana %+v", a)
	}
	notion := got["notion_local"]
	if len(notion.Inputs) != 1 || notion.Inputs[0] != (wails.MCPPresetInputView{Kind: "env", Name: "NOTION_TOKEN", Secret: true}) {
		t.Errorf("inputs %+v", notion.Inputs)
	}
	if notion.Draft.Command != "npx" || len(notion.Draft.Env) != 1 || notion.Draft.Env[0].Value != "" || !notion.Draft.Enabled {
		t.Errorf("draft %+v", notion.Draft)
	}
	if code(svc.AddPreset(ctx, "notion_local", nil)) != errcode.MCPMissingSecret {
		t.Error("a preset without its token is refused")
	}
	if code(svc.AddPreset(ctx, "github_token", map[string]string{"Authorization": "x"})) != errcode.MCPDuplicateServer {
		t.Error("a preset added twice is refused")
	}
	if code(svc.AddPreset(ctx, "nope", nil)) != errcode.MCPUnknownPreset {
		t.Error("an unknown preset is refused")
	}
	if err := svc.AddPreset(ctx, "playwright", nil); err != nil {
		t.Errorf("a preset without input: %v", err)
	}
}

func TestMCPOAuthServer(t *testing.T) {
	svc, store, secrets, manager := newMCP(t)
	ctx := context.Background()
	oauth := wails.MCPServerDraft{
		ID: "slack", Transport: ports.MCPHTTP, URL: "https://mcp.slack.com/mcp", Auth: ports.MCPAuthOAuth,
		OAuthClientID: " 123.456 ", OAuthClientSecret: "shh", Enabled: true,
	}
	if err := svc.Add(ctx, oauth); err != nil {
		t.Fatal(err)
	}
	cfg := store.Current().MCPServers[0]
	if cfg.Auth != ports.MCPAuthOAuth || cfg.OAuthClientID != "123.456" {
		t.Errorf("config %+v", cfg)
	}
	if secrets["mcp/slack/oauth/clientsecret"] != "shh" {
		t.Errorf("client secret not in the keychain: %v", secrets)
	}
	views := svc.List(ctx)
	if views[0].SignedIn || !views[0].OAuthClientSecretStored || views[0].OAuthClientSecret != "" {
		t.Errorf("view %+v", views[0])
	}
	secrets["mcp/slack/oauth/token"] = `{"access_token":"a"}`
	secrets["mcp/slack/oauth/client"] = `{}`
	if !svc.List(ctx)[0].SignedIn {
		t.Error("a stored session is signed in")
	}

	if err := svc.SignIn(ctx, "slack"); err != nil || len(manager.signedIn) != 1 {
		t.Errorf("sign in: %v %v", err, manager.signedIn)
	}
	manager.signIn = errcode.New(errcode.MCPSignInDenied, "id", "slack")
	if c := code(svc.SignIn(ctx, "slack")); c != errcode.MCPSignInDenied {
		t.Errorf("got %s, want %s", c, errcode.MCPSignInDenied)
	}
	if c := code(svc.SignIn(ctx, "nope")); c != errcode.MCPUnknownServer {
		t.Errorf("got %s, want %s", c, errcode.MCPUnknownServer)
	}
	if svc.OAuthRedirect() != "http://127.0.0.1:53134" {
		t.Errorf("redirect %s", svc.OAuthRedirect())
	}
	svc.CancelSignIn("slack")
	if len(manager.cancelled) != 1 {
		t.Error("cancel not passed on")
	}
	if err := svc.SignOut(ctx, "slack"); err != nil || len(manager.signedOut) != 1 {
		t.Errorf("sign out: %v", err)
	}
	manager.signOut = errors.New("locked")
	if c := code(svc.SignOut(ctx, "slack")); c != errcode.SettingsKeychainUnavailable {
		t.Errorf("got %s, want %s", c, errcode.SettingsKeychainUnavailable)
	}
	if c := code(svc.SignOut(ctx, "nope")); c != errcode.MCPUnknownServer {
		t.Errorf("got %s, want %s", c, errcode.MCPUnknownServer)
	}

	if err := svc.Remove(ctx, "slack"); err != nil {
		t.Fatal(err)
	}
	for ref := range secrets {
		if strings.HasPrefix(string(ref), "mcp/slack/") {
			t.Errorf("%s left in the keychain", ref)
		}
	}

	stray := oauth
	stray.ID, stray.Auth = "stray", ""
	if c := code(svc.Add(ctx, stray)); c != errcode.MCPInvalidServer {
		t.Errorf("got %s, want %s", c, errcode.MCPInvalidServer)
	}
}
