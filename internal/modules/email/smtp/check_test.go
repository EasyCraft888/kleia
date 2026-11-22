package smtp_test

import (
	"context"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/smtp"
)

// TestCheck: the connection test authenticates, over implicit TLS or
// STARTTLS, and never starts a message.
func TestCheck(t *testing.T) {
	for _, c := range []struct {
		mode     serverMode
		security email.Security
	}{{modeTLS, email.SecurityTLS}, {modeStartTLS, email.SecurityStartTLS}} {
		t.Run(string(c.security), func(t *testing.T) {
			fs := newServer(t, c.mode)
			if err := newSender(t, fs, c.security).Check(context.Background()); err != nil {
				t.Fatal(err)
			}
			if auths, mails, datas := fs.counts(); auths != 1 || mails != 0 || datas != 0 {
				t.Errorf("%d AUTH, %d MAIL, %d DATA", auths, mails, datas)
			}
		})
	}
}

func TestCheckFailures(t *testing.T) {
	t.Run("bad credentials", func(t *testing.T) {
		fs := newServer(t, modeTLS)
		acc := fs.account(email.SecurityTLS)
		acc.Username = "mallory"
		s, err := smtp.New(acc, secrets{}, smtp.WithRootCAs(fs.root))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Check(context.Background()); !errors.Is(err, email.ErrAuthFailed) {
			t.Fatalf("err = %v, want ErrAuthFailed", err)
		}
	})
	t.Run("starttls not offered", func(t *testing.T) {
		fs := newServer(t, modePlain)
		if err := newSender(t, fs, email.SecurityStartTLS).Check(context.Background()); !errors.Is(err, email.ErrTLS) {
			t.Fatalf("err = %v, want ErrTLS", err)
		}
		if auths, _, _ := fs.counts(); auths != 0 {
			t.Errorf("%d AUTH in plaintext", auths)
		}
	})
	t.Run("password unreadable", func(t *testing.T) {
		fs := newServer(t, modeTLS)
		acc := fs.account(email.SecurityTLS)
		acc.Password = "module/email/accounts/other/password"
		s, err := smtp.New(acc, secrets{}, smtp.WithRootCAs(fs.root))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Check(context.Background()); err == nil {
			t.Fatal("checked without a password")
		}
	})
}
