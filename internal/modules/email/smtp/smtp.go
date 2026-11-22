// Package smtp is the SMTP adapter of the email.Sender port (ADR 0013).
//
// Every Send opens its own connection, encrypted by implicit TLS or by
// STARTTLS, never in plaintext, authenticates with AUTH PLAIN and the
// password read from the secret store for that call, sends one text/plain
// UTF-8 message, and quits. A recipient the server refuses stops the whole
// email before DATA: all or nothing. Send never retries: SMTP is not
// idempotent. Subjects, bodies and server texts are never logged.
package smtp

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-sasl"
	gosmtp "github.com/emersion/go-smtp"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/compose"
	"github.com/easycraft/kleia/internal/ports"
)

// Sender sends from one SMTP account. It holds no connection between calls.
type Sender struct {
	acc     email.Account
	secrets ports.Secrets
	roots   []*x509.Certificate
	now     func() time.Time
}

var _ email.Sender = (*Sender)(nil)

// Option configures a Sender.
type Option func(*Sender)

// WithRootCAs trusts certs as roots in addition to the system roots.
// Certificate verification is never skipped.
func WithRootCAs(certs ...*x509.Certificate) Option {
	return func(s *Sender) {
		for _, c := range certs {
			if c != nil {
				s.roots = append(s.roots, c)
			}
		}
	}
}

// WithClock sets the clock that dates the messages.
func WithClock(now func() time.Time) Option {
	return func(s *Sender) {
		if now != nil {
			s.now = now
		}
	}
}

// New checks the account and returns its sender. It does not connect.
func New(acc email.Account, secrets ports.Secrets, opts ...Option) (*Sender, error) {
	if acc.Security == "" {
		acc.Security = email.SecurityTLS
	}
	if err := validAccount(acc); err != nil {
		return nil, err
	}
	if secrets == nil {
		return nil, fmt.Errorf("%w: no secret store", email.ErrInvalidAccount)
	}
	s := &Sender{acc: acc, secrets: secrets, now: time.Now}
	for _, opt := range opts {
		opt(s)
	}
	return s, nil
}

func validAccount(acc email.Account) error {
	switch {
	case acc.Host == "":
		return fmt.Errorf("%w: empty host", email.ErrInvalidAccount)
	case acc.Username == "":
		return fmt.Errorf("%w: empty username", email.ErrInvalidAccount)
	case acc.Port < 1 || acc.Port > 65535:
		return fmt.Errorf("%w: port %d out of range", email.ErrInvalidAccount, acc.Port)
	case acc.Security != email.SecurityTLS && acc.Security != email.SecurityStartTLS:
		return fmt.Errorf("%w: unknown security %q", email.ErrInvalidAccount, acc.Security)
	case !acc.Password.Valid():
		return fmt.Errorf("%w: invalid password reference", email.ErrInvalidAccount)
	case !plainAddress(acc.Address):
		return fmt.Errorf("%w: invalid address", email.ErrInvalidAccount)
	}
	return nil
}

// plainAddress tells whether s is a bare address, local@domain.
func plainAddress(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Name == "" && a.Address == s && domain(s) != ""
}

// domain is the part of an address after its last "@".
func domain(address string) string {
	i := strings.LastIndexByte(address, '@')
	if i < 0 {
		return ""
	}
	return address[i+1:]
}

// Send implements email.Sender. Nothing is sent when a recipient is
// refused: DATA only starts once every RCPT is accepted.
func (s *Sender) Send(ctx context.Context, d email.Draft) (email.Receipt, error) {
	rcpt, err := s.check(d)
	if err != nil {
		return email.Receipt{}, err
	}
	msg, err := compose.Render(d, s.now())
	if err != nil {
		return email.Receipt{}, fmt.Errorf("smtp: %w", err)
	}
	password, err := s.secrets.Get(ctx, s.acc.Password)
	if err != nil {
		return email.Receipt{}, fmt.Errorf("email: read the account password: %w", err)
	}
	c, err := s.connect(ctx)
	if err != nil {
		return email.Receipt{}, err
	}
	defer func() { _ = c.Close() }()

	if err := c.Auth(sasl.NewPlainClient("", s.acc.Username, password)); err != nil {
		return email.Receipt{}, authFailure(ctx, err)
	}
	if err := s.transfer(ctx, c, rcpt, msg.Sent); err != nil {
		return email.Receipt{}, err
	}
	_ = c.Quit() // the message is accepted: the end of the session is not an error
	return email.Receipt{MessageIDHeader: msg.MessageIDHeader, Copy: msg.Copy}, nil
}

// check validates the draft and returns its envelope. The sender is the
// account's address, whatever the draft says.
func (s *Sender) check(d email.Draft) ([]string, error) {
	if !strings.EqualFold(d.From.Email, s.acc.Address) {
		// The caller fills From from the account: a mismatch is a bug of the
		// caller, not a draft the model could fix.
		return nil, errors.New("email: the sender is not the account's address")
	}
	if strings.ContainsAny(d.Subject, "\r\n") || strings.ContainsAny(d.From.Name, "\r\n") {
		return nil, fmt.Errorf("%w: line break in a header", email.ErrInvalidDraft)
	}
	// The threading is checked by package email; a line break in an id
	// would still inject a header, so it is checked again here.
	if (d.InReplyTo != "" && !email.ValidMessageID(d.InReplyTo)) || slices.ContainsFunc(d.References, invalidID) {
		return nil, fmt.Errorf("%w: invalid message id in the threading", email.ErrInvalidDraft)
	}
	rcpt := d.Recipients()
	if len(rcpt) == 0 {
		return nil, fmt.Errorf("%w: no recipient", email.ErrInvalidDraft)
	}
	for _, list := range [][]email.Address{d.To, d.Cc, d.Bcc} {
		for _, a := range list {
			if !plainAddress(a.Email) || strings.ContainsAny(a.Name, "\r\n") {
				return nil, fmt.Errorf("%w: invalid recipient address", email.ErrInvalidDraft)
			}
		}
	}
	return rcpt, nil
}

