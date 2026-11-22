package email_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/email"
)

func TestErrorCodeMapsTheSentinels(t *testing.T) {
	cases := []struct {
		err     error
		code    errcode.Code
		account bool // the code names the account
	}{
		{email.ErrNoAccount, errcode.EmailNoAccount, false},
		{fmt.Errorf("%w %q", email.ErrUnknownAccount, "travel"), errcode.EmailUnknownAccount, true},
		{fmt.Errorf("imap: %w", email.ErrAuthFailed), errcode.EmailAuthFailed, true},
		{fmt.Errorf("imap: %w", email.ErrUnreachable), errcode.EmailUnreachable, true},
		{fmt.Errorf("imap: %w", email.ErrTLS), errcode.EmailTLS, true},
		{fmt.Errorf("imap: %w", email.ErrMessageNotFound), errcode.EmailMessageNotFound, false},
		{fmt.Errorf("imap: %w", email.ErrInvalidMessageID), errcode.EmailInvalidMessageID, false},
		{email.ErrInvalidRef, errcode.EmailInvalidMessageID, false},
		{fmt.Errorf("oauth: %w", email.ErrSignInDenied), errcode.EmailSignInDenied, true},
		{email.ErrSignInTimeout, errcode.EmailSignInTimeout, true},
		{fmt.Errorf("gmail: %w", email.ErrSendNotGranted), errcode.EmailSendNotGranted, true},
		{fmt.Errorf("mailapp: %w", email.ErrAutomationDenied), errcode.EmailAutomationDenied, true},
		{email.ErrAppUnavailable, errcode.EmailAppUnavailable, true},
		{fmt.Errorf("mailapp: %w", email.ErrAppAccountMissing), errcode.EmailAppAccountMissing, true},
	}
	for _, c := range cases {
		got := email.ErrorCode("work", c.err)
		if got == nil || got.Code != c.code {
			t.Errorf("ErrorCode(%v) = %v, want %s", c.err, got, c.code)
			continue
		}
		if name := got.Params["account"]; (name == "work") != c.account {
			t.Errorf("ErrorCode(%v) names the account %q", c.err, name)
		}
		if !errors.Is(got, c.err) {
			t.Errorf("ErrorCode(%v) lost its cause", c.err)
		}
	}
}

func TestErrorCodeLeavesOtherErrorsUncoded(t *testing.T) {
	for _, err := range []error{nil, context.Canceled, email.ErrInvalidQuery, errors.New("other")} {
		if got := email.ErrorCode("work", err); got != nil {
			t.Errorf("ErrorCode(%v) = %v, want nil", err, got)
		}
	}
}
