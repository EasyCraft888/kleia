package acceptance_test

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
	"log"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cucumber/godog"
	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"github.com/easycraft/kleia/internal/modules/email"
	imapadapter "github.com/easycraft/kleia/internal/modules/email/imap"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the email module: the email.Mailbox port and its read-only IMAP
// adapter (E10-1).
//
// The adapter talks to an in-memory IMAP server (imapmemserver) listening on
// 127.0.0.1:0, over TLS with a self-signed certificate generated once per
// test run: no network, no real mail account. The password comes from an
// in-memory secret store, by reference.

const (
	// emailPassword is the account's password, held by the secret store.
	emailPassword = "correct-horse-battery-staple"
	// emailWrongPassword is what the secret store holds when the scenario
	// says the stored password is wrong.
	emailWrongPassword = "tr0ub4dor-and-3"
	// emailFixtures holds the raw messages named by the scenarios.
	emailFixtures = "testdata/email"
	// emailInbox is the mailbox the server creates for the account.
	emailInbox = "INBOX"
)

// serverKind is how the fake IMAP server protects its connections.
type serverKind int

const (
	implicitTLS serverKind = iota // TLS from the first byte (port 993 style)
	startTLS                      // plaintext greeting, then STARTTLS
	plaintext                     // no TLS at all, STARTTLS not offered
)

type emailWorld struct {
	// Fake server.
	mem    *imapmemserver.Server
	user   *imapmemserver.User
	server *imapserver.Server
	// accepting is closed once the server serves: close waits for it.
	accepting chan struct{}
	listener  net.Listener
	logins    atomic.Int32
	unseen    uint32      // unread messages appended by the scenario
	folders   imapFolders // the Sent folder fixtures (E10-11)

	// What the adapter is given.
	account email.Account
	secrets fakeSecrets
	trusted bool // the client trusts the server's certificate

	// What the user saw.
	summaries []email.Summary
	found     email.MessageID
	message   email.Message
	err       error
	original  string // text of the oversized message, as appended
}

