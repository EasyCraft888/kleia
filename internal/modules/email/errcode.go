package email

import (
	"errors"

	"github.com/easycraft/kleia/internal/errcode"
)

// ErrorCode gives an error of the email use cases or ports the code that
// crosses to the interface, naming the account it concerns where the code
// takes one. It returns nil for an error without an email code (a cancelled
// context, an invalid query...): the caller classifies it as any other.
func ErrorCode(account string, err error) *errcode.Error {
	if coded := attachmentCode(err); coded != nil {
		return coded
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrAttachmentsUnsupported):
		return errcode.Wrap(errcode.EmailAttachmentsUnsupported, err, "account", account)
	case errors.Is(err, ErrNoAccount):
		return errcode.Wrap(errcode.EmailNoAccount, err)
	case errors.Is(err, ErrUnknownAccount):
		return errcode.Wrap(errcode.EmailUnknownAccount, err, "account", account)
	case errors.Is(err, ErrAuthFailed):
		return errcode.Wrap(errcode.EmailAuthFailed, err, "account", account)
	case errors.Is(err, ErrSignInDenied):
		return errcode.Wrap(errcode.EmailSignInDenied, err, "account", account)
	case errors.Is(err, ErrSignInTimeout):
		return errcode.Wrap(errcode.EmailSignInTimeout, err, "account", account)
	case errors.Is(err, ErrAutomationDenied):
		return errcode.Wrap(errcode.EmailAutomationDenied, err, "account", account)
	case errors.Is(err, ErrAppUnavailable):
		return errcode.Wrap(errcode.EmailAppUnavailable, err, "account", account)
	case errors.Is(err, ErrAppAccountMissing):
		return errcode.Wrap(errcode.EmailAppAccountMissing, err, "account", account)
	case errors.Is(err, ErrSendNotGranted):
		return errcode.Wrap(errcode.EmailSendNotGranted, err, "account", account)
	case errors.Is(err, ErrTLS):
		return errcode.Wrap(errcode.EmailTLS, err, "account", account)
	case errors.Is(err, ErrUnreachable):
		return errcode.Wrap(errcode.EmailUnreachable, err, "account", account)
	case errors.Is(err, ErrMessageNotFound):
		return errcode.Wrap(errcode.EmailMessageNotFound, err)
	case errors.Is(err, ErrInvalidMessageID), errors.Is(err, ErrInvalidRef):
		return errcode.Wrap(errcode.EmailInvalidMessageID, err)
	}
	return nil
}
