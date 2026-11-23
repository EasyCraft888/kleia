package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the Outlook sign-in in the settings (E10-8, ADR 0027 and 0028):
// SettingsService.Modules, ConnectAccount and AddAccount, as the settings
// screen calls them, on the world of the accounts (accounts_steps_test.go).
// Microsoft is faked on loopback (microsoft_fake_test.go), and so is the
// system browser. The steps shared with Gmail (the address offered, the
// refusals, the inbox) are connect_steps_test.go's.

func initConnectOutlook(sc *godog.ScenarioContext, world func() *accountsWorld) {
	signedIn := func(id, client string) error {
		w := world()
		w.signInOutlook(id, client)
		if w.err != nil {
			return fmt.Errorf("the sign-in of %q was refused: %s", id, described(w.err))
		}
		return nil
	}

	// Actions, and the same actions as scenery.
	step(sc, `^the user signs in, from the settings, the Outlook account "([^"]+)" with the client "([^"]+)"$`, func(id, client string) {
		world().signInOutlook(id, client)
	})
	step(sc, `^the user signed in, from the settings, the Outlook account "([^"]+)" with the client "([^"]+)"$`, signedIn)
	step(sc, `^the user signed in and saved, from the settings, the Outlook account "([^"]+)" with the client "([^"]+)"$`,
		func(id, client string) error {
			if err := signedIn(id, client); err != nil {
				return err
			}
			w := world()
			address, err := w.offeredAddress()
			if err != nil {
				return err
			}
			w.saveOutlook(id, client, address)
			if w.err != nil {
				return fmt.Errorf("saving %q was refused: %s", id, described(w.err))
			}
			return nil
		})
	step(sc, `^the user saves the Outlook account "([^"]+)" with the client "([^"]+)" and the address "([^"]+)"$`,
		func(id, client, address string) { world().saveOutlook(id, client, address) })

	// The form.
	step(sc, `^the Outlook account form asks for the client ID and the tenant, "([^"]+)" by default, and has no client secret field$`,
		func(tenant string) error { return world().expectOutlookForm(tenant) })

	// The configuration file and the keychain.
	step(sc, `^the configuration file gives the Outlook account "([^"]+)" the client "([^"]+)" and the address "([^"]+)", and no secret$`,
		func(id, client, address string) error { return world().expectOutlookAccount(id, client, address) })
	step(sc, `^the system keychain (?:still )?holds Microsoft's refresh token for "([^"]+)" under "([^"]+)"$`, func(user, ref string) error {
		return world().expectMicrosoftRefresh(user, ref)
	})
	step(sc, `^the system keychain holds Microsoft's refresh token for "([^"]+)" under "([^"]+)", and nothing else under "([^"]+)"$`,
		func(user, ref, prefix string) error {
			w := world()
			if err := w.expectMicrosoftRefresh(user, ref); err != nil {
				return err
			}
			for held := range w.keychain.snapshot() {
				if strings.HasPrefix(string(held), prefix) && string(held) != ref {
					return fmt.Errorf("the keychain also holds %s", held)
				}
			}
			return nil
		})
}

// signInOutlook calls the settings' connect step, as the account form does
// when the user clicks "Sign in with Microsoft": the client ID typed, the
// tenant left empty, no secret to type.
func (w *accountsWorld) signInOutlook(id, client string) {
	w.remember()
	w.connected = nil
	ctx, cancel := context.WithTimeout(context.Background(), signInTimeout)
	defer cancel()
	w.cancelSignIn = cancel
	cfg, _ := json.Marshal(map[string]string{"clientId": client})
	out, err := settingsCall(w.service, "ConnectAccount", ctx, email.ID, id, outlookKind, json.RawMessage(cfg))
	w.err = err
	if err != nil {
		return
	}
	if len(out) != 1 {
		w.err = fmt.Errorf("ConnectAccount returned %d values besides its error, expected the connection view", len(out))
		return
	}
	raw, err := json.Marshal(out[0])
	if err != nil {
		w.err = fmt.Errorf("the connection view is not JSON: %w", err)
		return
	}
	w.connected = raw
}

