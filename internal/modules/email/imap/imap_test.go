package imap

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"

	"github.com/easycraft/kleia/internal/modules/email"
)

var received = time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC)

func TestNewValidatesTheAccount(t *testing.T) {
	valid := email.Account{Host: "imap.example.test", Port: 993, Username: testUser, Password: testRef}
	cases := map[string]func(a *email.Account){
		"empty host":        func(a *email.Account) { a.Host = "" },
		"empty username":    func(a *email.Account) { a.Username = "" },
		"port zero":         func(a *email.Account) { a.Port = 0 },
		"port too high":     func(a *email.Account) { a.Port = 65536 },
		"unknown security":  func(a *email.Account) { a.Security = "plain" },
		"invalid reference": func(a *email.Account) { a.Password = "Not A Ref" },
		"empty reference":   func(a *email.Account) { a.Password = "" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			acc := valid
			mutate(&acc)
			if _, err := New(acc, &secrets{}); !errors.Is(err, email.ErrInvalidAccount) {
				t.Fatalf("err = %v, want ErrInvalidAccount", err)
			}
		})
	}
	if _, err := New(valid, nil); !errors.Is(err, email.ErrInvalidAccount) {
		t.Fatalf("nil secrets: err = %v, want ErrInvalidAccount", err)
	}
	for _, sec := range []email.Security{"", email.SecurityTLS, email.SecurityStartTLS} {
		acc := valid
		acc.Security = sec
		if _, err := New(acc, &secrets{}, WithRootCAs()); err != nil {
			t.Fatalf("security %q: %v", sec, err)
		}
	}
}

func TestListLimit(t *testing.T) {
	fs := newServer(t, modeTLS)
	for i := 1; i <= 25; i++ {
		fs.append(t, "INBOX", plainMessage(fmt.Sprintf("message %d", i), "", "hi"), false, received.Add(time.Duration(i)*time.Minute))
	}
	m, s := fs.mailbox(t)
	for _, limit := range []int{-1, email.MaxLimit + 1} {
		if _, err := m.List(context.Background(), email.Query{Limit: limit}); !errors.Is(err, email.ErrInvalidQuery) {
			t.Fatalf("limit %d: err = %v, want ErrInvalidQuery", limit, err)
		}
	}
	if s.count() != 0 {
		t.Fatalf("an invalid query read the password %d time(s)", s.count())
	}
	got, err := m.List(context.Background(), email.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != email.DefaultLimit {
		t.Fatalf("%d summaries, want %d", len(got), email.DefaultLimit)
	}
	if got[0].Subject != "message 25" || got[19].Subject != "message 6" {
		t.Fatalf("not newest first: %q ... %q", got[0].Subject, got[19].Subject)
	}
	all, err := m.List(context.Background(), email.Query{Mailbox: "INBOX", Limit: email.MaxLimit})
	if err != nil || len(all) != 25 {
		t.Fatalf("limit max: %d summaries, err %v", len(all), err)
	}
}

func TestListMailboxes(t *testing.T) {
	fs := newServer(t, modeTLS)
	if err := fs.user.Create("Archive", nil); err != nil {
		t.Fatal(err)
	}
	m, _ := fs.mailbox(t)
	empty, err := m.List(context.Background(), email.Query{})
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty inbox: %v, %v", empty, err)
	}
	fs.append(t, "Archive", plainMessage("archived", "", "old"), true, received)
	got, err := m.List(context.Background(), email.Query{Mailbox: "Archive"})
	if err != nil || len(got) != 1 || got[0].Subject != "archived" || !got[0].Seen {
		t.Fatalf("archive: %+v, %v", got, err)
	}
	msg, err := m.Get(context.Background(), got[0].ID)
	if err != nil || strings.TrimSpace(msg.Text) != "old" {
		t.Fatalf("get from archive: %+v, %v", msg, err)
	}
	_, err = m.List(context.Background(), email.Query{Mailbox: "Missing"})
	if !errors.Is(err, email.ErrInvalidQuery) {
		t.Fatalf("missing mailbox: err = %v, want ErrInvalidQuery", err)
	}
	// The text the model is told holds the sentinel and the mailbox name,
	// never what the server said.
	if want := email.ErrInvalidQuery.Error() + `: mailbox "Missing"`; err.Error() != want {
		t.Errorf("missing mailbox: %q, want %q", err, want)
	}
}