func invalidID(id string) bool { return !email.ValidMessageID(id) }

// transfer runs MAIL, every RCPT, then DATA. A refusal of the server is
// ErrSendRefused; a failure once the message is handed over leaves the
// outcome unknown.
func (s *Sender) transfer(ctx context.Context, c *gosmtp.Client, rcpt []string, msg []byte) error {
	var opts *gosmtp.MailOptions
	if !ascii(s.acc.Address) || !ascii(rcpt...) {
		if ok, _ := c.Extension("SMTPUTF8"); !ok {
			return fmt.Errorf("%w: the server does not accept non-ASCII addresses", email.ErrSendRefused)
		}
		opts = &gosmtp.MailOptions{UTF8: true}
	}
	if err := c.Mail(s.acc.Address, opts); err != nil {
		return refusal(ctx, err)
	}
	for _, to := range rcpt {
		if err := c.Rcpt(to, nil); err != nil {
			return refusal(ctx, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return refusal(ctx, err)
	}
	if _, err := w.Write(msg); err != nil {
		return failure(ctx, email.ErrOutcomeUnknown, err)
	}
	if err := w.Close(); err != nil {
		if smtpError(err) {
			return refusal(ctx, err)
		}
		return failure(ctx, email.ErrOutcomeUnknown, err)
	}
	return nil
}

func ascii(ss ...string) bool {
	for _, s := range ss {
		for i := range len(s) {
			if s[i] >= 0x80 {
				return false
			}
		}
	}
	return true
}

// connect dials the server and secures the connection before anything else
// is sent: a TLS failure never falls back to plaintext, and a server that
// does not offer STARTTLS is never authenticated to.
func (s *Sender) connect(ctx context.Context) (*gosmtp.Client, error) {
	addr := net.JoinHostPort(s.acc.Host, strconv.Itoa(s.acc.Port))
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, failure(ctx, email.ErrUnreachable, err)
	}
	conn := newSessionConn(ctx, raw)
	cfg := s.tlsConfig()

	if s.acc.Security == email.SecurityStartTLS {
		c, err := gosmtp.NewClientStartTLS(conn, cfg)
		if err != nil {
			_ = conn.Close()
			return nil, failure(ctx, email.ErrTLS, err)
		}
		// The handshake runs on the next exchange: a fresh EHLO, over TLS.
		if err := c.Hello("localhost"); err != nil {
			_ = c.Close()
			return nil, failure(ctx, email.ErrTLS, err)
		}
		return c, nil
	}
	tlsConn := tls.Client(conn, cfg)
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		_ = conn.Close()
		return nil, failure(ctx, email.ErrTLS, err)
	}
	return gosmtp.NewClient(tlsConn), nil
}

// tlsConfig verifies the server's certificate, with the standard
// verification, against the system roots plus the extra roots.
func (s *Sender) tlsConfig() *tls.Config {
	cfg := &tls.Config{ServerName: s.acc.Host, MinVersion: tls.VersionTLS12}
	if len(s.roots) == 0 {
		return cfg // nil RootCAs: the system roots
	}
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	for _, c := range s.roots {
		pool.AddCert(c)
	}
	cfg.RootCAs = pool
	return cfg
}

// authFailure maps a failed AUTH. Only a refusal that blames the
// credentials (535, or the enhanced code 5.7.8) is ErrAuthFailed. The
// server's text is always dropped: it may echo what was sent.
func authFailure(ctx context.Context, err error) error {
	var se *gosmtp.SMTPError
	if !errors.As(err, &se) {
		return failure(ctx, email.ErrUnreachable, err)
	}
	if se.Code == 535 || se.EnhancedCode == (gosmtp.EnhancedCode{5, 7, 8}) {
		return email.ErrAuthFailed
	}
	return fmt.Errorf("%w: authentication refused (code %d)", email.ErrUnreachable, se.Code)
}

// refusal maps a failed MAIL, RCPT or DATA: an answer of the server is
// ErrSendRefused, with its code only; anything else is a broken connection.
func refusal(ctx context.Context, err error) error {
	var se *gosmtp.SMTPError
	if errors.As(err, &se) {
		return fmt.Errorf("%w (code %d)", email.ErrSendRefused, se.Code)
	}
	return failure(ctx, email.ErrUnreachable, err)
}

func smtpError(err error) bool {
	var se *gosmtp.SMTPError
	return errors.As(err, &se)
}

// failure wraps err with kind, unless ctx ended: a cancellation or a deadline
// is reported as such.
func failure(ctx context.Context, kind, err error) error {
	if ctxErr := ctxError(ctx); ctxErr != nil {
		return fmt.Errorf("email: %w", ctxErr)
	}
	return fmt.Errorf("%w: %w", kind, err)
}

func ctxError(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err //nolint:wrapcheck // wrapped by the caller
	}
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		return context.DeadlineExceeded
	}
	return nil
}
