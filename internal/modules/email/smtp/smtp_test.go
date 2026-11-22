package smtp_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-message/mail"
	gosmtp "github.com/emersion/go-smtp"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/smtp"
)

var sentAt = time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC)

func newSender(t *testing.T, fs *fakeServer, security email.Security, opts ...smtp.Option) *smtp.Sender {
	t.Helper()
	opts = append([]smtp.Option{smtp.WithRootCAs(fs.root), smtp.WithClock(func() time.Time { return sentAt })}, opts...)
	s, err := smtp.New(fs.account(security), secrets{}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func draft() email.Draft {
	return email.Draft{
		From:    email.Address{Email: testAddress},
		To:      []email.Address{{Email: "bob@example.test"}},
		Cc:      []email.Address{{Email: "carol@example.test"}, {Email: "BOB@example.test"}},
		Bcc:     []email.Address{{Email: "dave@example.test"}, {Email: "carol@example.test"}},
		Subject: "Lunch at the café",
		Text:    "Hello Bob,\nSee you at the café — Alice",
	}
}

func parse(t *testing.T, data []byte) (*mail.Reader, string) {
	t.Helper()
	r, err := mail.CreateReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("not a message: %v", err)
	}
	part, err := r.NextPart()
	if err != nil {
		t.Fatalf("no text: %v", err)
	}
	body, err := io.ReadAll(part.Body)
	if err != nil {
		t.Fatal(err)
	}
	// The transfer ends the data with a line break.
	return r, strings.TrimSuffix(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n")
}

func TestSendOverImplicitTLS(t *testing.T) {
	fs := newServer(t, modeTLS)
	receipt, err := newSender(t, fs, email.SecurityTLS).Send(context.Background(), draft())
	if err != nil {
		t.Fatal(err)
	}
	msgs := fs.messages()
	if len(msgs) != 1 {
		t.Fatalf("%d messages received", len(msgs))
	}
	d := msgs[0]
	// The envelope: the account's address, To+Cc+Bcc each once.
	if d.from != testAddress {
		t.Errorf("MAIL FROM %q", d.from)
	}
	if want := []string{"bob@example.test", "carol@example.test", "dave@example.test"}; !slices.Equal(d.rcpt, want) {
		t.Errorf("RCPT TO %v, want %v", d.rcpt, want)
	}

	r, text := parse(t, d.data)
	h := r.Header
	if subject, _ := h.Subject(); subject != "Lunch at the café" {
		t.Errorf("subject %q", subject)
	}
	if raw := h.Get("Subject"); !strings.HasPrefix(raw, "=?utf-8?") {
		t.Errorf("non-ASCII subject not RFC 2047 encoded: %q", raw)
	}
	if date, err := h.Date(); err != nil || !date.Equal(sentAt) {
		t.Errorf("date %v (%v), want the injected clock %v", date, err, sentAt)
	}
	if h.Has("Bcc") || strings.Contains(string(d.data), "dave@") {
		t.Error("the blind copy appears in the message")
	}
	if h.Get("MIME-Version") != "1.0" || h.Get("Content-Transfer-Encoding") != "quoted-printable" {
		t.Errorf("headers %v", h.Header)
	}
	if mt, params, _ := h.ContentType(); mt != "text/plain" || params["charset"] != "utf-8" {
		t.Errorf("content type %q %v", mt, params)
	}
	if text != "Hello Bob,\nSee you at the café — Alice" {
		t.Errorf("text %q", text)
	}
	// The Message-ID: random hex at the domain of the sender, never the
	// host name.
	if !regexp.MustCompile(`^<[0-9a-f]{32}@work\.test>$`).MatchString(receipt.MessageIDHeader) {
		t.Errorf("Message-ID %q", receipt.MessageIDHeader)
	}
	if got := strings.TrimSpace(h.Get("Message-Id")); got != receipt.MessageIDHeader {
		t.Errorf("header Message-ID %q, receipt %q", got, receipt.MessageIDHeader)
	}
}

func TestMessageIDsDiffer(t *testing.T) {
	fs := newServer(t, modeTLS)
	s := newSender(t, fs, email.SecurityTLS)
	a, errA := s.Send(context.Background(), draft())
	b, errB := s.Send(context.Background(), draft())
	if errA != nil || errB != nil || a.MessageIDHeader == b.MessageIDHeader {
		t.Errorf("ids %q and %q (%v, %v)", a.MessageIDHeader, b.MessageIDHeader, errA, errB)
	}
}

func TestSendOverSTARTTLS(t *testing.T) {
	fs := newServer(t, modeStartTLS)
	if _, err := newSender(t, fs, email.SecurityStartTLS).Send(context.Background(), draft()); err != nil {
		t.Fatal(err)
	}
	if n := len(fs.messages()); n != 1 {
		t.Errorf("%d messages received", n)
	}
}

func TestMissingSTARTTLSNeverAuthenticates(t *testing.T) {
	fs := newServer(t, modePlain)
	_, err := newSender(t, fs, email.SecurityStartTLS).Send(context.Background(), draft())
	if !errors.Is(err, email.ErrTLS) {
		t.Fatalf("err = %v, want ErrTLS", err)
	}
	if auths, mails, _ := fs.counts(); auths != 0 || mails != 0 {
		t.Errorf("%d AUTH and %d MAIL in plaintext", auths, mails)
	}
}

func TestUntrustedCertificate(t *testing.T) {
	for _, security := range []email.Security{email.SecurityTLS, email.SecurityStartTLS} {
		t.Run(string(security), func(t *testing.T) {
			mode := modeTLS
			if security == email.SecurityStartTLS {
				mode = modeStartTLS
			}
			fs := newServer(t, mode)
			s, err := smtp.New(fs.account(security), secrets{}) // the system roots only
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Send(context.Background(), draft()); !errors.Is(err, email.ErrTLS) {
				t.Fatalf("err = %v, want ErrTLS", err)
			}
			if auths, _, _ := fs.counts(); auths != 0 {
				t.Errorf("%d AUTH over an untrusted connection", auths)
			}
		})
	}
}

func TestBadCredentials(t *testing.T) {
	fs := newServer(t, modeTLS)
	acc := fs.account(email.SecurityTLS)
	acc.Username = "mallory"
	s, err := smtp.New(acc, secrets{}, smtp.WithRootCAs(fs.root))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(context.Background(), draft()); !errors.Is(err, email.ErrAuthFailed) {
		t.Fatalf("err = %v, want ErrAuthFailed", err)
	}
	if _, mails, _ := fs.counts(); mails != 0 {
		t.Errorf("%d MAIL after a failed AUTH", mails)
	}
}

func TestRefusedRecipientSendsNothing(t *testing.T) {
	fs := newServer(t, modeTLS)
	fs.refused["carol@example.test"] = true
	_, err := newSender(t, fs, email.SecurityTLS).Send(context.Background(), draft())
	if !errors.Is(err, email.ErrSendRefused) {
		t.Fatalf("err = %v, want ErrSendRefused", err)
	}
	if strings.Contains(err.Error(), "secret server text") {
		t.Errorf("the server's text is kept: %v", err)
	}
	if _, _, datas := fs.counts(); datas != 0 || len(fs.messages()) != 0 {
		t.Errorf("DATA sent %d times after a refused recipient", datas)
	}
}

func TestInvalidDrafts(t *testing.T) {
	cases := map[string]func(*email.Draft){
		"line break in the subject": func(d *email.Draft) { d.Subject = "Hi\r\nBcc: eve@example.test" },
		"line break in a name":      func(d *email.Draft) { d.To[0].Name = "Bob\nX-Evil: 1" },
		"line break in an address":  func(d *email.Draft) { d.To[0].Email = "bob@example.test\r\nRCPT TO:<eve@x.test>" },
		"not an address":            func(d *email.Draft) { d.Cc[0].Email = "carol" },
		"no recipient":              func(d *email.Draft) { d.To, d.Cc, d.Bcc = nil, nil, nil },
		// A line break in an id of the threading never reaches compose.
		"line break in In-Reply-To": func(d *email.Draft) { d.InReplyTo = "<a@x.test>\r\nBcc: <eve@evil.test>" },
		"line break in References": func(d *email.Draft) {
			d.InReplyTo, d.References = "<a@x.test>", []string{"<a@x.test>", "<b@x.test>\r\nX-Evil: 1"}
		},
		"not a message id": func(d *email.Draft) { d.InReplyTo = "a@x.test" },
	}
	fs := newServer(t, modeTLS)
	s := newSender(t, fs, email.SecurityTLS)
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			d := draft()
			edit(&d)
			if _, err := s.Send(context.Background(), d); !errors.Is(err, email.ErrInvalidDraft) {
				t.Errorf("err = %v, want ErrInvalidDraft", err)
			}
		})
	}
	if auths, _, _ := fs.counts(); auths != 0 {
		t.Errorf("connected %d times for invalid drafts", auths)
	}
}

