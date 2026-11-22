package smtp_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-sasl"
	gosmtp "github.com/emersion/go-smtp"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
)

// The unit tests run the adapter against an in-memory go-smtp server on
// 127.0.0.1:0, over TLS with a self-signed certificate: no network.

const (
	testUser     = "alice"
	testAddress  = "alice.martin@work.test"
	testPassword = "correct-horse-battery-staple"
	testRef      = ports.SecretRef("module/email/accounts/work/password")
)

// secrets is a secret store with one password.
type secrets struct {
	err error
}

func (s secrets) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	if ref != testRef {
		return "", fmt.Errorf("unknown secret %q", ref)
	}
	return testPassword, nil
}

type serverMode int

const (
	modeTLS serverMode = iota
	modeStartTLS
	modePlain // no TLS at all: STARTTLS is not offered
)

// delivery is one message the server accepted.
type delivery struct {
	from string
	rcpt []string
	data []byte
}

// fakeServer records what the client did: AUTH attempts, MAIL, RCPT and
// every accepted message.
type fakeServer struct {
	root    *x509.Certificate
	port    int
	refused map[string]bool
	// Set before sending: what MAIL, DATA and AUTH answer instead of OK,
	// and a channel DATA waits on before reading the message.
	mailErr, dataErr, authErr error
	hold                      chan struct{}

	mu        sync.Mutex
	auths     int
	mails     int
	datas     int
	delivered []delivery
}

func newServer(t *testing.T, mode serverMode, opts ...func(*gosmtp.Server)) *fakeServer {
	t.Helper()
	cert := certificate(t)
	fs := &fakeServer{root: cert.Leaf, refused: map[string]bool{}}
	srv := gosmtp.NewServer(gosmtp.BackendFunc(func(*gosmtp.Conn) (gosmtp.Session, error) {
		return &session{fs: fs}, nil
	}))
	srv.Domain = "127.0.0.1"
	srv.ErrorLog = log.New(io.Discard, "", 0)
	srv.ReadTimeout, srv.WriteTimeout = 5*time.Second, 5*time.Second
	for _, opt := range opts {
		opt(srv)
	}
	tlsConfig := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener address %v", ln.Addr())
	}
	fs.port = addr.Port
	switch mode {
	case modeTLS:
		ln = tls.NewListener(ln, tlsConfig)
	case modeStartTLS:
		srv.TLSConfig = tlsConfig
	case modePlain:
		srv.AllowInsecureAuth = true // the client must not try anyway
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return fs
}

func (fs *fakeServer) account(security email.Security) email.Account {
	return email.Account{
		Host: "127.0.0.1", Port: fs.port, Security: security,
		Username: testUser, Password: testRef, Address: testAddress,
	}
}

func (fs *fakeServer) counts() (auths, mails, datas int) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	return fs.auths, fs.mails, fs.datas
}

func (fs *fakeServer) messages() []delivery {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	return slices.Clone(fs.delivered)
}

type session struct {
	fs   *fakeServer
	user bool
	from string
	rcpt []string
}

func (s *session) AuthMechanisms() []string { return []string{sasl.Plain} }

func (s *session) Auth(string) (sasl.Server, error) {
	s.fs.mu.Lock()
	s.fs.auths++
	s.fs.mu.Unlock()
	return sasl.NewPlainServer(func(_, username, password string) error {
		if s.fs.authErr != nil {
			return s.fs.authErr
		}
		if username != testUser || password != testPassword {
			return gosmtp.ErrAuthFailed
		}
		s.user = true
		return nil
	}), nil
}

func (s *session) Mail(from string, _ *gosmtp.MailOptions) error {
	if !s.user {
		return gosmtp.ErrAuthRequired
	}
	s.fs.mu.Lock()
	s.fs.mails++
	s.fs.mu.Unlock()
	s.from = from
	return s.fs.mailErr
}

func (s *session) Rcpt(to string, _ *gosmtp.RcptOptions) error {
	if s.fs.refused[to] {
		return &gosmtp.SMTPError{Code: 550, EnhancedCode: gosmtp.EnhancedCode{5, 1, 1}, Message: "secret server text"}
	}
	s.rcpt = append(s.rcpt, to)
	return nil
}

func (s *session) Data(r io.Reader) error {
	s.fs.mu.Lock()
	s.fs.datas++
	s.fs.mu.Unlock()
	if s.fs.hold != nil {
		<-s.fs.hold
	}
	if s.fs.dataErr != nil {
		_, _ = io.Copy(io.Discard, r)
		return s.fs.dataErr
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	s.fs.mu.Lock()
	defer s.fs.mu.Unlock()
	s.fs.delivered = append(s.fs.delivered, delivery{from: s.from, rcpt: slices.Clone(s.rcpt), data: data})
	return nil
}

func (s *session) Reset() { s.from, s.rcpt = "", nil }

func (s *session) Logout() error { return nil }

var testCert struct {
	once sync.Once
	cert tls.Certificate
	err  error
}

func certificate(t *testing.T) tls.Certificate {
	t.Helper()
	testCert.once.Do(func() {
		testCert.cert, testCert.err = selfSigned("kleia-unit-smtp")
	})
	if testCert.err != nil {
		t.Fatal(testCert.err)
	}
	return testCert.cert
}

// selfSigned is a CA certificate for 127.0.0.1, valid for a day around the
// real clock.
func selfSigned(name string) (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1)},
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, nil
}