func TestDateFallsBackToInternalDate(t *testing.T) {
	fs := newServer(t, modeTLS)
	fs.append(t, "INBOX", plainMessage("undated", "", "hi"), false, received)
	m, _ := fs.mailbox(t)
	got, err := m.List(context.Background(), email.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if !got[0].Date.Equal(received) {
		t.Fatalf("date %v, want the internal date %v", got[0].Date, received)
	}
	msg, err := m.Get(context.Background(), got[0].ID)
	if err != nil || !msg.Date.Equal(received) || msg.ID != got[0].ID {
		t.Fatalf("get: %+v, %v", msg, err)
	}
}

func TestGetRefusesBadIDs(t *testing.T) {
	fs := newServer(t, modeTLS)
	fs.append(t, "INBOX", plainMessage("one", "", "hi"), false, received)
	m, s := fs.mailbox(t)
	malformed := []email.MessageID{
		"", "v1", "v2.1.1.SU5CT1g", "v1.x.1.SU5CT1g", "v1.1.x.SU5CT1g", "v1.0.1.SU5CT1g",
		"v1.1.0.SU5CT1g", "v1.1.1.!!", "v1.1.1.", "v1.1.1.SU5CT1g.extra", "v1.99999999999.1.SU5CT1g",
	}
	for _, id := range malformed {
		if _, err := m.Get(context.Background(), id); !errors.Is(err, email.ErrInvalidMessageID) {
			t.Fatalf("%q: err = %v, want ErrInvalidMessageID", id, err)
		}
	}
	if s.count() != 0 {
		t.Fatalf("a malformed ID read the password %d time(s)", s.count())
	}
	list, err := m.List(context.Background(), email.Query{})
	if err != nil {
		t.Fatal(err)
	}
	ref, err := parseID(list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	stale := ref
	stale.uidValidity++
	missing := ref
	missing.uid += 10
	gone := ref
	gone.mailbox = "Deleted"
	for name, r := range map[string]messageRef{"stale": stale, "missing UID": missing, "missing mailbox": gone} {
		if _, err := m.Get(context.Background(), r.id()); !errors.Is(err, email.ErrMessageNotFound) {
			t.Fatalf("%s: err = %v, want ErrMessageNotFound", name, err)
		}
	}
}

func TestIDRoundTrip(t *testing.T) {
	ref := messageRef{mailbox: "Work/Clients.2026", uidValidity: 7, uid: 42}
	got, err := parseID(ref.id())
	if err != nil || got != ref {
		t.Fatalf("round trip: %+v, %v", got, err)
	}
	if !strings.HasPrefix(string(ref.id()), "v1.7.42.") {
		t.Fatalf("id %q", ref.id())
	}
}

func TestPasswordIsReadOnEachCall(t *testing.T) {
	fs := newServer(t, modeTLS)
	fs.append(t, "INBOX", plainMessage("one", "", "hi"), false, received)
	m, s := fs.mailbox(t)
	list, err := m.List(context.Background(), email.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get(context.Background(), list[0].ID); err != nil {
		t.Fatal(err)
	}
	if s.count() != 2 {
		t.Fatalf("%d password reads, want 2", s.count())
	}
	s.set("changed-elsewhere")
	_, err = m.List(context.Background(), email.Query{})
	if !errors.Is(err, email.ErrAuthFailed) {
		t.Fatalf("err = %v, want ErrAuthFailed", err)
	}
	if strings.Contains(err.Error(), "changed-elsewhere") {
		t.Fatalf("the error reveals the password: %v", err)
	}
	s.err = errors.New("vault locked")
	if _, err := m.List(context.Background(), email.Query{}); err == nil || errors.Is(err, email.ErrAuthFailed) {
		t.Fatalf("secret store failure: err = %v", err)
	}
}

func TestLoginFailures(t *testing.T) {
	no := func(code imap.ResponseCode) *imap.Error {
		return &imap.Error{Type: imap.StatusResponseTypeNo, Code: code, Text: "server says " + testPassword}
	}
	cases := []struct {
		name  string
		reply *imap.Error
		want  error
	}{
		{"NO without code", no(""), email.ErrAuthFailed},
		{"AUTHENTICATIONFAILED", no(imap.ResponseCodeAuthenticationFailed), email.ErrAuthFailed},
		{"AUTHORIZATIONFAILED", no(imap.ResponseCodeAuthorizationFailed), email.ErrAuthFailed},
		{"EXPIRED", no(imap.ResponseCodeExpired), email.ErrAuthFailed},
		{"UNAVAILABLE", no(imap.ResponseCodeUnavailable), email.ErrUnreachable},
		{"other code", no(imap.ResponseCodeLimit), email.ErrUnreachable},
		{"BAD", &imap.Error{Type: imap.StatusResponseTypeBad, Text: "server says " + testPassword}, email.ErrUnreachable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fs := newServer(t, modeTLS)
			fs.loginErr.Store(c.reply)
			m, _ := fs.mailbox(t)
			_, err := m.List(context.Background(), email.Query{})
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
			if errors.Is(c.want, email.ErrUnreachable) && errors.Is(err, email.ErrAuthFailed) {
				t.Fatalf("err = %v: reported as bad credentials", err)
			}
			if strings.Contains(err.Error(), "server says") || strings.Contains(err.Error(), testPassword) {
				t.Fatalf("the error carries the server's text: %v", err)
			}
		})
	}
}

func TestSecurityModes(t *testing.T) {
	t.Run("starttls", func(t *testing.T) {
		fs := newServer(t, modeStartTLS)
		fs.account.Security = email.SecurityStartTLS
		m, _ := fs.mailbox(t)
		if _, err := m.List(context.Background(), email.Query{}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("starttls not offered", func(t *testing.T) {
		fs := newServer(t, modePlain)
		fs.account.Security = email.SecurityStartTLS
		m, _ := fs.mailbox(t)
		if _, err := m.List(context.Background(), email.Query{}); !errors.Is(err, email.ErrTLS) {
			t.Fatalf("err = %v, want ErrTLS", err)
		}
		if fs.logins.Load() != 0 {
			t.Fatal("the password was sent in plaintext")
		}
	})
	t.Run("implicit TLS against a plaintext server", func(t *testing.T) {
		fs := newServer(t, modePlain)
		m, _ := fs.mailbox(t)
		if _, err := m.List(context.Background(), email.Query{}); !errors.Is(err, email.ErrTLS) {
			t.Fatalf("err = %v, want ErrTLS", err)
		}
	})
	t.Run("untrusted", func(t *testing.T) {
		fs := newServer(t, modeTLS)
		m, err := New(fs.account, &secrets{value: testPassword}, WithRootCAs(otherCertificate(t)))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.List(context.Background(), email.Query{}); !errors.Is(err, email.ErrTLS) {
			t.Fatalf("err = %v, want ErrTLS", err)
		}
	})
	t.Run("wrong host name", func(t *testing.T) {
		fs := newServer(t, modeTLS)
		fs.account.Host = "localhost" // the certificate names 127.0.0.1 only
		m, _ := fs.mailbox(t)
		if _, err := m.List(context.Background(), email.Query{}); !errors.Is(err, email.ErrTLS) {
			t.Fatalf("err = %v, want ErrTLS", err)
		}
	})
}

func TestUnreachable(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	m, err := New(email.Account{Host: "127.0.0.1", Port: port, Username: testUser, Password: testRef}, &secrets{value: testPassword})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.List(context.Background(), email.Query{}); !errors.Is(err, email.ErrUnreachable) {
		t.Fatalf("err = %v, want ErrUnreachable", err)
	}
}

// silentServer accepts connections and never answers.
func silentServer(t *testing.T) email.Account {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = c.Close() })
		}
	}()
	return email.Account{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Username: testUser, Password: testRef}
}

func TestContextErrorsAreNotRewrapped(t *testing.T) {
	for _, sec := range []email.Security{email.SecurityTLS, email.SecurityStartTLS} {
		t.Run(string(sec)+" deadline", func(t *testing.T) {
			acc := silentServer(t)
			acc.Security = sec
			m, err := New(acc, &secrets{value: testPassword})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			_, err = m.List(ctx, email.Query{})
			assertCtxErr(t, err, context.DeadlineExceeded)
		})
		t.Run(string(sec)+" cancel", func(t *testing.T) {
			acc := silentServer(t)
			acc.Security = sec
			m, err := New(acc, &secrets{value: testPassword})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			time.AfterFunc(100*time.Millisecond, cancel)
			_, err = m.Get(ctx, messageRef{mailbox: "INBOX", uidValidity: 1, uid: 1}.id())
			assertCtxErr(t, err, context.Canceled)
		})
	}
	t.Run("cancelled before the call", func(t *testing.T) {
		fs := newServer(t, modeTLS)
		m, _ := fs.mailbox(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := m.List(ctx, email.Query{})
		assertCtxErr(t, err, context.Canceled)
	})
}

func assertCtxErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
	for _, other := range []error{email.ErrUnreachable, email.ErrTLS, email.ErrAuthFailed} {
		if errors.Is(err, other) {
			t.Fatalf("err = %v: a context error rewrapped as %v", err, other)
		}
	}
}
