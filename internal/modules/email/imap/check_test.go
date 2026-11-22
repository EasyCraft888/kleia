package imap

import (
	"context"
	"errors"
	"testing"

	"github.com/emersion/go-imap/v2"

	"github.com/easycraft/kleia/internal/modules/email"
)

// TestCheck: the connection test logs in and examines the inbox, over
// implicit TLS or STARTTLS, and changes nothing on the server.
func TestCheck(t *testing.T) {
	for _, c := range []struct {
		name     string
		mode     serverMode
		security email.Security
	}{
		{"tls", modeTLS, email.SecurityTLS},
		{"starttls", modeStartTLS, email.SecurityStartTLS},
	} {
		t.Run(c.name, func(t *testing.T) {
			fs := newServer(t, c.mode)
			fs.account.Security = c.security
			m, _ := fs.mailbox(t)
			if err := m.Check(context.Background()); err != nil {
				t.Fatal(err)
			}
			if fs.logins.Load() != 1 {
				t.Errorf("%d logins", fs.logins.Load())
			}
			if got := fs.recorded(); len(got) != 0 {
				t.Errorf("the check changed the server: %v", got)
			}
		})
	}
}

func TestCheckFailures(t *testing.T) {
	t.Run("bad credentials", func(t *testing.T) {
		fs := newServer(t, modeTLS)
		fs.loginErr.Store(&imap.Error{Type: imap.StatusResponseTypeNo})
		m, _ := fs.mailbox(t)
		if err := m.Check(context.Background()); !errors.Is(err, email.ErrAuthFailed) {
			t.Fatalf("err = %v, want ErrAuthFailed", err)
		}
	})
	t.Run("starttls not offered", func(t *testing.T) {
		fs := newServer(t, modePlain)
		fs.account.Security = email.SecurityStartTLS
		m, _ := fs.mailbox(t)
		if err := m.Check(context.Background()); !errors.Is(err, email.ErrTLS) {
			t.Fatalf("err = %v, want ErrTLS", err)
		}
		if fs.logins.Load() != 0 {
			t.Fatal("the password was sent in plaintext")
		}
	})
}