func initEmail(sc *godog.ScenarioContext) {
	var w *emailWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &emailWorld{mem: imapmemserver.New(), secrets: fakeSecrets{}}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		return ctx, w.close()
	})

	// Account and server.
	step(sc, `^the IMAP account "([^"]+)" whose password is stored under "([^"]+)"$`, func(username, ref string) error {
		return w.addAccount(username, ports.SecretRef(ref))
	})
	step(sc, `^the account uses "([^"]+)" security$`, func(security string) {
		w.account.Security = email.Security(security)
	})
	step(sc, `^the secret "([^"]+)" holds a wrong password$`, func(ref string) {
		w.secrets[ports.SecretRef(ref)] = emailWrongPassword
	})
	step(sc, `^an implicit TLS IMAP server with a trusted certificate$`, func() error {
		w.trusted = true
		return w.start(implicitTLS)
	})
	step(sc, `^an implicit TLS IMAP server whose certificate is not trusted$`, func() error {
		w.trusted = false
		return w.start(implicitTLS)
	})
	step(sc, `^a STARTTLS IMAP server with a trusted certificate$`, func() error {
		w.trusted = true
		return w.start(startTLS)
	})
	step(sc, `^a plaintext IMAP server that does not offer STARTTLS$`, func() error {
		w.trusted = true
		return w.start(plaintext)
	})

	// Mailbox content.
	step(sc, `^the inbox holds the messages:$`, func(table *godog.Table) error {
		return w.appendTable(table)
	})
	step(sc, `^the inbox holds the message "([^"]+\.eml)"$`, func(name string) error {
		raw, err := os.ReadFile(filepath.Join(emailFixtures, name))
		if err != nil {
			return fmt.Errorf("fixture: %w", err)
		}
		return w.appendRaw(raw, false, time.Time{})
	})
	step(sc, `^the inbox holds the message "([^"]+)" whose text is 1 KiB longer than the part limit$`, func(subject string) error {
		w.original = oversizedText(email.MaxPartBytes + 1<<10)
		raw := rawMessage("Ops <ops@example.test>", subject, referenceDate, w.original, false)
		return w.appendRaw(raw, false, referenceDate)
	})
	step(sc, `^the user found the message "([^"]+)" in the inbox$`, func(subject string) error {
		return w.find(subject)
	})

	// Actions.
	step(sc, `^the user lists the inbox$`, func(ctx context.Context) {
		w.list(ctx, email.Query{})
	})
	step(sc, `^the user lists the inbox with a limit of (\d+)$`, func(ctx context.Context, limit int) {
		w.list(ctx, email.Query{Limit: limit})
	})
	step(sc, `^the user reads that message$`, func(ctx context.Context) {
		w.read(ctx, w.found)
	})

	// Connection outcomes.
	step(sc, `^the connection is refused as insecure$`, func() error {
		return w.expectErr(email.ErrTLS)
	})
	step(sc, `^the login is refused$`, func() error {
		return w.expectErr(email.ErrAuthFailed)
	})
	step(sc, `^the server received no login$`, func() error {
		if n := w.logins.Load(); n != 0 {
			return fmt.Errorf("the server received %d login(s): the password left the client", n)
		}
		return nil
	})
	step(sc, `^the error does not reveal the password$`, func() error {
		if w.err == nil {
			return errors.New("no error")
		}
		for _, secret := range []string{emailPassword, emailWrongPassword} {
			if strings.Contains(w.err.Error(), secret) {
				return fmt.Errorf("the error reveals the password: %w", w.err)
			}
		}
		return nil
	})

	// List outcomes.
	step(sc, `^the list shows the message "([^"]+)"$`, func(subject string) error {
		if w.err != nil {
			return fmt.Errorf("list: %w", w.err)
		}
		for _, s := range w.summaries {
			if s.Subject == subject {
				return nil
			}
		}
		return fmt.Errorf("no %q in %+v", subject, w.summaries)
	})
	step(sc, `^the list shows, in order:$`, func(table *godog.Table) error {
		return w.expectSummaries(table)
	})

	// Message outcomes.
	step(sc, `^the message is from "([^"]+)"$`, func(from string) error {
		if err := w.readOK(); err != nil {
			return err
		}
		return sameValue("from", formatAddress(w.message.From), from)
	})
	step(sc, `^the message is addressed to "([^"]+)" with "([^"]+)" in copy$`, func(to, cc string) error {
		if err := w.readOK(); err != nil {
			return err
		}
		if err := sameValue("to", formatAddresses(w.message.To), to); err != nil {
			return err
		}
		return sameValue("cc", formatAddresses(w.message.Cc), cc)
	})
	step(sc, `^the message is dated (\S+)$`, func(date string) error {
		if err := w.readOK(); err != nil {
			return err
		}
		return sameDate(w.message.Date, date)
	})
	step(sc, `^the message text is "([^"]+)"$`, func(text string) error {
		if err := w.readOK(); err != nil {
			return err
		}
		return sameValue("text", strings.TrimSpace(w.message.Text), text)
	})
	step(sc, `^the message HTML is "([^"]+)"$`, func(html string) error {
		if err := w.readOK(); err != nil {
			return err
		}
		return sameValue("HTML", strings.TrimSpace(w.message.HTML), html)
	})
	step(sc, `^the message is not truncated$`, func() error {
		if err := w.readOK(); err != nil {
			return err
		}
		if w.message.Truncated {
			return errors.New("the message is marked truncated")
		}
		return nil
	})
	step(sc, `^the message is truncated$`, func() error {
		if err := w.readOK(); err != nil {
			return err
		}
		if !w.message.Truncated {
			return errors.New("the message is not marked truncated")
		}
		return nil
	})
	step(sc, `^the message text is the beginning of the original text, no longer than the part limit$`, func() error {
		if err := w.readOK(); err != nil {
			return err
		}
		return expectPrefix(w.message.Text, w.original)
	})
	step(sc, `^the message lists the attachments:$`, func(table *godog.Table) error {
		if err := w.readOK(); err != nil {
			return err
		}
		return expectAttachments(w.message.Attachments, table)
	})
	step(sc, `^the message "([^"]+)" is still unread on the server$`, func(subject string) error {
		if err := w.readOK(); err != nil {
			return err
		}
		return w.expectUnseen(subject)
	})
}

// referenceDate is the date of the messages a scenario builds without
// stating one.
var referenceDate = time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC)

// Account and fake server.

