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

func (c *refusingChecker) CheckAccount(_ context.Context, id, _ string, config json.RawMessage) error {
	c.config = config
	if strings.Contains(string(config), `"bad"`) {
		return errcode.New(errcode.CalendarPathNotAllowed, "account", id)
	}
	return nil
}

type checkedCatalog struct {
	manifests
	checker module.AccountChecker
}

func (c checkedCatalog) Checker(string) module.AccountChecker { return c.checker }

func TestAccountCheckedAtSave(t *testing.T) {
	ctx := context.Background()
	_, store, secrets, applied := newSettingsWith(t, nil)
	checker := &refusingChecker{}
	svc := wails.NewSettingsService(store, secrets, func(s ports.Settings) { *applied = append(*applied, s) },
		checkedCatalog{manifests: manifests{mailModule}, checker: checker})

	err := svc.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"bad","password":"p"}`))
	if c, _ := errcode.As(err); c == nil || c.Code != errcode.CalendarPathNotAllowed || c.Params["account"] != "work" {
		t.Fatalf("refused add: %v", err)
	}
	if strings.Contains(string(checker.config), `"p"`) {
		t.Errorf("the check was given the password: %s", checker.config)
	}
	if len(*applied) != 0 || len(secrets) != 0 {
		t.Fatalf("a refused account was written: %d, %v", len(*applied), secrets)
	}
	if err := svc.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"good","password":"p"}`)); err != nil {
		t.Fatal(err)
	}
	err = svc.UpdateAccount(ctx, "mail", "work", json.RawMessage(`{"username":"bad"}`))
	if c, _ := errcode.As(err); c == nil || c.Code != errcode.CalendarPathNotAllowed {
		t.Fatalf("refused update: %v", err)
	}
	if !strings.Contains(string(store.Current().Modules["mail"].Accounts["work"].Config), "good") {
		t.Error("a refused update was written")
	}
}
