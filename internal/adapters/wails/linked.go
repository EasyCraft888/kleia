package wails

import (
	"context"
	"encoding/json"
	"maps"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// linkedCandidate is a connected email account whose account of another
// module (its calendar, its contacts) can be turned on (ADR 0080, ADR
// 0081): the email account's id, which that account takes, its address,
// and the kind the account takes there.
type linkedCandidate struct {
	MailAccount, Address, Kind string
}

// linkedView is a candidate as a settings section shows it: whether its
// account is on, and why it fails.
type linkedView struct {
	linkedCandidate
	On    bool
	Error *ErrorPayload
}

// linkedAccounts is the on/off switch of the accounts a module turns on
// for the connected email accounts (Settings › Calendar, Settings ›
// Contacts): a sign-in of their own, saved through the settings as the
// account forms do (ADR 0028). The email account and its token are never
// written.
type linkedAccounts struct {
	settings *SettingsService
	module   module.Module
	// oauthKind tells the kinds turned on from an email account.
	oauthKind func(kind string) bool
	// The module's codes: no such candidate, an id held by another kind,
	// a sign-in for another address.
	unknown, idTaken, mismatch errcode.Code
}

func (linked linkedAccounts) id() string { return linked.module.Manifest().ID }

// stale tells whether the account held under the id of mail was turned on
// for another address: an email account deleted and connected again,
// under the same id, for another user. Such an account is not mail's: it
// is shown off, account_mismatch, and turning it on signs in again (never
// silently following the new address with the old token).
func stale(held ports.AccountConfig, mail linkedCandidate) bool {
	var stored struct {
		Address string `json:"address"`
	}
	_ = json.Unmarshal(held.Config, &stored) // an unreadable config is the module's invalid account
	return !strings.EqualFold(strings.TrimSpace(stored.Address), strings.TrimSpace(mail.Address))
}

// views lists the candidates and whether the account of each is on. An
// account turned on for another address than the email account's is off,
// with the mismatch code.
func (linked linkedAccounts) views(candidates []linkedCandidate) []linkedView {
	settings := linked.settings.store.Current()
	held := settings.Modules[linked.id()].Accounts
	status := module.Resolve([]module.Module{linked.module}, settings)[0]
	statuses := map[string]module.AccountStatus{}
	for _, status := range status.Accounts {
		statuses[status.ID] = status
	}
	out := []linkedView{}
	for _, candidate := range candidates {
		view := linkedView{linkedCandidate: candidate}
		if status, ok := statuses[candidate.MailAccount]; ok && status.Kind == candidate.Kind {
			if stale(held[candidate.MailAccount], candidate) {
				view.Error = payload(errcode.New(linked.mismatch, "account", candidate.MailAccount))
				out = append(out, view)
				continue
			}
			view.On = true
			if status.Error != nil {
				view.Error = payload(status.Error)
			}
		}
		out = append(out, view)
	}
	return out
}

// turnOn turns the account of a connected email account on: a sign-in in
// the system browser, then the account saved, its refresh token in the
// keychain. An account already on stays as it is. An account held for
// another address (stale) is replaced once the new sign-in succeeds:
// deleted with its token, then saved anew. Cancelling ctx cancels the
// sign-in.
func (linked linkedAccounts) turnOn(ctx context.Context, candidates []linkedCandidate, mailAccount string) error {
	var mail *linkedCandidate
	for _, candidate := range candidates {
		if candidate.MailAccount == mailAccount {
			mail = &candidate
			break
		}
	}
	if mail == nil {
		return fail(errcode.New(linked.unknown, "account", mailAccount))
	}
	held, replace := linked.settings.store.Current().Modules[linked.id()].Accounts[mailAccount]
	if replace {
		if held.Kind != mail.Kind {
			return fail(errcode.New(linked.idTaken, "account", mailAccount))
		}
		if !stale(held, *mail) {
			return nil
		}
	}
	typed := map[string]any{"mailAccount": mailAccount}
	raw, err := json.Marshal(typed)
	if err != nil {
		return fail(err)
	}
	view, err := linked.settings.ConnectAccount(ctx, linked.id(), mailAccount, mail.Kind, raw)
	if err != nil {
		return err
	}
	if len(view.Identities) == 0 {
		return fail(errcode.New(linked.mismatch, "account", mailAccount))
	}
	maps.Copy(typed, view.Identities[0].Config)
	raw, err = json.Marshal(typed)
	if err != nil {
		return fail(err)
	}
	if replace {
		if err := linked.settings.DeleteAccount(ctx, linked.id(), mailAccount); err != nil {
			return err
		}
	}
	return linked.settings.AddAccount(ctx, linked.id(), mailAccount, mail.Kind, raw)
}

// turnOff turns the account of an email account off: it and its token
// are deleted; the email account stays. An account already off, or of a
// kind not turned on from an email account, is left as it is.
func (linked linkedAccounts) turnOff(ctx context.Context, mailAccount string) error {
	held, ok := linked.settings.store.Current().Modules[linked.id()].Accounts[mailAccount]
	if !ok || !linked.oauthKind(held.Kind) {
		return nil
	}
	return linked.settings.DeleteAccount(ctx, linked.id(), mailAccount)
}
