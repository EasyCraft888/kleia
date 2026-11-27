package contacts_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/module"
)

type staticBook struct {
	contacts.ContactBook
	err error
}

func (s staticBook) Groups(context.Context) ([]contacts.Group, error) { return nil, s.err }

func TestDavKindsAreOfferedWithoutConnectForVCF(t *testing.T) {
	man := contacts.Module{}.Manifest()
	if module.AccountConnectFields(man, contacts.KindVCF) != nil {
		t.Error("vcf has a connect step")
	}
	if got := module.AccountConnectFields(man, contacts.KindCardDAV); len(got) != 1 || got[0] != "addressBook" {
		t.Errorf("carddav connect fields %v", got)
	}
	if got := module.AccountSecrets(man, contacts.KindCardDAV); len(got) != 1 || got[0] != "/password" {
		t.Errorf("carddav secrets %v", got)
	}
	available := contacts.KindAvailable(contacts.Deps{})
	if !available(contacts.KindCardDAV) || !available(contacts.KindVCF) {
		t.Error("the kinds a user adds are not offered")
	}
	if acc, err := contacts.DecodeAccount("dav", "s", contacts.KindCardDAV, json.RawMessage(`{}`)); err != nil || acc.OAuth != nil {
		t.Errorf("decode %+v %v", acc, err)
	}
}

func TestAccountChecker(t *testing.T) {
	d := contacts.Deps{Check: map[string]func(context.Context, contacts.ConnectRequest) error{
		contacts.KindVCF: func(context.Context, contacts.ConnectRequest) error { return contacts.ErrPathNotAllowed },
	}}
	c := contacts.NewAccountChecker(d)
	err := c.CheckAccount(context.Background(), "local", contacts.KindVCF, json.RawMessage(`{"path":"/x"}`))
	var coded *errcode.Error
	if !errors.As(err, &coded) || coded.Code != errcode.ContactsPathNotAllowed || coded.Params["account"] != "local" {
		t.Fatalf("check: %v", err)
	}
	if err := c.CheckAccount(context.Background(), "x", contacts.KindGoogle, nil); err != nil {
		t.Fatalf("no check: %v", err)
	}
	d.Check[contacts.KindCardDAV] = func(context.Context, contacts.ConnectRequest) error { return nil }
	if err := c.CheckAccount(context.Background(), "dav", contacts.KindCardDAV, nil); err != nil {
		t.Fatalf("passed: %v", err)
	}
}

func TestAccountTester(t *testing.T) {
	ctx := context.Background()
	var connected bool
	d := contacts.Deps{
		Check: map[string]func(context.Context, contacts.ConnectRequest) error{
			contacts.KindCardDAV: func(_ context.Context, r contacts.ConnectRequest) error {
				if string(r.Config) == `{"url":"http://x"}` {
					return contacts.ErrTLSRequired
				}
				return nil
			},
		},
		Connect: map[string]contacts.ConnectFunc{
			contacts.KindCardDAV: func(context.Context, contacts.ConnectRequest) ([]module.Identity, error) {
				connected = true
				return nil, nil
			},
		},
		Open: map[string]func(contacts.Account) (contacts.ContactBook, error){
			contacts.KindVCF: func(contacts.Account) (contacts.ContactBook, error) {
				return staticBook{err: contacts.ErrPathNotAllowed}, nil
			},
		},
	}
	tester := contacts.NewAccountTester(d)
	checks, err := tester.TestAccount(ctx, "dav", contacts.KindCardDAV, json.RawMessage(`{"url":"https://x"}`), nil)
	if err != nil || len(checks) != 1 || checks[0].Side != module.SideRead || checks[0].Err != nil || !connected {
		t.Fatalf("carddav: %+v %v", checks, err)
	}
	checks, _ = tester.TestAccount(ctx, "dav", contacts.KindCardDAV, json.RawMessage(`{"url":"http://x"}`), nil)
	if checks[0].Err == nil || checks[0].Err.Code != errcode.ContactsTLSRequired {
		t.Fatalf("http: %+v", checks)
	}
	checks, _ = tester.TestAccount(ctx, "local", contacts.KindVCF, json.RawMessage(`{"path":"/x"}`), nil)
	if checks[0].Err == nil || checks[0].Err.Code != errcode.ContactsPathNotAllowed {
		t.Fatalf("vcf: %+v", checks)
	}
	for _, kind := range []string{contacts.KindGoogle, "nope"} {
		if _, err := tester.TestAccount(ctx, "perso", kind, nil, nil); !errors.Is(err, contacts.ErrInvalidAccount) {
			t.Fatalf("%s: %v", kind, err)
		}
	}
	empty := contacts.NewAccountTester(contacts.Deps{})
	checks, _ = empty.TestAccount(ctx, "local", contacts.KindVCF, json.RawMessage(`{"path":"/x"}`), nil)
	if checks[0].Err == nil {
		t.Fatal("no reader tested")
	}
}
