package contacts

import (
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/oauth"
)

// Errors of the port and of the connect step (ADR 0081). The adapters
// wrap them; ErrorCode gives each its contacts.* code.
var (
	// ErrUnknownAccount: no such contacts account, nor connected email
	// account, or a stamp that no longer matches.
	ErrUnknownAccount = errors.New("contacts: unknown account")
	// ErrInvalidAccount: the account's configuration cannot be used.
	ErrInvalidAccount = errors.New("contacts: invalid account")
	// ErrAccountMismatch: the sign-in came back with another address.
	ErrAccountMismatch = errors.New("contacts: the sign-in came back with another account")
	// ErrScopeMissing: the sign-in did not grant the contacts.
	ErrScopeMissing = errors.New("contacts: the contacts were not granted")
	// ErrAccountIDTaken: another contacts account holds the id.
	ErrAccountIDTaken = errors.New("contacts: the account id is taken")
	// ErrSignInDenied: the user refused the sign-in.
	ErrSignInDenied = errors.New("contacts: the sign-in was refused")
	// ErrSignInTimeout: the sign-in did not complete in time.
	ErrSignInTimeout = errors.New("contacts: the sign-in did not complete in time")
	// ErrNoClient: the build carries no OAuth client of Kleia's own for
	// the provider (ADR 0042).
	ErrNoClient = fmt.Errorf("%w: the build carries no OAuth client for this provider", ErrInvalidAccount)
	// ErrAuthFailed: the provider refused the credentials.
	ErrAuthFailed = errors.New("contacts: authentication failed")
	// ErrUnreachable: the provider failed or did not answer.
	ErrUnreachable = errors.New("contacts: the provider is unreachable")
	// ErrTLS: the secure connection failed.
	ErrTLS = errors.New("contacts: secure connection failed")
	// ErrContactNotFound: the contact does not exist (any more), or its id
	// is not one of the adapter's.
	ErrContactNotFound = errors.New("contacts: contact not found")
	// ErrContactChanged: the contact changed since its version was read.
	ErrContactChanged = errors.New("contacts: the contact changed since it was read")
	// ErrReadOnly: the address book, or the kind, cannot be written.
	ErrReadOnly = errors.New("contacts: the contacts are read-only")
	// ErrInvalidContact: a draft or a patch the source cannot take. It has
	// no code of its own: its text, the module's, says why.
	ErrInvalidContact = errors.New("contacts: invalid contact")

	// ErrAutomationDenied: the OS, or the app, refuses Kleia the control
	// of the contacts app (ADR 0029, ADR 0081 § Installed apps).
	ErrAutomationDenied = errors.New("contacts: the control of the contacts app was refused")
	// ErrAppUnavailable: the contacts app is not available on this
	// computer, or does not start.
	ErrAppUnavailable = errors.New("contacts: the contacts app is not available")
	// ErrAppAccountMissing: the contacts app no longer holds the account.
	ErrAppAccountMissing = errors.New("contacts: the contacts app no longer holds the account")
	// ErrTLSRequired: a CardDAV URL, or a redirection, that is not HTTPS.
	ErrTLSRequired = errors.New("contacts: the server must be reached over HTTPS")
	// ErrPathNotAllowed: a .vcf path outside the allowed folders, or in a
	// protected zone.
	ErrPathNotAllowed = errors.New("contacts: the path is not in an allowed folder")
)

// FromOAuth gives an error of the oauth package the contacts sentinel of
// its kind; any other error is returned as it is.
func FromOAuth(err error) error {
	for _, m := range []struct{ from, to error }{
		{oauth.ErrSignInDenied, ErrSignInDenied},
		{oauth.ErrSignInTimeout, ErrSignInTimeout},
		{oauth.ErrAuthFailed, ErrAuthFailed},
		{oauth.ErrTLS, ErrTLS},
		{oauth.ErrUnreachable, ErrUnreachable},
		{oauth.ErrInvalidAccount, ErrInvalidAccount},
	} {
		if errors.Is(err, m.from) {
			return fmt.Errorf("%w: %w", m.to, err)
		}
	}
	return err
}

// codes are the contacts.* code of each sentinel, and whether it names
// the account. A source adds its own sentinels here.
var codes = []struct {
	err     error
	code    errcode.Code
	account bool
}{
	{ErrUnknownAccount, errcode.ContactsUnknownAccount, true},
	{ErrNoClient, errcode.ContactsNoClient, true},
	{ErrInvalidAccount, errcode.ContactsInvalidAccount, true},
	{ErrAccountMismatch, errcode.ContactsAccountMismatch, true},
	{ErrScopeMissing, errcode.ContactsScopeMissing, true},
	{ErrAccountIDTaken, errcode.ContactsAccountIDTaken, true},
	{ErrSignInDenied, errcode.ContactsSignInDenied, true},
	{ErrSignInTimeout, errcode.ContactsSignInTimeout, true},
	{ErrAuthFailed, errcode.ContactsAuthFailed, true},
	{ErrTLS, errcode.ContactsTLS, true},
	{ErrUnreachable, errcode.ContactsUnreachable, true},
	{ErrContactNotFound, errcode.ContactsContactNotFound, false},
	{ErrContactChanged, errcode.ContactsContactChanged, false},
	{ErrReadOnly, errcode.ContactsReadOnly, true},
	{ErrAutomationDenied, errcode.ContactsAutomationDenied, true},
	{ErrAppUnavailable, errcode.ContactsAppUnavailable, true},
	{ErrAppAccountMissing, errcode.ContactsAppAccountMissing, true},
	{ErrTLSRequired, errcode.ContactsTLSRequired, true},
	{ErrPathNotAllowed, errcode.ContactsPathNotAllowed, true},
}

// ErrorCode gives an error of the port or of the connect step the code
// that crosses to the interface, naming the account it concerns. It
// returns nil for an error without a contacts code (a cancelled context,
// an invalid contact…): the caller classifies it as any other.
func ErrorCode(account string, err error) *errcode.Error {
	err = FromOAuth(err)
	for _, m := range codes {
		if !errors.Is(err, m.err) {
			continue
		}
		if m.account {
			return errcode.Wrap(m.code, err, "account", account)
		}
		return errcode.Wrap(m.code, err)
	}
	return nil
}
