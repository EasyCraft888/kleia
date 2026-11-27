package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/ports"
)

func TestContactsCandidatesAreTheGmailAndOutlookAccounts(t *testing.T) {
	s := ports.Settings{Modules: map[string]ports.ModuleConfig{email.ID: {Accounts: map[string]ports.AccountConfig{
		"perso": {Kind: email.KindGmail, Config: json.RawMessage(`{"address":"a@gmail.test"}`)},
		"work":  {Kind: email.KindOutlook, Config: json.RawMessage(`{"address":"a@contoso.test","clientId":"app","tenant":"contoso.test"}`)},
	}}}}
	got := contactsCandidates(s, true)
	if len(got) != 2 || got[0] != (contacts.Identity{MailAccount: "perso", Kind: contacts.KindGoogle, Address: "a@gmail.test"}) ||
		got[1] != (contacts.Identity{MailAccount: "work", Kind: contacts.KindMicrosoft, Address: "a@contoso.test", ClientID: "app", Tenant: "contoso.test"}) {
		t.Errorf("candidates %+v", got)
	}
	if got := contactsCandidates(s, false); len(got) != 1 || got[0].Kind != contacts.KindMicrosoft {
		t.Errorf("without Kleia's Google client: %+v", got)
	}
}

func TestContactsDepsOpenEveryKind(t *testing.T) {
	d := contactsDeps(func() ports.Settings { return ports.Settings{} }, readOnlyKeychain{}, oauth.NewCache(), func(string) error { return nil })
	acc := contacts.Account{ID: "work", Kind: contacts.KindMicrosoft, OAuth: &contacts.OAuthAccount{ClientID: "app", RefreshToken: "module/contacts/accounts/work/refreshtoken"}}
	if _, err := d.Open[contacts.KindMicrosoft](acc); err != nil {
		t.Errorf("microsoft: %v", err)
	}
	if _, err := d.OpenEditor[contacts.KindMicrosoft](acc); err != nil {
		t.Errorf("microsoft editor: %v", err)
	}
	for kind, open := range d.Open {
		if !contacts.OAuthKind(kind) {
			continue
		}
		if _, err := open(contacts.Account{Kind: kind}); !errors.Is(err, contacts.ErrInvalidAccount) {
			t.Errorf("%s without OAuth: %v", kind, err)
		}
	}
	for kind, open := range d.OpenEditor {
		if _, err := open(contacts.Account{Kind: kind}); !errors.Is(err, contacts.ErrInvalidAccount) {
			t.Errorf("%s editor without OAuth: %v", kind, err)
		}
	}
	google := contacts.Account{ID: "perso", Kind: contacts.KindGoogle, OAuth: &contacts.OAuthAccount{RefreshToken: "module/contacts/accounts/perso/refreshtoken"}}
	if _, err := d.Open[contacts.KindGoogle](google); googleClientID == "" && !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Errorf("google without Kleia's client: %v", err)
	}
	if _, err := d.OpenEditor[contacts.KindGoogle](google); googleClientID == "" && !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Errorf("google editor without Kleia's client: %v", err)
	}
	if d.Connect[contacts.KindGoogle] == nil || d.Connect[contacts.KindMicrosoft] == nil || d.Connected() != nil {
		t.Error("deps")
	}
	if p := microsoftContactsProvider(""); len(p.Scopes) != 3 || p.Scopes[2] != "Contacts.ReadWrite" {
		t.Errorf("microsoft scopes %v", p.Scopes)
	}
	if p := googleContactsProvider(); len(p.Scopes) != 2 || p.Scopes[0] != "https://www.googleapis.com/auth/contacts" {
		t.Errorf("google scopes %v", p.Scopes)
	}
}

func TestWithCardDAVAndVCFAddsTheKindsAUserAdds(t *testing.T) {
	dir := t.TempDir()
	settings := func() ports.Settings { return ports.Settings{AllowedFolders: []string{dir}} }
	d := withCardDAVAndVCF(contactsDeps(settings, readOnlyKeychain{}, oauth.NewCache(), func(string) error { return nil }), settings, readOnlyKeychain{}, nil)
	dav := contacts.Account{ID: "dav", Kind: contacts.KindCardDAV, Config: json.RawMessage(`{"url":"https://dav.test/","username":"a","addressBook":"/a/b/"}`)}
	if _, err := d.Open[contacts.KindCardDAV](dav); err != nil {
		t.Fatal(err)
	}
	if _, err := d.OpenEditor[contacts.KindCardDAV](dav); err != nil {
		t.Fatal(err)
	}
	if d.Connect[contacts.KindCardDAV] == nil {
		t.Error("no connect step for carddav")
	}
	local := contacts.Account{ID: "local", Kind: contacts.KindVCF, Config: json.RawMessage(`{"path":` + strconv.Quote(dir) + `}`)}
	if _, err := d.Open[contacts.KindVCF](local); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Editor(local); !errors.Is(err, contacts.ErrReadOnly) {
		t.Errorf("a vcf account has an editor: %v", err)
	}
	ctx := context.Background()
	if err := d.Check[contacts.KindVCF](ctx, contacts.ConnectRequest{Config: local.Config}); err != nil {
		t.Errorf("an allowed folder refused: %v", err)
	}
	elsewhere := filepath.Join(t.TempDir(), "elsewhere.vcf") // absolute on every OS, out of dir
	if err := d.Check[contacts.KindVCF](ctx, contacts.ConnectRequest{Config: json.RawMessage(`{"path":` + strconv.Quote(elsewhere) + `}`)}); !errors.Is(err, contacts.ErrPathNotAllowed) {
		t.Errorf("a path out of the allowed folders: %v", err)
	}
	if err := d.Check[contacts.KindCardDAV](ctx, contacts.ConnectRequest{Config: json.RawMessage(`{"url":"http://dav.test/"}`)}); !errors.Is(err, contacts.ErrTLSRequired) {
		t.Errorf("an http URL: %v", err)
	}
}