// saveOutlook saves the account form as it stands after the sign-in: the
// client ID typed, the address Microsoft gave.
func (w *accountsWorld) saveOutlook(id, client, address string) {
	cfg, _ := json.Marshal(map[string]string{"clientId": client, "address": address})
	w.remember()
	_, w.err = settingsCall(w.service, "AddAccount", context.Background(), email.ID, id, outlookKind, json.RawMessage(cfg))
}

// expectOutlookForm reads the outlook kind as the settings screen receives
// it: the fields it renders, the tenant's default, and no secret but the
// hidden refresh token.
func (w *accountsWorld) expectOutlookForm(tenant string) error {
	var schema struct {
		Properties map[string]struct {
			Default any    `json:"default"`
			Format  string `json:"format"`
		} `json:"properties"`
	}
	for _, m := range noErr(w.service.Modules(context.Background())) {
		if m.ID != email.ID {
			continue
		}
		kind, ok := m.AccountKinds[outlookKind]
		if !ok {
			return fmt.Errorf("the email module offers no %q account kind, only %q", outlookKind, slices.Sorted(maps.Keys(m.AccountKinds)))
		}
		if err := json.Unmarshal(kind.Schema, &schema); err != nil {
			return fmt.Errorf("the schema of the %q kind: %w", outlookKind, err)
		}
		fields := slices.Sorted(maps.Keys(schema.Properties))
		var errs []error
		if !slices.Equal(fields, []string{"address", "clientId", "refreshtoken", "tenant"}) {
			errs = append(errs, fmt.Errorf("the Outlook form has the fields %q, expected address, clientId, refreshtoken and tenant", fields))
		}
		for name, p := range schema.Properties {
			if p.Format == "password" && name != "refreshtoken" {
				errs = append(errs, fmt.Errorf("the Outlook form asks for the secret %q", name))
			}
		}
		errs = append(errs, sameValue("default tenant", fmt.Sprint(schema.Properties["tenant"].Default), tenant))
		return errors.Join(errs...)
	}
	return errors.New("the settings list no email module")
}

func (w *accountsWorld) expectOutlookAccount(id, client, address string) error {
	accounts, err := w.savedAccounts()
	if err != nil {
		return err
	}
	a, ok := accounts[id]
	if !ok {
		return fmt.Errorf("config.yaml has no account %q", id)
	}
	var cfg map[string]any
	if err := json.Unmarshal(a.Config, &cfg); err != nil {
		return fmt.Errorf("account %q: %w", id, err)
	}
	keys := slices.Sorted(maps.Keys(cfg))
	if tenant, ok := cfg["tenant"]; ok && tenant != "common" {
		return fmt.Errorf("config.yaml gives the account %q the tenant %v, the user typed none", id, tenant)
	}
	delete(cfg, "tenant")
	if rest := slices.Sorted(maps.Keys(cfg)); !slices.Equal(rest, []string{"address", "clientId"}) {
		return fmt.Errorf("config.yaml gives the account %q the fields %q, expected address, clientId and the tenant at most", id, keys)
	}
	if err := errors.Join(
		sameValue("kind", a.Kind, outlookKind),
		sameValue("client", fmt.Sprint(cfg["clientId"]), client),
		sameValue("address", fmt.Sprint(cfg["address"]), address),
	); err != nil {
		return err
	}
	data, err := os.ReadFile(w.store.Path())
	if err != nil {
		return fmt.Errorf("read config.yaml: %w", err)
	}
	for _, secret := range w.microsoft().tokens() {
		if strings.Contains(string(data), secret) {
			return fmt.Errorf("config.yaml holds the secret %q:\n%s", secret, data)
		}
	}
	return nil
}

func (w *accountsWorld) expectMicrosoftRefresh(user, ref string) error {
	want, err := w.microsoft().latestRefresh(user)
	if err != nil {
		return err
	}
	got, ok := w.keychain.snapshot()[ports.SecretRef(ref)]
	if !ok {
		return fmt.Errorf("the keychain holds nothing under %s", ref)
	}
	if got != want {
		return fmt.Errorf("the keychain holds %q under %s, not Microsoft's latest refresh token %q", got, ref, want)
	}
	return nil
}
