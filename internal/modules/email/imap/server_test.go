package imap

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"math/big"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
)

// The unit tests run the adapter against an in-memory IMAP server on
// 127.0.0.1:0, over TLS with a self-signed certificate: no network.

const (
	testUser     = "alice@example.test"
	testPassword = "correct-horse-battery-staple"
	testRef      = ports.SecretRef("email/work")
)

// secrets is a secret store that counts its reads.
type secrets struct {
	mu    sync.Mutex
	value string
	err   error
	reads int
}

func (s *secrets) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	if s.err != nil {
		return "", s.err
	}
	if ref != testRef {
		return "", fmt.Errorf("unknown secret %q", ref)
	}
	return s.value, nil
}

func (s *secrets) set(v string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.value = v
}

func (s *secrets) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads
}

// fakeServer is an imapmemserver behind imapserver. It records every
// command that could change the server's state.
type fakeServer struct {
	user    *imapmemserver.User
	account email.Account
	root    *x509.Certificate
	mu      sync.Mutex
	writes  []string
	logins  atomic.Int32
	// loginErr, when set, is what the server answers to LOGIN.
	loginErr atomic.Pointer[imap.Error]
	// refuseAppend, when set, answers NO to every APPEND.
	refuseAppend atomic.Bool
	// refuseExamine, when set, answers NO, without a code, to every
	// EXAMINE.
	refuseExamine atomic.Bool
	// wire is every byte the server read and wrote (imapserver DebugWriter).
	wire lockedBuffer
	// listed, when set (modeTLSSpecialUse), is what LIST shows besides
	// INBOX, each folder with its special use, if any: imapmemserver keeps
	// none.
	listed map[string]imap.MailboxAttr
}

// lockedBuffer is a bytes.Buffer safe for the server's goroutines.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type serverMode int

const (
	modeTLS serverMode = iota
	modeStartTLS
	modePlain
	// modeTLSDropLogout is modeTLS whose server drops the connection,
	// unanswered, when it reads LOGOUT.
	modeTLSDropLogout
	// modeTLSSpecialUse is modeTLS whose server advertises SPECIAL-USE:
	// its folders are created with fs.createFolder.
	modeTLSSpecialUse
)

func newServer(t *testing.T, mode serverMode) *fakeServer {
	t.Helper()
	cert := certificate(t)
	mem := imapmemserver.New()
	fs := &fakeServer{user: imapmemserver.NewUser(testUser, testPassword), root: cert.Leaf}
	if err := fs.user.Create("INBOX", nil); err != nil {
		t.Fatal(err)
	}
	mem.AddUser(fs.user)
	tlsConfig := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	opts := &imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			sess, ok := mem.NewSession().(imapserver.SessionIMAP4rev2)
			if !ok {
				return nil, nil, errors.New("no IMAP4rev2 session")
			}
			return &recordingSession{SessionIMAP4rev2: sess, fs: fs}, nil, nil
		},
		Caps:        imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapIMAP4rev2: {}},
		Logger:      log.New(discard{}, "", 0),
		DebugWriter: &fs.wire,
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	switch mode {
	case modeTLS:
		ln = tls.NewListener(ln, tlsConfig)
	case modeTLSSpecialUse:
		ln = tls.NewListener(ln, tlsConfig)
		opts.Caps[imap.CapSpecialUse] = struct{}{}
		fs.listed = map[string]imap.MailboxAttr{}
	case modeTLSDropLogout:
		// The wrapped connection is no *tls.Conn to imapserver: it is
		// encrypted all the same.
		ln = dropLogoutListener{tls.NewListener(ln, tlsConfig)}
		opts.InsecureAuth = true
	case modeStartTLS:
		opts.TLSConfig = tlsConfig
	case modePlain:
		opts.InsecureAuth = true
	}
	srv := imapserver.New(opts)
	// Serve adds to a WaitGroup that Close waits on: closing before Serve
	// got there is a race (imapserver v2 beta). Serve accepts right after
	// that Add, so the cleanup closes once it accepts.
	serving := &acceptSignal{Listener: ln, accepting: make(chan struct{})}
	go func() { _ = srv.Serve(serving) }()
	t.Cleanup(func() {
		<-serving.accepting
		_ = srv.Close()
	})

	addr := ln.Addr().(*net.TCPAddr)
	fs.account = email.Account{Host: addr.IP.String(), Port: addr.Port, Username: testUser, Password: testRef}
	return fs
}

// mailbox returns an adapter that trusts the server, with its secret store.
func (fs *fakeServer) mailbox(t *testing.T) (*Mailbox, *secrets) {
	t.Helper()
	s := &secrets{value: testPassword}
	m, err := New(fs.account, s, WithRootCAs(fs.root))
	if err != nil {
		t.Fatal(err)
	}
	return m, s
}

// createFolder creates a folder, listed with its special use ("" for none)
// by a modeTLSSpecialUse server.
func (fs *fakeServer) createFolder(t *testing.T, name string, use imap.MailboxAttr) {
	t.Helper()
	if err := fs.user.Create(name, nil); err != nil {
		t.Fatal(err)
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.listed[name] = use
}

func (fs *fakeServer) append(t *testing.T, mailbox, raw string, seen bool, received time.Time) {
	t.Helper()
	raw = strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\n", "\r\n")
	opts := &imap.AppendOptions{Time: received}
	if seen {
		opts.Flags = []imap.Flag{imap.FlagSeen}
	}
	if _, err := fs.user.Append(mailbox, bytes.NewReader([]byte(raw)), opts); err != nil {
		t.Fatal(err)
	}
}

func (fs *fakeServer) record(cmd string) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.writes = append(fs.writes, cmd)
}

