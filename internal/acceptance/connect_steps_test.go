package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the Gmail sign-in in the settings (E10-7, ADR 0027 and 0028):
// SettingsService.ConnectAccount, AddAccount, DiscardConnection and
// DeleteAccount, as the settings screen calls them, on the world of the
// accounts (accounts_steps_test.go): the real yamlconfig store on a
// temporary config.yaml, the in-memory keychain.
//
// Google is faked on loopback (google_fake_test.go), and so is the system
// browser: Kleia opens Google's consent page in it, and it follows Google's
// redirection to Kleia's loopback listener. The inbox is read through
// wails.EmailService, as after a Save, with the token cache of the scenario.

// signInTimeout bounds a sign-in in the scenarios: a sign-in that never ends
// fails the step instead of blocking the suite.
const signInTimeout = 10 * time.Second

func initConnect(sc *godog.ScenarioContext, world func() *accountsWorld) {
	signIn := func(id, client, secret string) {
		world().signIn(id, client, secret)
	}
	signedIn := func(id, client, secret string) error {
		w := world()
		w.signIn(id, client, secret)
		if w.err != nil {
			return fmt.Errorf("the sign-in of %q was refused: %s", id, described(w.err))
		}
		return nil
	}

	// Actions, and the same actions as scenery.
	step(sc, `^the user signs in, from the settings, the Gmail account "([^"]+)" with the client "([^"]+)" and the secret "([^"]+)"$`, signIn)
	step(sc, `^the user signed in, from the settings, the Gmail account "([^"]+)" with the client "([^"]+)" and the secret "([^"]+)"$`, signedIn)
	step(sc, `^the user signed in, from the settings, the Gmail account "([^"]+)" with the client "([^"]+)" and the secret "([^"]+)", then closed the form$`,
		func(id, client, secret string) error {
			if err := signedIn(id, client, secret); err != nil {
				return err
			}
			_, err := settingsCall(world().service, "DiscardConnection", email.ID, id)
			if err != nil {
				return fmt.Errorf("closing the form of %q was refused: %s", id, described(err))
			}
			return nil
		})
	step(sc, `^the user signed in and saved, from the settings, the Gmail account "([^"]+)" with the client "([^"]+)" and the secret "([^"]+)"$`,
		func(id, client, secret string) error {
			if err := signedIn(id, client, secret); err != nil {
				return err
			}
			w := world()
			address, err := w.offeredAddress()
			if err != nil {
				return err
			}
			w.saveGmail(id, client, secret, address)
			if w.err != nil {
				return fmt.Errorf("saving %q was refused: %s", id, described(w.err))
			}
			return nil
		})
	step(sc, `^no sign-in was made from the settings$`, func() error {
		if opened := world().google().snapshot().opened; len(opened) != 0 {
			return fmt.Errorf("the browser was opened %d time(s)", len(opened))
		}
		return nil
	})
	step(sc, `^the user saves the Gmail account "([^"]+)" with the client "([^"]+)", the secret "([^"]+)" and the address "([^"]+)"$`,
		func(id, client, secret, address string) { world().saveGmail(id, client, secret, address) })
	step(sc, `^the user closes the account form while Google's page is open$`, func() {
		w := world()
		g := w.google()
		g.set(func() {
			g.consent = consentIgnore
			g.onOpen = w.closeForm
		})
	})
	step(sc, `^the user opens the inbox(?: again)?$`, func(ctx context.Context) error {
		page, err := world().openInbox(ctx)
		if err != nil {
			return err
		}
		world().page = &page
		return nil
	})

	// The sign-in.
	step(sc, `^the sign-in offers the address "([^"]+)", and no token reaches the interface$`, func(address string) error {
		w := world()
		got, err := w.offeredAddress()
		if err != nil {
			return err
		}
		if err := sameValue("address offered", got, address); err != nil {
			return err
		}
		for _, secret := range slices.Concat(w.google().tokens(), w.microsoft().tokens(), []string{"client-secret-1"}) {
			if bytes.Contains(w.connected, []byte(secret)) {
				return fmt.Errorf("the sign-in sent a secret to the interface: %s", w.connected)
			}
		}
		return errors.Join(w.google().browserErrors(), w.microsoft().browserErrors())
	})
	step(sc, `^the sign-in is refused with the code "([^"]+)"$`, func(code string) error {
		_, err := world().refusal(code)
		return err
	})

	// Kleia's own Google client (ADR 0041).
	step(sc, `^Kleia is built with its own Google client "([^"]+)" and the secret "([^"]+)"$`, func(client, secret string) {
		world().builtinGoogle = [2]string{client, secret}
	})
	step(sc, `^the user signs in, from the settings, the Gmail account "([^"]+)" with no client of their own$`, func(id string) {
		world().signIn(id, "", "")
	})
	step(sc, `^the user saves the Gmail account "([^"]+)" with no client of their own and the address "([^"]+)"$`, func(id, address string) {
		world().saveGmail(id, "", "", address)
	})
	step(sc, `^the configuration file gives the Gmail account "([^"]+)" only the address "([^"]+)", and no secret$`,
		func(id, address string) error { return world().expectGmailAccount(id, "", address) })
	step(sc, `^the sign-in is refused, asking for the field "([^"]+)"$`, func(field string) error {
		got, err := world().refusal(string(errcode.SettingsInvalidConfig))
		if err != nil {
			return err
		}
		if len(got.Fields) != 1 || got.Fields[0].InstancePath != "/"+field || got.Fields[0].Keyword != "required" {
			return fmt.Errorf("refused with the fields %+v, expected %s required", got.Fields, field)
		}
		return nil
	})

	// The configuration file and the keychain.
	step(sc, `^the configuration file gives the Gmail account "([^"]+)" the client "([^"]+)" and the address "([^"]+)", and no secret$`,
		func(id, client, address string) error { return world().expectGmailAccount(id, client, address) })
	step(sc, `^the system keychain (?:still )?holds Google's refresh token for "([^"]+)" under "([^"]+)"$`, func(user, ref string) error {
		w := world()
		want, err := w.google().latestRefresh(user)
		if err != nil {
			return err
		}
		got, ok := w.keychain.snapshot()[ports.SecretRef(ref)]
		if !ok {
			return fmt.Errorf("the keychain holds nothing under %s", ref)
		}
		if got != want {
			return fmt.Errorf("the keychain holds %q under %s, not Google's latest refresh token %q", got, ref, want)
		}
		return nil
	})

	// The inbox.
	step(sc, `^the inbox lists "([^"]+)" from the account "([^"]+)", with no account error$`, func(subject, id string) error {
		page, err := world().lastPage()
		if err != nil {
			return err
		}
		if len(page.Errors) != 0 {
			return fmt.Errorf("accounts failed: %+v", page.Errors)
		}
		for _, m := range page.Messages {
			if m.Subject == subject && m.Account == id {
				return nil
			}
		}
		return fmt.Errorf("the inbox lists no %q from %q: %+v", subject, id, page.Messages)
	})
	step(sc, `^the inbox reports the account "([^"]+)" failing with the code "([^"]+)"$`, func(id, code string) error {
		page, err := world().lastPage()
		if err != nil {
			return err
		}
		for _, e := range page.Errors {
			if e.Account == id {
				return errors.Join(
					sameValue("code of "+id, e.Error.Code, code),
					sameValue("account named by the code", e.Error.Params["account"], id),
				)
			}
		}
		return fmt.Errorf("no error for the account %q in %+v", id, page.Errors)
	})
}