func (w *emailWorld) addAccount(username string, ref ports.SecretRef) error {
	w.user = imapmemserver.NewUser(username, emailPassword)
	if err := w.user.Create(emailInbox, nil); err != nil {
		return fmt.Errorf("inbox: %w", err)
	}
	w.mem.AddUser(w.user)
	w.secrets[ref] = emailPassword
	w.account.Username = username
	w.account.Password = ref
	return nil
}

// start runs the fake server on 127.0.0.1:0. The account's host and port
// follow it.
func (w *emailWorld) start(kind serverKind) error {
	tc, err := testCertificate()
	if err != nil {
		return err
	}
	tlsConfig := &tls.Config{Certificates: []tls.Certificate{tc.cert}, MinVersion: tls.VersionTLS12}
	opts := &imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			sess, ok := w.mem.NewSession().(imapserver.SessionIMAP4rev2)
			if !ok {
				return nil, nil, errors.New("imapmemserver session without IMAP4rev2")
			}
			return &countingSession{SessionIMAP4rev2: sess, logins: &w.logins, folders: &w.folders}, nil, nil
		},
		Caps:   w.folders.caps(),
		Logger: log.New(discard{}, "", 0),
	}
	var ln net.Listener
	ln, err = (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	switch kind {
	case implicitTLS:
		ln = tls.NewListener(ln, tlsConfig)
	case startTLS:
		opts.TLSConfig = tlsConfig
	case plaintext:
		// A server that would accept the password in clear, were it sent.
		opts.InsecureAuth = true
	}
	w.listener = ln
	w.serve(imapserver.New(opts), ln)

	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return fmt.Errorf("listener address %v", ln.Addr())
	}
	w.account.Host = addr.IP.String()
	w.account.Port = addr.Port
	return nil
}

// serve serves srv on ln in the background. Serve adds to a WaitGroup that
// Close waits on (imapserver v2 beta): closing before Serve got there is a
// race, so close waits for the first Accept, which Serve calls right after.
// The goroutine serves its own server: a restart swaps w.server while the
// previous one is still being served.
func (w *emailWorld) serve(srv *imapserver.Server, ln net.Listener) {
	signal := &acceptSignal{Listener: ln, accepting: make(chan struct{})}
	w.server, w.accepting = srv, signal.accepting
	go func() { _ = srv.Serve(signal) }()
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

func (w *emailWorld) close() error {
	if w == nil || w.server == nil {
		return nil
	}
	if w.accepting != nil {
		<-w.accepting
	}
	if err := w.server.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		return fmt.Errorf("close the fake IMAP server: %w", err)
	}
	return nil
}

// countingSession counts the logins the server receives: a refused
// connection must not have sent the password.
//
// It also records what the server is asked to write — every APPEND and
// CREATE — and, when the scenario marks mailboxes with a special use, lists
// them with their attributes (E10-11, see imapFolders).
type countingSession struct {
	imapserver.SessionIMAP4rev2
	logins  *atomic.Int32
	folders *imapFolders
	user    string
}

func (s *countingSession) Login(username, password string) error {
	s.logins.Add(1)
	if err := s.SessionIMAP4rev2.Login(username, password); err != nil {
		return err //nolint:wrapcheck // the server maps its own errors
	}
	s.user = username
	return nil
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

// testCertificate is the self-signed certificate of the fake server, for
// 127.0.0.1, generated once per test run. Only the scenarios that trust the
// server hand it to the adapter, as an extra root.
var testCertificate = sync.OnceValues(newTestCertificate)

type testCert struct {
	cert tls.Certificate
}

// newTestCertificate is valid for a day around the real clock: the TLS stack
// checks validity against it, outside any domain logic.
func newTestCertificate() (testCert, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return testCert{}, fmt.Errorf("certificate key: %w", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "kleia-acceptance-imap"},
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
		return testCert{}, fmt.Errorf("certificate: %w", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return testCert{}, fmt.Errorf("certificate: %w", err)
	}
	return testCert{tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}}, nil
}

// Mailbox content.

