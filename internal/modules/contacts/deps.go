package contacts

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// Account is one contacts account, as its factories are given it.
type Account struct {
	ID, Stamp, Kind string
	// Address is the address the account signs in as; empty for a kind
	// without one.
	Address string
	// OAuth is set for the kinds signed in with OAuth (google, microsoft).
	OAuth *OAuthAccount
	// Config is the account's validated configuration, secrets absent: a
	// kind's factory reads its own fields from it.
	Config json.RawMessage
}

// OAuthAccount is how a google or microsoft account signs in: the email
// account it belongs to, the client and tenant copied from it (microsoft),
// and the keychain reference of its own refresh token.
type OAuthAccount struct {
	MailAccount      string
	ClientID, Tenant string
	RefreshToken     ports.SecretRef
}

// Identity is a connected email account whose contacts can be turned on
// (ADR 0081): its id, the contacts kind it gives (KindGoogle for gmail,
// KindMicrosoft for outlook), its address, and, for Outlook, the client and
// tenant of the user's own app.
type Identity struct {
	MailAccount      string
	Kind             string
	Address          string
	ClientID, Tenant string
}

// ConnectRequest is the connect step of one account as the settings typed
// it (ADR 0028): its id and kind, its configuration and its typed secrets,
// and, for a kind turned on from an email account, that account.
type ConnectRequest struct {
	AccountID, Kind string
	Config          json.RawMessage
	Secrets         ports.Secrets
	Mail            Identity
}

// ConnectFunc signs an account in, and returns the identities the provider
// reports: the address, the fields it fills in and the secrets to store.
// It stores nothing.
type ConnectFunc func(ctx context.Context, r ConnectRequest) ([]module.Identity, error)

// Deps are the module's dependencies, wired by cmd/assistant. A kind is
// added by its factories and its connect step here, by kind.
type Deps struct {
	// Settings returns the current settings; they are reread on every call.
	Settings func() ports.Settings
	// Open opens the reading side of an account, by kind.
	Open map[string]func(Account) (ContactBook, error)
	// OpenEditor opens the writing side of an account, by kind; a kind
	// absent is read-only (ErrReadOnly).
	OpenEditor map[string]func(Account) (ContactEditor, error)
	// Connect signs an account in from the settings, by kind.
	Connect map[string]ConnectFunc
	// Available tells whether a kind can be used on this computer, by kind
	// (an installed app); a kind absent is available. It never reaches the
	// app.
	Available map[string]func() bool
	// Connected lists the connected email accounts whose contacts can be
	// turned on.
	Connected func() []Identity
	// Check checks an account as typed, when the settings save it, by
	// kind: a kind absent has no check. It reaches no server (an https
	// URL, a path in the allowed folders).
	Check map[string]func(ctx context.Context, r ConnectRequest) error
}

// KindAvailable is the availability of the kinds of d: whether the
// settings offer a kind for a new account. The kinds of a connected email
// account are never offered there: Settings › Contacts turns them on.
func KindAvailable(d Deps) func(kind string) bool {
	return func(kind string) bool {
		if OAuthKind(kind) {
			return false
		}
		f := d.Available[kind]
		return f == nil || f()
	}
}

// Candidate is the connected email account id, or false.
func (d Deps) Candidate(id string) (Identity, bool) {
	if d.Connected == nil {
		return Identity{}, false
	}
	for _, c := range d.Connected() {
		if c.MailAccount == id {
			return c, true
		}
	}
	return Identity{}, false
}

// Accounts are the enabled accounts of the settings, sorted by id; an
// account the settings disable, or that cannot be decoded, is left out.
func Accounts(settings ports.Settings) []Account {
	st := module.Resolve([]module.Module{Module{}}, settings)[0]
	out := make([]Account, 0, len(st.Accounts))
	for _, a := range st.Accounts {
		if !a.Enabled() {
			continue
		}
		acc, err := DecodeAccount(a.ID, a.Stamp, a.Kind, a.Config)
		if err != nil {
			continue
		}
		out = append(out, acc)
	}
	return out
}

// DecodeAccount turns a validated account into what its factories are
// given.
func DecodeAccount(id, stamp, kind string, cfg json.RawMessage) (Account, error) {
	acc := Account{ID: id, Stamp: stamp, Kind: kind, Config: cfg}
	if !KnownKind(kind) {
		return Account{}, fmt.Errorf("%w: unknown kind %q", ErrInvalidAccount, kind)
	}
	if !OAuthKind(kind) {
		return acc, nil
	}
	var c struct {
		MailAccount string `json:"mailAccount"`
		Address     string `json:"address"`
		ClientID    string `json:"clientId"`
		Tenant      string `json:"tenant"`
	}
	if err := json.Unmarshal(cfg, &c); err != nil {
		return Account{}, fmt.Errorf("%w: %w", ErrInvalidAccount, err)
	}
	acc.Address = c.Address
	acc.OAuth = &OAuthAccount{
		MailAccount: c.MailAccount, ClientID: c.ClientID, Tenant: c.Tenant,
		RefreshToken: module.AccountSecretRef(ID, id, "refreshtoken"),
	}
	return acc, nil
}

// OpenBook opens the reading side of acc.
func (d Deps) OpenBook(acc Account) (ContactBook, error) {
	open := d.Open[acc.Kind]
	if open == nil {
		return nil, fmt.Errorf("%w: no reader for the kind %s", ErrInvalidAccount, acc.Kind)
	}
	return open(acc)
}

// Editor opens the writing side of acc; a kind without one is
// ErrReadOnly, before anything is asked of the source.
func (d Deps) Editor(acc Account) (ContactEditor, error) {
	open := d.OpenEditor[acc.Kind]
	if open == nil {
		return nil, fmt.Errorf("%w: the kind %s is read-only", ErrReadOnly, acc.Kind)
	}
	return open(acc)
}
