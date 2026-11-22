// Package imap is the IMAP adapter of the email.Mailbox and
// email.SentFolder ports.
//
// Every call opens its own connection, encrypted by implicit TLS or by
// STARTTLS, never in plaintext, logs in with the password read from the
// secret store for that call, and logs out. Mailbox never changes the
// server's state: it opens mailboxes with EXAMINE and fetches with
// BODY.PEEK; no message is marked read, moved or deleted. SentFolder is the
// adapter's only write (ADR 0017): one APPEND of the copy of a sent email to
// the Sent folder, never a CREATE. Subjects and bodies are never logged.
package imap

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"mime"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
)

// Mailbox reads one IMAP account. It holds no connection between calls.
type Mailbox struct {
	acc     email.Account
	secrets ports.Secrets
	roots   []*x509.Certificate
}

var _ email.Mailbox = (*Mailbox)(nil)

// Option configures a Mailbox.
type Option func(*Mailbox)

// WithRootCAs trusts certs as roots in addition to the system roots.
// Certificate verification is never skipped.
func WithRootCAs(certs ...*x509.Certificate) Option {
	return func(m *Mailbox) {
		for _, c := range certs {
			if c != nil {
				m.roots = append(m.roots, c)
			}
		}
	}
}

// New checks the account and returns its mailbox. It does not connect.
func New(acc email.Account, secrets ports.Secrets, opts ...Option) (*Mailbox, error) {
	if acc.Security == "" {
		acc.Security = email.SecurityTLS
	}
	if err := validAccount(acc); err != nil {
		return nil, err
	}
	if secrets == nil {
		return nil, fmt.Errorf("%w: no secret store", email.ErrInvalidAccount)
	}
	m := &Mailbox{acc: acc, secrets: secrets}
	for _, opt := range opts {
		opt(m)
	}
	return m, nil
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
	}
	return nil
}

// session runs fn on a fresh, logged-in connection, then logs out. The whole
// session honours ctx: its deadline, and its cancellation.
func (m *Mailbox) session(ctx context.Context, fn func(*imapclient.Client) error) error {
	password, err := m.secrets.Get(ctx, m.acc.Password)
	if err != nil {
		return fmt.Errorf("email: read the account password: %w", err)
	}
	c, err := m.connect(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()

	if err := c.Login(m.acc.Username, password).Wait(); err != nil {
		return loginFailure(ctx, err)
	}
	if err := fn(c); err != nil {
		return err
	}
	if err := c.Logout().Wait(); err != nil {
		return failure(ctx, email.ErrUnreachable, err)
	}
	return nil
}

// loginFailure maps a failed LOGIN. Only a NO that blames the credentials
// (no response code, or AUTHENTICATIONFAILED, AUTHORIZATIONFAILED, EXPIRED)
// is ErrAuthFailed: a server that is unavailable or rejects the command is
// ErrUnreachable. The server's text is always dropped: it may echo what was
// sent.
// credentialCodes are the LOGIN response codes that blame the credentials;
// a NO without a code does too.
var credentialCodes = []imap.ResponseCode{
	"", imap.ResponseCodeAuthenticationFailed, imap.ResponseCodeAuthorizationFailed, imap.ResponseCodeExpired,
}

func loginFailure(ctx context.Context, err error) error {
	imapErr := (*imap.Error)(nil)
	if !errors.As(err, &imapErr) {
		return failure(ctx, email.ErrUnreachable, err)
	}
	if imapErr.Type == imap.StatusResponseTypeNo && slices.Contains(credentialCodes, imapErr.Code) {
		return email.ErrAuthFailed
	}
	code := string(imapErr.Code)
	if code == "" {
		code = "none"
	}
	return fmt.Errorf("%w: login refused (%s, code %s)", email.ErrUnreachable, imapErr.Type, code)
}

// connect dials the server and secures the connection before anything else
// is sent: a TLS failure never falls back to plaintext.
func (m *Mailbox) connect(ctx context.Context) (*imapclient.Client, error) {
	addr := net.JoinHostPort(m.acc.Host, strconv.Itoa(m.acc.Port))
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, failure(ctx, email.ErrUnreachable, err)
	}
	conn := newSessionConn(ctx, raw)

	opts := &imapclient.Options{
		TLSConfig:   m.tlsConfig(),
		WordDecoder: &mime.WordDecoder{CharsetReader: charset.Reader},
	}
	if m.acc.Security == email.SecurityStartTLS {
		c, err := imapclient.NewStartTLS(conn, opts)
		if err != nil {
			return nil, failure(ctx, email.ErrTLS, err)
		}
		return c, nil
	}
	tlsConn := tls.Client(conn, opts.TLSConfig)
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		_ = conn.Close()
		return nil, failure(ctx, email.ErrTLS, err)
	}
	return imapclient.New(tlsConn, opts), nil
}

// sessionConn bounds every deadline by ctx: the IMAP client sets its own
// per-command timeouts, which must not outlive the caller's deadline, and a
// cancelled ctx interrupts any blocked read or write.
type sessionConn struct {
	net.Conn
	deadline time.Time // ctx's deadline, zero when it has none
	stop     func() bool

	mu   sync.Mutex
	done bool // ctx ended: every deadline is expired
}

// expired is a deadline in the past: it fails pending and future I/O.
var expired = time.Unix(1, 0)

func newSessionConn(ctx context.Context, raw net.Conn) *sessionConn {
	c := &sessionConn{Conn: raw}
	c.deadline, _ = ctx.Deadline()
	_ = c.SetDeadline(time.Time{})
	c.stop = context.AfterFunc(ctx, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.done = true
		_ = raw.SetDeadline(expired)
	})
	return c
}

// set applies t, bounded by ctx, under the lock that orders it with the
// cancellation.
func (c *sessionConn) set(t time.Time, apply func(time.Time) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.done:
		t = expired
	case !c.deadline.IsZero() && (t.IsZero() || c.deadline.Before(t)):
		t = c.deadline
	}
	return apply(t)
}

func (c *sessionConn) SetDeadline(t time.Time) error {
	return c.set(t, c.Conn.SetDeadline)
}

func (c *sessionConn) SetReadDeadline(t time.Time) error {
	return c.set(t, c.Conn.SetReadDeadline)
}

func (c *sessionConn) SetWriteDeadline(t time.Time) error {
	return c.set(t, c.Conn.SetWriteDeadline)
}

// Close releases the ctx watch.
func (c *sessionConn) Close() error {
	if c.stop != nil {
		c.stop()
	}
	return c.Conn.Close() //nolint:wrapcheck // net.Conn contract
}

// tlsConfig verifies the server's certificate, with the standard
// verification, against the system roots plus the extra roots.
func (m *Mailbox) tlsConfig() *tls.Config {
	cfg := &tls.Config{ServerName: m.acc.Host, MinVersion: tls.VersionTLS12}
	if len(m.roots) == 0 {
		return cfg // nil RootCAs: the system roots
	}
	cfg.RootCAs = rootPool(m.roots)
	return cfg
}

// rootPool is the system pool with certs added. Since Go 1.18, on macOS and
// Windows, such a pool is verified by the platform verifier, then against
// the added certificates.
func rootPool(certs []*x509.Certificate) *x509.CertPool {
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	for _, c := range certs {
		pool.AddCert(c)
	}
	return pool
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
