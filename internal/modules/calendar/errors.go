package calendar

import (
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/oauth"
)

// Errors of the port and of the connect step (ADR 0080). The adapters
// wrap them; ErrorCode gives each its code.
var (
	// ErrUnknownAccount: no such calendar account, nor connected email
	// account, or a stamp that no longer matches.
	ErrUnknownAccount = errors.New("calendar: unknown account")
	// ErrInvalidAccount: the account's configuration cannot be used.
	ErrInvalidAccount = errors.New("calendar: invalid account")
	// ErrAccountMismatch: the sign-in came back with another address.
	ErrAccountMismatch = errors.New("calendar: the sign-in came back with another account")
	// ErrScopeMissing: the sign-in did not grant the calendar.
	ErrScopeMissing = errors.New("calendar: the calendar was not granted")
	// ErrAccountIDTaken: another calendar account holds the id.
	ErrAccountIDTaken = errors.New("calendar: the account id is taken")
	// ErrSignInDenied: the user refused the sign-in.
	ErrSignInDenied = errors.New("calendar: the sign-in was refused")
	// ErrSignInTimeout: the sign-in did not complete in time.
	ErrSignInTimeout = errors.New("calendar: the sign-in did not complete in time")
	// ErrNoClient: the build carries no OAuth client of Kleia's own for
	// the provider (ADR 0042).
	ErrNoClient = fmt.Errorf("%w: the build carries no OAuth client for this provider", ErrInvalidAccount)
	// ErrAuthFailed: the provider refused the credentials.
	ErrAuthFailed = errors.New("calendar: authentication failed")
	// ErrUnreachable: the provider failed or did not answer.
	ErrUnreachable = errors.New("calendar: the provider is unreachable")
	// ErrTLS: the secure connection failed.
	ErrTLS = errors.New("calendar: secure connection failed")
	// ErrEventNotFound: the event does not exist (any more), or its id is
	// not one of the adapter's.
	ErrEventNotFound = errors.New("calendar: event not found")
	// ErrEventChanged: the event changed since its version was read.
	ErrEventChanged = errors.New("calendar: the event changed since it was read")
	// ErrReadOnly: the calendar, or the kind, cannot be written.
	ErrReadOnly = errors.New("calendar: the calendar is read-only")
	// ErrInvalidEvent: a draft or a patch the provider cannot take.
	ErrInvalidEvent = errors.New("calendar: invalid event")

	// ErrAutomationDenied: the OS, or the app, refuses Kleia the control
	// of the calendar app (ADR 0029, ADR 0080 § Installed apps).
	ErrAutomationDenied = errors.New("calendar: the control of the calendar app was refused")
	// ErrAppUnavailable: the calendar app is not available on this
	// computer.
	ErrAppUnavailable = errors.New("calendar: the calendar app is not available")
	// ErrAppAccountMissing: the calendar app no longer holds the account.
	ErrAppAccountMissing = errors.New("calendar: the calendar app no longer holds the account")
	// ErrTLSRequired: a CalDAV URL, or a redirection, that is not HTTPS.
	ErrTLSRequired = errors.New("calendar: the server must be reached over HTTPS")
	// ErrPathNotAllowed: an .ics path outside the allowed folders, or in a
	// protected zone.
	ErrPathNotAllowed = errors.New("calendar: the path is not in an allowed folder")
	// ErrDiscoveryFailed: the CalDAV discovery found no calendar at the
	// address, or only on a host that is neither the one typed nor one of
	// its subdomains, where the password is never sent.
	ErrDiscoveryFailed = fmt.Errorf("%w: no CalDAV calendar found at this address", ErrInvalidAccount)
)

// Errors of the use cases and the tools (E29-5).
var (
	// ErrNoAccount: no calendar account is turned on.
	ErrNoAccount = errors.New("calendar: no calendar is turned on")
	// ErrAccountRequired: several accounts are turned on and a write names
	// none.
	ErrAccountRequired = errors.New("calendar: name the account")
	// ErrInvalidQuery: a window, a time, a limit or a calendar the use
	// cases refuse; its text, the module's own, says why.
	ErrInvalidQuery = errors.New("calendar: invalid request")
)

// FromOAuth gives an error of the oauth package the calendar sentinel of
// its kind (ADR 0080, § The OAuth package); any other error is returned as
// it is.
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

// ErrorCode gives an error of the port or of the connect step the code
// that crosses to the interface, naming the account it concerns. It
// returns nil for an error without a calendar code (a cancelled context,
// an invalid event…): the caller classifies it as any other.
func ErrorCode(account string, err error) *errcode.Error {
	err = FromOAuth(err)
	// Specific errors wrapping ErrInvalidAccount come before it.
	for _, m := range []struct {
		err     error
		code    errcode.Code
		account bool
	}{
		{ErrUnknownAccount, errcode.CalendarUnknownAccount, true},
		{ErrNoClient, errcode.CalendarNoClient, true},
		{ErrDiscoveryFailed, errcode.CalendarDiscoveryFailed, true},
		{ErrInvalidAccount, errcode.CalendarInvalidAccount, true},
		{ErrAccountMismatch, errcode.CalendarAccountMismatch, true},
		{ErrScopeMissing, errcode.CalendarScopeMissing, true},
		{ErrAccountIDTaken, errcode.CalendarAccountIDTaken, true},
		{ErrSignInDenied, errcode.CalendarSignInDenied, true},
		{ErrSignInTimeout, errcode.CalendarSignInTimeout, true},
		{ErrAuthFailed, errcode.CalendarAuthFailed, true},
		{ErrTLS, errcode.CalendarTLS, true},
		{ErrUnreachable, errcode.CalendarUnreachable, true},
		{ErrEventNotFound, errcode.CalendarEventNotFound, false},
		{ErrEventChanged, errcode.CalendarEventChanged, false},
		{ErrReadOnly, errcode.CalendarReadOnly, true},
		{ErrNoAccount, errcode.CalendarNoAccount, false},
		{ErrAutomationDenied, errcode.CalendarAutomationDenied, true},
		{ErrAppUnavailable, errcode.CalendarAppUnavailable, true},
		{ErrAppAccountMissing, errcode.CalendarAppAccountMissing, true},
		{ErrTLSRequired, errcode.CalendarTLSRequired, true},
		{ErrPathNotAllowed, errcode.CalendarPathNotAllowed, true},
	} {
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