func (fs *fakeServer) recorded() []string {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	return append([]string(nil), fs.writes...)
}

type recordingSession struct {
	imapserver.SessionIMAP4rev2
	fs *fakeServer
}

func (s *recordingSession) Login(username, password string) error {
	s.fs.logins.Add(1)
	if err := s.fs.loginErr.Load(); err != nil {
		return err
	}
	return s.SessionIMAP4rev2.Login(username, password)
}

func (s *recordingSession) Select(mailbox string, options *imap.SelectOptions) (*imap.SelectData, error) {
	if options == nil || !options.ReadOnly {
		s.fs.record("SELECT")
	} else if s.fs.refuseExamine.Load() {
		return nil, &imap.Error{Type: imap.StatusResponseTypeNo, Text: "try again later"}
	}
	return s.SessionIMAP4rev2.Select(mailbox, options)
}

// List shows, on a modeTLSSpecialUse server, the folders created with
// their special use, when the client asks for it.
func (s *recordingSession) List(w *imapserver.ListWriter, ref string, patterns []string, options *imap.ListOptions) error {
	s.fs.mu.Lock()
	listed := maps.Clone(s.fs.listed)
	s.fs.mu.Unlock()
	if listed == nil {
		return s.SessionIMAP4rev2.List(w, ref, patterns, options)
	}
	names := append([]string{"INBOX"}, slices.Sorted(maps.Keys(listed))...)
	for _, name := range names {
		data := imap.ListData{Mailbox: name, Delim: '/'}
		if use := listed[name]; use != "" && options != nil && options.ReturnSpecialUse {
			data.Attrs = []imap.MailboxAttr{use}
		}
		if err := w.WriteList(&data); err != nil {
			return err
		}
	}
	return nil
}

func (s *recordingSession) Store(w *imapserver.FetchWriter, set imap.NumSet, f *imap.StoreFlags, o *imap.StoreOptions) error {
	s.fs.record("STORE")
	return s.SessionIMAP4rev2.Store(w, set, f, o)
}

func (s *recordingSession) Expunge(w *imapserver.ExpungeWriter, uids *imap.UIDSet) error {
	s.fs.record("EXPUNGE")
	return s.SessionIMAP4rev2.Expunge(w, uids)
}

func (s *recordingSession) Copy(set imap.NumSet, dest string) (*imap.CopyData, error) {
	s.fs.record("COPY")
	return s.SessionIMAP4rev2.Copy(set, dest)
}

func (s *recordingSession) Move(w *imapserver.MoveWriter, set imap.NumSet, dest string) error {
	s.fs.record("MOVE")
	return s.SessionIMAP4rev2.Move(w, set, dest)
}

func (s *recordingSession) Append(mailbox string, r imap.LiteralReader, o *imap.AppendOptions) (*imap.AppendData, error) {
	s.fs.record("APPEND")
	if s.fs.refuseAppend.Load() {
		return nil, &imap.Error{Type: imap.StatusResponseTypeNo, Code: imap.ResponseCodeOverQuota, Text: "secret server text"}
	}
	return s.SessionIMAP4rev2.Append(mailbox, r, o)
}

func (s *recordingSession) Fetch(w *imapserver.FetchWriter, set imap.NumSet, o *imap.FetchOptions) error {
	for _, sec := range o.BodySection {
		if !sec.Peek {
			s.fs.record("FETCH BODY[] without PEEK")
		}
	}
	return s.SessionIMAP4rev2.Fetch(w, set, o)
}

// dropLogoutListener accepts connections that close, unanswered, when the
// client sends LOGOUT.
type dropLogoutListener struct{ net.Listener }

func (l dropLogoutListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return dropLogoutConn{c}, nil
}

type dropLogoutConn struct{ net.Conn }

func (c dropLogoutConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if bytes.Contains(bytes.ToUpper(p[:n]), []byte(" LOGOUT")) {
		_ = c.Close()
		return 0, io.EOF
	}
	return n, err
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

var testCert struct {
	once sync.Once
	cert tls.Certificate
	err  error
}

func certificate(t *testing.T) tls.Certificate {
	t.Helper()
	testCert.once.Do(func() {
		testCert.cert, testCert.err = selfSigned("kleia-unit-imap")
	})
	if testCert.err != nil {
		t.Fatal(testCert.err)
	}
	return testCert.cert
}

// otherCertificate is a valid root for 127.0.0.1 that did not sign the
// server's certificate.
func otherCertificate(t *testing.T) *x509.Certificate {
	t.Helper()
	c, err := selfSigned("kleia-unit-other")
	if err != nil {
		t.Fatal(err)
	}
	return c.Leaf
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

// plainMessage is a text/plain message; an empty date leaves the Date header
// out.
func plainMessage(subject, date, body string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "From: Bob <bob@example.test>\nTo: Alice <alice@example.test>\nSubject: %s\n", subject)
	if date != "" {
		fmt.Fprintf(&b, "Date: %s\n", date)
	}
	fmt.Fprintf(&b, "MIME-Version: 1.0\nContent-Type: text/plain; charset=utf-8\n\n%s\n", body)
	return b.String()
}

// acceptSignal closes accepting at the first Accept of its listener.
type acceptSignal struct {
	net.Listener
	once      sync.Once
	accepting chan struct{}
}

func (l *acceptSignal) Accept() (net.Conn, error) {
	l.once.Do(func() { close(l.accepting) })
	return l.Listener.Accept() //nolint:wrapcheck // the listener's own error
}