// TestAnotherSenderIsAnInternalError: From is filled by the caller from the
// account; a mismatch is not the model's mistake, so not ErrInvalidDraft.
func TestAnotherSenderIsAnInternalError(t *testing.T) {
	fs := newServer(t, modeTLS)
	d := draft()
	d.From.Email = "ceo@work.test"
	_, err := newSender(t, fs, email.SecurityTLS).Send(context.Background(), d)
	if err == nil || errors.Is(err, email.ErrInvalidDraft) {
		t.Errorf("err = %v, want a plain error", err)
	}
	if auths, _, _ := fs.counts(); auths != 0 {
		t.Errorf("connected %d times for another sender", auths)
	}
}

func TestSendFailures(t *testing.T) {
	fs := newServer(t, modeTLS)

	t.Run("password unreadable", func(t *testing.T) {
		s, err := smtp.New(fs.account(email.SecurityTLS), secrets{err: errors.New("locked")}, smtp.WithRootCAs(fs.root))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Send(context.Background(), draft()); err == nil || !strings.Contains(err.Error(), "password") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("unreachable", func(t *testing.T) {
		acc := fs.account(email.SecurityTLS)
		acc.Port = closedPort(t)
		s, err := smtp.New(acc, secrets{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Send(context.Background(), draft()); !errors.Is(err, email.ErrUnreachable) {
			t.Errorf("err = %v, want ErrUnreachable", err)
		}
	})
	t.Run("deadline", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()
		_, err := newSender(t, fs, email.SecurityTLS).Send(ctx, draft())
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v, want the deadline", err)
		}
	})
}

func TestServerRefusals(t *testing.T) {
	temporary := &gosmtp.SMTPError{Code: 451, Message: "secret server text"}
	cases := []struct {
		name string
		set  func(*fakeServer)
		want error
	}{
		{"MAIL refused", func(fs *fakeServer) { fs.mailErr = temporary }, email.ErrSendRefused},
		{"DATA refused", func(fs *fakeServer) { fs.dataErr = temporary }, email.ErrSendRefused},
		{"AUTH unavailable", func(fs *fakeServer) {
			fs.authErr = &gosmtp.SMTPError{Code: 454, EnhancedCode: gosmtp.EnhancedCode{4, 7, 0}, Message: "try later"}
		}, email.ErrUnreachable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fs := newServer(t, modeTLS)
			c.set(fs)
			_, err := newSender(t, fs, email.SecurityTLS).Send(context.Background(), draft())
			if !errors.Is(err, c.want) || strings.Contains(err.Error(), "secret server text") {
				t.Errorf("err = %v, want %v without the server's text", err, c.want)
			}
		})
	}
}

func TestCancelWhileWaitingForTheServer(t *testing.T) {
	fs := newServer(t, modeTLS)
	fs.hold = make(chan struct{})
	defer close(fs.hold)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for {
			if _, _, datas := fs.counts(); datas > 0 {
				cancel()
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	_, err := newSender(t, fs, email.SecurityTLS).Send(ctx, draft())
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want the cancellation", err)
	}
}

func TestUTF8Addresses(t *testing.T) {
	d := draft()
	d.To = []email.Address{{Email: "zoé@example.test"}}

	fs := newServer(t, modeTLS, func(s *gosmtp.Server) { s.EnableSMTPUTF8 = true })
	if _, err := newSender(t, fs, email.SecurityTLS).Send(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	if msgs := fs.messages(); len(msgs) != 1 || !slices.Contains(msgs[0].rcpt, "zoé@example.test") {
		t.Errorf("received %+v", msgs)
	}

	// A server without SMTPUTF8 is never sent a non-ASCII address.
	plain := newServer(t, modeTLS)
	if _, err := newSender(t, plain, email.SecurityTLS).Send(context.Background(), d); !errors.Is(err, email.ErrSendRefused) {
		t.Errorf("err = %v, want ErrSendRefused", err)
	}
	if _, mails, _ := plain.counts(); mails != 0 {
		t.Errorf("%d MAIL sent", mails)
	}
}

func TestNewChecksTheAccount(t *testing.T) {
	fs := newServer(t, modeTLS)
	cases := map[string]func(*email.Account){
		"no host":          func(a *email.Account) { a.Host = "" },
		"no username":      func(a *email.Account) { a.Username = "" },
		"port":             func(a *email.Account) { a.Port = 0 },
		"security":         func(a *email.Account) { a.Security = "plain" },
		"password ref":     func(a *email.Account) { a.Password = "" },
		"no address":       func(a *email.Account) { a.Address = "" },
		"named address":    func(a *email.Account) { a.Address = "Alice <alice@work.test>" },
		"address, no host": func(a *email.Account) { a.Address = "alice@" },
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			acc := fs.account(email.SecurityTLS)
			edit(&acc)
			if _, err := smtp.New(acc, secrets{}); !errors.Is(err, email.ErrInvalidAccount) {
				t.Errorf("err = %v, want ErrInvalidAccount", err)
			}
		})
	}
	if _, err := smtp.New(fs.account(email.SecurityTLS), nil); !errors.Is(err, email.ErrInvalidAccount) {
		t.Errorf("no secret store: err = %v", err)
	}
	acc := fs.account("")
	if _, err := smtp.New(acc, secrets{}, smtp.WithRootCAs(nil), smtp.WithClock(nil)); err != nil {
		t.Errorf("empty security means TLS: %v", err)
	}
}

// closedPort is a loopback port nothing listens on.
func closedPort(t *testing.T) int {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener address %v", ln.Addr())
	}
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return addr.Port
}
