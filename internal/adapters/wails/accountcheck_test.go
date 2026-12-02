package wails_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// refusingChecker refuses a username "bad", and records the configuration
// it was given.
type refusingChecker struct{ config json.RawMessage }

func (catalog *refusingChecker) CheckAccount(_ context.Context, id, _ string, config json.RawMessage) error {
	catalog.config = config
	if strings.Contains(string(config), `"bad"`) {
		return errcode.New(errcode.CalendarPathNotAllowed, "account", id)
	}
	return nil
}

type checkedCatalog struct {
	manifests
	checker module.AccountChecker
}

func (catalog checkedCatalog) Checker(string) module.AccountChecker { return catalog.checker }

func TestAccountCheckedAtSave(t *testing.T) {
	ctx := context.Background()
	_, store, secrets, applied := newSettingsWith(t, nil)
	checker := &refusingChecker{}
	service := wails.NewSettingsService(store, secrets, func(settings ports.Settings) { *applied = append(*applied, settings) },
		checkedCatalog{manifests: manifests{mailModule}, checker: checker})

	err := service.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"bad","password":"p"}`))
	if coded, _ := errcode.As(err); coded == nil || coded.Code != errcode.CalendarPathNotAllowed || coded.Params["account"] != "work" {
		t.Fatalf("refused add: %v", err)
	}
	if strings.Contains(string(checker.config), `"p"`) {
		t.Errorf("the check was given the password: %s", checker.config)
	}
	if len(*applied) != 0 || len(secrets) != 0 {
		t.Fatalf("a refused account was written: %d, %v", len(*applied), secrets)
	}
	if err := service.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"good","password":"p"}`)); err != nil {
		t.Fatal(err)
	}
	err = service.UpdateAccount(ctx, "mail", "work", json.RawMessage(`{"username":"bad"}`))
	if coded, _ := errcode.As(err); coded == nil || coded.Code != errcode.CalendarPathNotAllowed {
		t.Fatalf("refused update: %v", err)
	}
	if !strings.Contains(string(store.Current().Modules["mail"].Accounts["work"].Config), "good") {
		t.Error("a refused update was written")
	}
}