func (w *emailWorld) appendTable(table *godog.Table) error {
	rows, err := tableRows(table)
	if err != nil {
		return err
	}
	for _, r := range rows {
		date, err := time.Parse(time.RFC3339, r["date"])
		if err != nil {
			return fmt.Errorf("date %q: %w", r["date"], err)
		}
		raw := rawMessage(r["from"], r["subject"], date, "Hello Alice.", r["attachment"] == "yes")
		if err := w.appendRaw(raw, r["seen"] == "yes", date); err != nil {
			return err
		}
	}
	return nil
}

// appendRaw stores a message as the server would have received it: CRLF
// line endings, in arrival order (the server assigns increasing UIDs).
func (w *emailWorld) appendRaw(raw []byte, seen bool, received time.Time) error {
	if w.user == nil {
		return errors.New("the IMAP account must be declared before its messages")
	}
	if !seen {
		w.unseen++
	}
	return appendTo(w.user, raw, seen, received)
}

// appendTo stores a message in a user's inbox on the fake server.
func appendTo(user *imapmemserver.User, raw []byte, seen bool, received time.Time) error {
	raw = bytes.ReplaceAll(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), []byte("\n"), []byte("\r\n"))
	opts := &imap.AppendOptions{Time: received}
	if seen {
		opts.Flags = []imap.Flag{imap.FlagSeen}
	}
	if _, err := user.Append(emailInbox, bytes.NewReader(raw), opts); err != nil {
		return fmt.Errorf("append: %w", err)
	}
	return nil
}

// rawMessage is a plain message, with a small PDF attached when asked.
func rawMessage(from, subject string, date time.Time, text string, attachment bool) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\nTo: Alice <alice@example.test>\nSubject: %s\nDate: %s\nMIME-Version: 1.0\n",
		from, subject, date.Format(time.RFC1123Z))
	if !attachment {
		fmt.Fprintf(&b, "Content-Type: text/plain; charset=utf-8\n\n%s\n", text)
		return []byte(b.String())
	}
	fmt.Fprintf(&b, "Content-Type: multipart/mixed; boundary=\"part\"\n\n"+
		"--part\nContent-Type: text/plain; charset=utf-8\n\n%s\n"+
		"--part\nContent-Type: application/pdf; name=\"contract.pdf\"\n"+
		"Content-Disposition: attachment; filename=\"contract.pdf\"\n"+
		"Content-Transfer-Encoding: base64\n\nJVBERi0xLjQK\n--part--\n", text)
	return []byte(b.String())
}

// oversizedText is ASCII text of exactly n bytes, in 64-byte lines.
func oversizedText(n int) string {
	const line = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ.\n"
	s := strings.Repeat(line, n/len(line)+1)
	return s[:n]
}

// Actions, through the port only.

func (w *emailWorld) mailbox() (email.Mailbox, error) {
	var opts []imapadapter.Option
	if w.trusted {
		tc, err := testCertificate()
		if err != nil {
			return nil, err
		}
		opts = append(opts, imapadapter.WithRootCAs(tc.cert.Leaf))
	}
	mb, err := imapadapter.New(w.account, w.secrets, opts...)
	if err != nil {
		return nil, fmt.Errorf("new IMAP mailbox: %w", err)
	}
	return mb, nil
}

func (w *emailWorld) list(ctx context.Context, q email.Query) {
	w.summaries, w.err = nil, nil
	mb, err := w.mailbox()
	if err != nil {
		w.err = err
		return
	}
	w.summaries, w.err = mb.List(ctx, q)
}

func (w *emailWorld) read(ctx context.Context, id email.MessageID) {
	w.message, w.err = email.Message{}, nil
	mb, err := w.mailbox()
	if err != nil {
		w.err = err
		return
	}
	w.message, w.err = mb.Get(ctx, id)
}

func (w *emailWorld) find(subject string) error {
	w.list(context.Background(), email.Query{})
	if w.err != nil {
		return fmt.Errorf("list the inbox: %w", w.err)
	}
	for _, s := range w.summaries {
		if s.Subject == subject {
			w.found = s.ID
			return nil
		}
	}
	return fmt.Errorf("no %q in the inbox: %+v", subject, w.summaries)
}

// Checks.

func (w *emailWorld) expectErr(want error) error {
	if w.err == nil {
		return fmt.Errorf("no error, expected %q", want.Error())
	}
	if !errors.Is(w.err, want) {
		return fmt.Errorf("error %w, expected %q", w.err, want.Error())
	}
	return nil
}

