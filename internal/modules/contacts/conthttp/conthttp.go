// Package conthttp is the JSON REST client the contacts adapters of an
// OAuth provider share (contacts/google, contacts/graph): the shared
// restapi client, its failures classified into the contacts sentinels.
// Contact contents and the API's texts are never logged.
package conthttp

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/oauth/restapi"
)

// errs are the contacts sentinels of the client's failures.
var errs = restapi.Errors{
	Token:       contacts.FromOAuth,
	Status:      Classify,
	Unreachable: contacts.ErrUnreachable,
	TLS:         contacts.ErrTLS,
	Invalid:     contacts.ErrInvalidContact,
}

// New is a client of base, with the default HTTP client.
func New(name, base string, tokens restapi.Tokens) *restapi.Client {
	return restapi.New(name, base, tokens, errs)
}

// failedPrecondition is Google's status of a write whose etag is stale.
const failedPrecondition = "FAILED_PRECONDITION"

// invalidID is Graph's code of an id it cannot read: a read of it finds
// no contact.
const invalidID = "ErrorInvalidIdMalformed"

// Classify gives a failed answer its contacts sentinel: a refused token is
// ErrAuthFailed, a missing scope ErrScopeMissing (an access denied on a
// write ErrReadOnly), any other refusal ErrReadOnly, a missing contact
// ErrContactNotFound (as is a read of a malformed id), a failed If-Match or a stale etag ErrContactChanged,
// a refused body ErrInvalidContact, a busy or failing API ErrUnreachable.
func Classify(se *restapi.StatusError) error {
	switch {
	case se.Status == http.StatusUnauthorized:
		return fmt.Errorf("%w: %w", contacts.ErrAuthFailed, se)
	case restapi.ScopeMissing(se):
		return fmt.Errorf("%w: %w", contacts.ErrScopeMissing, se)
	case restapi.Busy(se):
		return fmt.Errorf("%w: %w", contacts.ErrUnreachable, se)
	case se.Status == http.StatusForbidden:
		return fmt.Errorf("%w: %w", contacts.ErrReadOnly, se)
	case se.Status == http.StatusNotFound, se.Status == http.StatusGone,
		se.Status == http.StatusBadRequest && !se.Write && se.Code == invalidID:
		return fmt.Errorf("%w: %w", contacts.ErrContactNotFound, se)
	case se.Status == http.StatusPreconditionFailed, se.Status == http.StatusConflict,
		se.Status == http.StatusBadRequest && se.Code == failedPrecondition:
		return fmt.Errorf("%w: %w", contacts.ErrContactChanged, se)
	case se.Status == http.StatusBadRequest:
		return fmt.Errorf("%w: %w", contacts.ErrInvalidContact, se)
	}
	return se
}

// ConnectError is a failed call of a connect step, after the sign-in: a
// refused token, a missing scope, a failed secure connection, an
// unreachable provider and a cancelled context stay as they are; any other
// answer (a 404, a 403 refusal, a 400…) is ErrUnreachable, never the code
// of a contact.
func ConnectError(err error) error {
	for _, keep := range []error{
		contacts.ErrAuthFailed, contacts.ErrScopeMissing, contacts.ErrTLS, contacts.ErrUnreachable,
		context.Canceled, context.DeadlineExceeded,
	} {
		if errors.Is(err, keep) {
			return err
		}
	}
	return fmt.Errorf("%w: %v", contacts.ErrUnreachable, err) //nolint:errorlint // the contact's sentinel is dropped
}