// signIn calls the settings' connect step, as the account form does when
// the user clicks "Sign in with Google": the form's fields, typed, with the
// client secret. What it returns is kept as the JSON the interface receives.
func (w *accountsWorld) signIn(id, client, secret string) {
	w.remember()
	w.connected = nil
	ctx, cancel := context.WithTimeout(context.Background(), signInTimeout)
	defer cancel()
	w.cancelSignIn = cancel
	cfg, _ := json.Marshal(typedClient(client, secret, ""))
	out, err := settingsCall(w.service, "ConnectAccount", ctx, email.ID, id, gmailKind, json.RawMessage(cfg))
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

// closeForm is the user closing the account form during the sign-in: the
// interface cancels the pending call.
func (w *accountsWorld) closeForm() {
	if w.cancelSignIn != nil {
		w.cancelSignIn()
	}
}

// connectView is the connection view, as the frontend reads it.
type connectView struct {
	Identities []struct {
		Address string         `json:"address"`
		Config  map[string]any `json:"config"`
	} `json:"identities"`
}

func (w *accountsWorld) offeredAddress() (string, error) {
	if w.err != nil {
		return "", fmt.Errorf("the sign-in was refused: %s", described(w.err))
	}
	if w.connected == nil {
		return "", errors.New("the user did not sign in")
	}
	var v connectView
	if err := json.Unmarshal(w.connected, &v); err != nil {
		return "", fmt.Errorf("the connection view %s: %w", w.connected, err)
	}
	if len(v.Identities) != 1 {
		return "", fmt.Errorf("the sign-in offers %d identities, expected one: %s", len(v.Identities), w.connected)
	}
	id := v.Identities[0]
	if got, _ := id.Config["address"].(string); got != id.Address {
		return "", fmt.Errorf("the sign-in offers the address %q, but fills the field address with %q", id.Address, got)
	}
	return id.Address, nil
}

// saveGmail saves the account form as it stands after the sign-in: the
// client ID and secret typed, the address Google gave.
func (w *accountsWorld) saveGmail(id, client, secret, address string) {
	cfg, _ := json.Marshal(typedClient(client, secret, address))
	w.remember()
	_, w.err = settingsCall(w.service, "AddAccount", context.Background(), email.ID, id, gmailKind, json.RawMessage(cfg))
}

// typedClient is the Gmail account form as typed: the fields left empty
// are not sent, as the form leaves them out.
func typedClient(client, secret, address string) map[string]string {
	cfg := map[string]string{}
	for k, v := range map[string]string{"clientId": client, "clientsecret": secret, "address": address} {
		if v != "" {
			cfg[k] = v
		}
	}
	return cfg
}

// expectGmailAccount checks the account's fields in config.yaml: the
// address, and the client ID unless client is empty (Kleia's own client).
func (w *accountsWorld) expectGmailAccount(id, client, address string) error {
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
	want := []string{"address", "clientId"}
	if client == "" {
		want = []string{"address"}
	}
	if keys := slices.Sorted(maps.Keys(cfg)); !slices.Equal(keys, want) {
		return fmt.Errorf("config.yaml gives the account %q the fields %q, expected only %q", id, keys, want)
	}
	gotClient, _ := cfg["clientId"].(string)
	if err := errors.Join(
		sameValue("kind", a.Kind, gmailKind),
		sameValue("client", gotClient, client),
		sameValue("address", fmt.Sprint(cfg["address"]), address),
	); err != nil {
		return err
	}
	data, err := os.ReadFile(w.store.Path())
	if err != nil {
		return fmt.Errorf("read config.yaml: %w", err)
	}
	for _, secret := range append(w.google().tokens(), "client-secret-1", w.builtinGoogle[1]) {
		if secret == "" {
			continue
		}
		if strings.Contains(string(data), secret) {
			return fmt.Errorf("config.yaml holds the secret %q:\n%s", secret, data)
		}
	}
	return nil
}

func (w *accountsWorld) lastPage() (panelPage, error) {
	if w.page == nil {
		return panelPage{}, errors.New("the user did not open the inbox")
	}
	return *w.page, nil
}
