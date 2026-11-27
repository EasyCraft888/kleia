// Package calhttp is the JSON REST client the calendar adapters of an
// OAuth provider share (calendar/google, calendar/graph): the shared
// restapi client, its failures classified into the calendar sentinels.
// Event contents and the API's texts are never logged.
package calhttp

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/oauth/restapi"
)

// Tokens hands out an account's access tokens (*oauth.Source).
type Tokens = restapi.Tokens

// Granted hands out the access token of a sign-in, before the account is
// saved.
type Granted = restapi.Granted

// Client is a provider's API for one account.
type Client = restapi.Client

// Request is one call of the API.
type Request = restapi.Request

// StatusError is an answer other than 2xx.
type StatusError = restapi.StatusError

// MaxResponse bounds the body of one answer.
const MaxResponse = restapi.MaxResponse

// RequestTimeout bounds one request.
const RequestTimeout = restapi.RequestTimeout

// errs are the calendar sentinels of the client's failures.
var errs = restapi.Errors{
	Token:       calendar.FromOAuth,
	Status:      Classify,
	Unreachable: calendar.ErrUnreachable,
	TLS:         calendar.ErrTLS,
	Invalid:     calendar.ErrInvalidEvent,
}

// New is a client of base, with the default HTTP client.
func New(name, base string, tokens Tokens) *Client {
	return restapi.New(name, base, tokens, errs)
}

// Classify gives a failed answer its calendar sentinel: a refused token is
// ErrAuthFailed, a missing scope ErrScopeMissing (an access denied on a
// write ErrReadOnly), any other refusal ErrReadOnly, a missing event
// ErrEventNotFound, a failed If-Match ErrEventChanged, a refused body
// ErrInvalidEvent, a busy or failing API ErrUnreachable.
func Classify(se *StatusError) error {
	switch {
	case se.Status == http.StatusUnauthorized:
		return fmt.Errorf("%w: %w", calendar.ErrAuthFailed, se)
	case restapi.ScopeMissing(se):
		return fmt.Errorf("%w: %w", calendar.ErrScopeMissing, se)
	case restapi.Busy(se):
		return fmt.Errorf("%w: %w", calendar.ErrUnreachable, se)
	case se.Status == http.StatusForbidden:
		return fmt.Errorf("%w: %w", calendar.ErrReadOnly, se)
	case se.Status == http.StatusNotFound, se.Status == http.StatusGone:
		return fmt.Errorf("%w: %w", calendar.ErrEventNotFound, se)
	case se.Status == http.StatusPreconditionFailed, se.Status == http.StatusConflict:
		return fmt.Errorf("%w: %w", calendar.ErrEventChanged, se)
	case se.Status == http.StatusBadRequest:
		return fmt.Errorf("%w: %w", calendar.ErrInvalidEvent, se)
	}
	return se
}

// ConnectError is a failed call of a connect step, after the sign-in: a
// refused token, a missing scope, a failed secure connection, an
// unreachable provider and a cancelled context stay as they are; any other
// answer (a 404, a 403 refusal, a 400…) is ErrUnreachable, never the code
// of an event.
func ConnectError(err error) error {
	for _, keep := range []error{
		calendar.ErrAuthFailed, calendar.ErrScopeMissing, calendar.ErrTLS, calendar.ErrUnreachable,
		context.Canceled, context.DeadlineExceeded,
	} {
		if errors.Is(err, keep) {
			return err
		}
	}
	return fmt.Errorf("%w: %v", calendar.ErrUnreachable, err) //nolint:errorlint // the event's sentinel is dropped
}