func (w *emailWorld) readOK() error {
	if w.err != nil {
		return fmt.Errorf("read the message: %w", w.err)
	}
	return nil
}

func (w *emailWorld) expectSummaries(table *godog.Table) error {
	if w.err != nil {
		return fmt.Errorf("list: %w", w.err)
	}
	rows, err := tableRows(table)
	if err != nil {
		return err
	}
	if len(w.summaries) != len(rows) {
		return fmt.Errorf("%d messages listed, expected %d: %+v", len(w.summaries), len(rows), w.summaries)
	}
	for i, r := range rows {
		s := w.summaries[i]
		if s.ID == "" {
			return fmt.Errorf("row %d: message without ID", i+1)
		}
		checks := []error{
			sameValue(fmt.Sprintf("row %d from", i+1), formatAddress(s.From), r["from"]),
			sameValue(fmt.Sprintf("row %d subject", i+1), s.Subject, r["subject"]),
			sameDate(s.Date, r["date"]),
			sameValue(fmt.Sprintf("row %d seen", i+1), yesNo(s.Seen), r["seen"]),
			sameValue(fmt.Sprintf("row %d attachment", i+1), yesNo(s.HasAttachments), r["attachment"]),
		}
		if err := errors.Join(checks...); err != nil {
			return err
		}
	}
	return nil
}

func expectAttachments(got []email.Attachment, table *godog.Table) error {
	rows, err := tableRows(table)
	if err != nil {
		return err
	}
	if len(got) != len(rows) {
		return fmt.Errorf("%d attachments, expected %d: %+v", len(got), len(rows), got)
	}
	for i, r := range rows {
		a := got[i]
		if a.Name != r["name"] || a.ContentType != r["type"] || fmt.Sprint(a.Size) != r["size"] {
			return fmt.Errorf("attachment %d is %+v, expected %v", i+1, a, r)
		}
	}
	return nil
}

func expectPrefix(text, original string) error {
	norm := func(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }
	text, original = norm(text), norm(original)
	if text == "" {
		return errors.New("the truncated message has no text")
	}
	if len(text) > email.MaxPartBytes {
		return fmt.Errorf("text of %d bytes, longer than the part limit (%d)", len(text), email.MaxPartBytes)
	}
	if !strings.HasPrefix(original, text) {
		return errors.New("the text is not the beginning of the original text")
	}
	return nil
}

// expectUnseen checks, on the server itself, that nothing was marked read.
func (w *emailWorld) expectUnseen(subject string) error {
	st, err := w.user.Status(emailInbox, &imap.StatusOptions{NumUnseen: true})
	if err != nil {
		return fmt.Errorf("server status: %w", err)
	}
	if st.NumUnseen == nil {
		return errors.New("the server did not report its unread count")
	}
	if *st.NumUnseen != w.unseen {
		return fmt.Errorf("%q was marked read: %d unread on the server, expected %d", subject, *st.NumUnseen, w.unseen)
	}
	return nil
}

func formatAddress(a email.Address) string {
	if a.Name == "" {
		return a.Email
	}
	return fmt.Sprintf("%s <%s>", a.Name, a.Email)
}

func formatAddresses(as []email.Address) string {
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = formatAddress(a)
	}
	return strings.Join(out, ", ")
}

func sameValue(what, got, want string) error {
	if got != want {
		return fmt.Errorf("%s %q, expected %q", what, got, want)
	}
	return nil
}

func sameDate(got time.Time, want string) error {
	w, err := time.Parse(time.RFC3339, want)
	if err != nil {
		return fmt.Errorf("date %q: %w", want, err)
	}
	if !got.Equal(w) {
		return fmt.Errorf("date %s, expected %s", got.Format(time.RFC3339), want)
	}
	return nil
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// tableRows maps every data row of a table to its header.
func tableRows(table *godog.Table) ([]map[string]string, error) {
	if len(table.Rows) < 2 {
		return nil, errors.New("table without data rows")
	}
	head := table.Rows[0].Cells
	rows := make([]map[string]string, 0, len(table.Rows)-1)
	for _, row := range table.Rows[1:] {
		r := make(map[string]string, len(head))
		for i, c := range row.Cells {
			r[head[i].Value] = c.Value
		}
		rows = append(rows, r)
	}
	return rows, nil
}
