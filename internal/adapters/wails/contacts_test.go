package wails_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

var contactsCandidates = []contacts.Identity{
	{MailAccount: "perso", Kind: contacts.KindGoogle, Address: "alice@gmail.test"},
	{MailAccount: "work", Kind: contacts.KindMicrosoft, Address: "alice@contoso.test", ClientID: "app", Tenant: "contoso.test"},
}

// newContacts is Settings › Contacts on the real contacts connector, the
// sign-in faked by connect.
func newContacts(t *testing.T, connect contacts.ConnectFunc) (*wails.ContactsService, func() ports.Settings, memSecrets) {
	t.Helper()
	var current func() ports.Settings
	d := contacts.Deps{
		Settings:  func() ports.Settings { return current() },
		Connected: func() []contacts.Identity { return contactsCandidates },
		Connect:   map[string]contacts.ConnectFunc{contacts.KindGoogle: connect, contacts.KindMicrosoft: connect},
	}
	svc, store, secrets, _ := newSettingsWith(t, connectCatalog{
		manifests: manifests{contacts.Module{}.Manifest()}, connector: contacts.NewAccountConnector(d),
	})
	current = store.Current
	return wails.NewContactsService(svc, d.Connected, contacts.NewDirectory(d)), store.Current, secrets
}

func contactsSignIn(_ context.Context, r contacts.ConnectRequest) ([]module.Identity, error) {
	cfg := map[string]json.RawMessage{}
	cfg["address"], _ = json.Marshal(r.Mail.Address)
	if r.Mail.ClientID != "" {
		cfg["clientId"], _ = json.Marshal(r.Mail.ClientID)
		cfg["tenant"], _ = json.Marshal(r.Mail.Tenant)
	}
	return []module.Identity{{Address: r.Mail.Address, Config: cfg, Secrets: map[string]string{"refreshtoken": "rt-" + r.AccountID}}}, nil
}

func TestTheContactsOfAConnectedAccountTurnOnAndOff(t *testing.T) {
	ctx := context.Background()
	svc, settings, secrets := newContacts(t, contactsSignIn)
	views := svc.Accounts(ctx)
	if len(views) != 2 || views[0].On || views[1].On || views[1].Kind != contacts.KindMicrosoft {
		t.Fatalf("off by default: %+v", views)
	}
	for _, id := range []string{"perso", "work"} {
		if err := svc.TurnOn(ctx, id); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	acc := settings().Modules[contacts.ID].Accounts["work"]
	var c map[string]string
	_ = json.Unmarshal(acc.Config, &c)
	if acc.Kind != contacts.KindMicrosoft || c["mailAccount"] != "work" || c["clientId"] != "app" || c["refreshtoken"] != "" {
		t.Errorf("work: %+v %s", acc, acc.Config)
	}
	if secrets["module/contacts/accounts/perso/refreshtoken"] != "rt-perso" || len(secrets) != 2 {
		t.Errorf("keychain %v", secrets)
	}
	if views := svc.Accounts(ctx); !views[0].On || !views[1].On {
		t.Errorf("on: %+v", views)
	}
	if err := svc.TurnOff(ctx, "perso"); err != nil {
		t.Fatal(err)
	}
	if _, ok := settings().Modules[contacts.ID].Accounts["perso"]; ok || secrets["module/contacts/accounts/perso/refreshtoken"] != "" {
		t.Errorf("off: %v %v", settings().Modules[contacts.ID].Accounts, secrets)
	}
}

func TestTurningContactsOnIsRefusedWithTheContactsCodes(t *testing.T) {
	ctx := context.Background()
	svc, _, secrets := newContacts(t, func(context.Context, contacts.ConnectRequest) ([]module.Identity, error) {
		return nil, contacts.ErrScopeMissing
	})
	for id, want := range map[string]errcode.Code{"perso": errcode.ContactsScopeMissing, "nobody": errcode.ContactsUnknownAccount} {
		err := svc.TurnOn(ctx, id)
		if got, _ := errcode.As(err); got == nil || got.Code != want || got.Params["account"] != id {
			t.Errorf("%s: %v", id, err)
		}
	}
	if len(secrets) != 0 {
		t.Errorf("keychain %v", secrets)
	}
	if views := wails.NewContactsService(nil, nil, nil); views == nil {
		t.Error("no service")
	}
}
