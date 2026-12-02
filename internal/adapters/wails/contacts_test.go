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
func newContacts(t *testing.T, connect contacts.ConnectFunc) (*wails.ContactsService, func() ports.Settings, memorySecrets) {
	t.Helper()
	var current func() ports.Settings
	dependencies := contacts.Deps{
		Settings:  func() ports.Settings { return current() },
		Connected: func() []contacts.Identity { return contactsCandidates },
		Connect:   map[string]contacts.ConnectFunc{contacts.KindGoogle: connect, contacts.KindMicrosoft: connect},
	}
	service, store, secrets, _ := newSettingsWith(t, connectCatalog{
		manifests: manifests{contacts.Module{}.Manifest()}, connector: contacts.NewAccountConnector(dependencies),
	})
	current = store.Current
	return wails.NewContactsService(service, dependencies.Connected, contacts.NewDirectory(dependencies)), store.Current, secrets
}

func contactsSignIn(_ context.Context, request contacts.ConnectRequest) ([]module.Identity, error) {
	config := map[string]json.RawMessage{}
	config["address"], _ = json.Marshal(request.Mail.Address)
	if request.Mail.ClientID != "" {
		config["clientId"], _ = json.Marshal(request.Mail.ClientID)
		config["tenant"], _ = json.Marshal(request.Mail.Tenant)
	}
	return []module.Identity{{Address: request.Mail.Address, Config: config, Secrets: map[string]string{"refreshtoken": "rt-" + request.AccountID}}}, nil
}

func TestTheContactsOfAConnectedAccountTurnOnAndOff(t *testing.T) {
	ctx := context.Background()
	service, settings, secrets := newContacts(t, contactsSignIn)
	views := service.Accounts(ctx)
	if len(views) != 2 || views[0].On || views[1].On || views[1].Kind != contacts.KindMicrosoft {
		t.Fatalf("off by default: %+v", views)
	}
	for _, id := range []string{"perso", "work"} {
		if err := service.TurnOn(ctx, id); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	account := settings().Modules[contacts.ID].Accounts["work"]
	var fields map[string]string
	_ = json.Unmarshal(account.Config, &fields)
	if account.Kind != contacts.KindMicrosoft || fields["mailAccount"] != "work" || fields["clientId"] != "app" || fields["refreshtoken"] != "" {
		t.Errorf("work: %+v %s", account, account.Config)
	}
	if secrets["module/contacts/accounts/perso/refreshtoken"] != "rt-perso" || len(secrets) != 2 {
		t.Errorf("keychain %v", secrets)
	}
	if views := service.Accounts(ctx); !views[0].On || !views[1].On {
		t.Errorf("on: %+v", views)
	}
	if err := service.TurnOff(ctx, "perso"); err != nil {
		t.Fatal(err)
	}
	if _, ok := settings().Modules[contacts.ID].Accounts["perso"]; ok || secrets["module/contacts/accounts/perso/refreshtoken"] != "" {
		t.Errorf("off: %v %v", settings().Modules[contacts.ID].Accounts, secrets)
	}
}

func TestTurningContactsOnIsRefusedWithTheContactsCodes(t *testing.T) {
	ctx := context.Background()
	service, _, secrets := newContacts(t, func(context.Context, contacts.ConnectRequest) ([]module.Identity, error) {
		return nil, contacts.ErrScopeMissing
	})
	for id, want := range map[string]errcode.Code{"perso": errcode.ContactsScopeMissing, "nobody": errcode.ContactsUnknownAccount} {
		err := service.TurnOn(ctx, id)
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
