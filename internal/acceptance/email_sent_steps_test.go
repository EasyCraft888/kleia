package acceptance_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/textproto"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"
	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-message/mail"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/email"
	imapadapter "github.com/easycraft/kleia/internal/modules/email/imap"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the copy to the Sent folder (E10-11): after email.send, the copy
// of the sent message saved on the account's IMAP server, on the world of
// the sending tool (email_send_steps_test.go).
//
// The fake IMAP server is the one of the read tools (imapmemserver over
// loopback TLS). Its sessions record every APPEND and CREATE they receive,
// and can refuse to store; when the scenario marks a mailbox with a special
// use, the server advertises SPECIAL-USE and lists the attribute. The SMTP
// fixture shows what actually left, so the copy is compared to it byte for
// byte, its Bcc header aside.

// sentCopyArgs are the account settings of the copy, as the scenario sets
// them; nil leaves the setting out of config.yaml.
type sentCopyArgs struct {
	sentMailbox   *string // imap.sentMailbox
	savesSentCopy *bool   // smtp.savesSentCopy
}

// withSentFolder hands the tools the opener of the imap_smtp kind's Sent
// folder.
func (w *emailToolsWorld) withSentFolder(deps email.Deps) email.Deps {
	deps.OpenSentFolder = map[string]func(email.Account, string) (email.SentFolder, error){
		emailAccountKind: w.openSentFolder,
	}
	return deps
}

// openSentFolder is the IMAP adapter's Sent folder, trusting the fake
// server's certificate, like open.
func (w *emailToolsWorld) openSentFolder(acc email.Account, fallback string) (email.SentFolder, error) {
	tc, err := testCertificate()
	if err != nil {
		return nil, err
	}
	f, err := imapadapter.NewSentFolder(acc, w.secrets, fallback, imapadapter.WithRootCAs(tc.cert.Leaf))
	if err != nil {
		return nil, fmt.Errorf("new IMAP Sent folder: %w", err)
	}
	return f, nil
}

// journalWarnings reads the warning codes of a journal entry.
func journalWarnings(e ports.JournalEntry) ([]string, error) {
	return e.Warnings, nil
}

func initEmailSent(sc *godog.ScenarioContext, world func() *emailToolsWorld) {
	// The account's mailboxes and settings.
	step(sc, `^the account "([^"]+)" has the mailboxes (.+)$`, func(id, names string) error {
		return world().createMailboxes(id, quotedList(names))
	})
	step(sc, `^the IMAP server marks "([^"]+)" as its (Sent|Archive) mailbox$`, func(name, use string) error {
		attr := map[string]imap.MailboxAttr{"Sent": imap.MailboxAttrSent, "Archive": imap.MailboxAttrArchive}[use]
		return world().markSpecialUse(name, attr)
	})
	step(sc, `^the IMAP server does not support special-use mailboxes$`, func() error {
		if caps := world().server.folders.caps(); caps.Has(imap.CapSpecialUse) {
			return errors.New("the IMAP server advertises SPECIAL-USE")
		}
		return nil
	})
	step(sc, `^the account "([^"]+)" names its Sent folder "([^"]+)"$`, func(id, name string) error {
		acc, err := world().account(id)
		if err != nil {
			return err
		}
		acc.sent.sentMailbox = &name
		return nil
	})
	step(sc, `^the account "([^"]+)" says its server saves a copy of the emails it sends$`, func(id string) error {
		acc, err := world().account(id)
		if err != nil {
			return err
		}
		saves := true
		acc.sent.savesSentCopy = &saves
		return nil
	})

	// Failures.
	step(sc, `^the IMAP server refuses to store messages$`, func() {
		f := &world().server.folders
		f.mu.Lock()
		defer f.mu.Unlock()
		f.refuse = true
	})
	step(sc, `^the IMAP server of the account "([^"]+)" is unreachable$`, func(id string) error {
		w := world()
		acc, err := w.account(id)
		if err != nil {
			return err
		}
		port, err := closedPort()
		if err != nil {
			return err
		}
		acc.port = port
		return nil
	})
	step(sc, `^tool calls time out after (\d+) seconds$`, func(n int) {
		world().toolTimeout = time.Duration(n) * time.Second
	})
	step(sc, `^the SMTP server never confirms the messages it receives$`, func() error {
		w := world()
		if w.smtp == nil {
			return errors.New("no SMTP server: configure an account that sends first")
		}
		w.smtp.stallReplies()
		return nil
	})

	// The IMAP server.
	step(sc, `^the mailbox "([^"]+)" of the account "([^"]+)" received one message, marked as read$`, func(name, id string) error {
		return world().expectSaved(name, id)
	})
	step(sc, `^the saved copy is the sent message plus the header "Bcc: ([^"]+)"$`, func(bcc string) error {
		return world().expectCopyOfSent(bcc)
	})
	step(sc, `^the IMAP server received no message to store$`, func() error {
		return world().expectAppends(0)
	})
	step(sc, `^the IMAP server received no other message to store$`, func() error {
		return world().expectAppends(1)
	})
	step(sc, `^the IMAP server was asked to create no mailbox$`, func() error {
		w := world()
		if err := w.exchanged(); err != nil {
			return err
		}
		if created := w.server.folders.created(); len(created) != 0 {
			return fmt.Errorf("the IMAP server was asked to create %q", created)
		}
		return nil
	})

	// What the model is told.
	step(sc, `^the model is told the email was sent, and its copy "(saved|skipped)"$`, func(status string) error {
		res, err := world().sentCopyResult()
		if err != nil {
			return err
		}
		if res.SentCopyError != "" {
			return fmt.Errorf("the model is told the copy failed: %q", res.SentCopyError)
		}
		return sameValue("sentCopy", res.SentCopy, status)
	})
	step(sc, `^the model is told the email was sent, and its copy "failed", with a reason$`, func() error {
		_, err := world().failedCopy()
		return err
	})
	step(sc, `^the model is told the email was sent, and its copy "failed", with a reason naming the folder "([^"]+)"$`, func(name string) error {
		reason, err := world().failedCopy()
		if err != nil {
			return err
		}
		// The folder is named in quotes: "the Sent folder" alone names none.
		if !strings.Contains(reason, `"`+name+`"`) {
			return fmt.Errorf("the reason %q does not name the folder %q", reason, name)
		}
		return nil
	})
	step(sc, `^the call to "([^"]+)" fails because its outcome is unknown$`, func(tool string) error {
		w := world()
		if err := w.expectStatus(tool, command.StatusFailed); err != nil {
			return err
		}
		content, err := w.result(tool)
		if err != nil {
			return err
		}
		if !strings.Contains(content, email.ErrOutcomeUnknown.Error()) {
			return fmt.Errorf("the model is told %q, expected it to say %q", content, email.ErrOutcomeUnknown.Error())
		}
		return nil
	})

	// The journal.
	step(sc, `^the journal records "([^"]+)" with the outcome "([^"]+)" and no warning$`, func(tool, outcome string) error {
		return world().expectWarnings(tool, ports.Outcome(outcome), nil)
	})
	step(sc, `^the journal records "([^"]+)" with the outcome "([^"]+)" and the warning "([^"]+)"$`, func(tool, outcome, code string) error {
		return world().expectWarnings(tool, ports.Outcome(outcome), []string{code})
	})
	step(sc, `^the journal entry of "([^"]+)" holds a digest of its arguments, naming none of (.+)$`, func(tool, values string) error {
		return world().expectDigest(tool, quotedList(values))
	})
}

// The account's mailboxes and settings.

func (w *emailToolsWorld) account(id string) (*toolAccount, error) {
	for _, a := range w.accounts {
		if a.id == id {
			return a, nil
		}
	}
	return nil, fmt.Errorf("no email account %q configured", id)
}

// createMailboxes creates the mailboxes on the account's server, besides
// its inbox.
func (w *emailToolsWorld) createMailboxes(id string, names []string) error {
	acc, err := w.account(id)
	if err != nil {
		return err
	}
	if acc.user == nil {
		return fmt.Errorf("the account %q has no IMAP server", id)
	}
	if len(names) == 0 {
		return errors.New("no mailbox named")
	}
	for _, name := range names {
		if err := acc.user.Create(name, nil); err != nil {
			return fmt.Errorf("mailbox %q of %s: %w", name, id, err)
		}
	}
	f := &w.server.folders
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.names == nil {
		f.names = map[string][]string{}
	}
	f.names[acc.username] = append(f.names[acc.username], names...)
	return nil
}

// markSpecialUse gives a mailbox its special use. The first one restarts
// the fake server with SPECIAL-USE advertised; the accounts follow it to
// its new port.
func (w *emailToolsWorld) markSpecialUse(name string, attr imap.MailboxAttr) error {
	if w.server == nil {
		return errors.New("no IMAP server: configure an account first")
	}
	f := &w.server.folders
	f.mu.Lock()
	first := f.specialUse == nil
	if first {
		f.specialUse = map[string]imap.MailboxAttr{}
	}
	f.specialUse[name] = attr
	f.mu.Unlock()
	if !first {
		return nil
	}
	old := w.server.account.Port
	if err := w.server.close(); err != nil {
		return err
	}
	if err := w.server.start(implicitTLS); err != nil {
		return err
	}
	for _, a := range w.accounts {
		if a.user != nil && a.port == old {
			a.port = w.server.account.Port
		}
	}
	return nil
}

// closedPort is a loopback port that was free a moment ago: nothing
// answers on it.
func closedPort() (int, error) {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("listen: %w", err)
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("listener address %v", ln.Addr())
	}
	if err := ln.Close(); err != nil {
		return 0, fmt.Errorf("close: %w", err)
	}
	return addr.Port, nil
}

// Checks.

func (w *emailToolsWorld) expectAppends(n int) error {
	if err := w.exchanged(); err != nil {
		return err
	}
	if got := w.server.folders.appended(); len(got) != n {
		return fmt.Errorf("the IMAP server received %d APPEND(s) %s, expected %d", len(got), describeAppends(got), n)
	}
	return nil
}

// savedCopy is the only message the IMAP server was asked to store.
func (w *emailToolsWorld) savedCopy() (imapAppend, error) {
	if err := w.expectAppends(1); err != nil {
		return imapAppend{}, err
	}
	return w.server.folders.appended()[0], nil
}

// expectSaved checks the copy was stored, marked read, in the account's
// mailbox, and that the mailbox now holds it.
func (w *emailToolsWorld) expectSaved(name, id string) error {
	acc, err := w.account(id)
	if err != nil {
		return err
	}
	saved, err := w.savedCopy()
	if err != nil {
		return err
	}
	if saved.refused {
		return fmt.Errorf("the IMAP server refused to store the copy in %q", saved.mailbox)
	}
	if err := errors.Join(
		sameValue("user the copy was stored for", saved.user, acc.username),
		sameValue("mailbox the copy was stored in", saved.mailbox, name),
	); err != nil {
		return err
	}
	if !slices.Contains(saved.flags, imap.FlagSeen) {
		return fmt.Errorf("the copy was stored with the flags %q, not marked as read", saved.flags)
	}
	st, err := acc.user.Status(name, &imap.StatusOptions{NumMessages: true})
	if err != nil {
		return fmt.Errorf("status of %q: %w", name, err)
	}
	if st.NumMessages == nil || *st.NumMessages != 1 {
		return fmt.Errorf("the mailbox %q holds %v message(s), expected 1", name, st.NumMessages)
	}
	return nil
}

// expectCopyOfSent checks the stored copy is the message the SMTP server
// received — same headers, Message-ID and Date included, and the same body,
// byte for byte — plus a Bcc header the sent message never had.
func (w *emailToolsWorld) expectCopyOfSent(bcc string) error {
	saved, err := w.savedCopy()
	if err != nil {
		return err
	}
	sent, err := w.delivered()
	if err != nil {
		return err
	}
	sentHeader, sentBody, err := splitMessage(sent.data)
	if err != nil {
		return fmt.Errorf("the sent message: %w", err)
	}
	copyHeader, copyBody, err := splitMessage(saved.data)
	if err != nil {
		return fmt.Errorf("the saved copy: %w", err)
	}
	if sentHeader.Get("Bcc") != "" {
		return fmt.Errorf("the sent message has the header Bcc: %q", sentHeader.Get("Bcc"))
	}
	h := mail.Header{}
	h.Set("Bcc", copyHeader.Get("Bcc"))
	list, err := h.AddressList("Bcc")
	if err != nil {
		return fmt.Errorf("the Bcc header of the copy %q: %w", copyHeader.Get("Bcc"), err)
	}
	var got []string
	for _, a := range list {
		got = append(got, a.Address)
	}
	if err := sameValue("Bcc header of the copy", strings.Join(got, ", "), bcc); err != nil {
		return err
	}
	copyHeader.Del("Bcc")
	if !maps.EqualFunc(copyHeader, sentHeader, slices.Equal[[]string]) {
		return fmt.Errorf("the copy's headers, Bcc aside, differ from the sent message's:\ncopy: %v\nsent: %v", copyHeader, sentHeader)
	}
	if !bytes.Equal(copyBody, sentBody) {
		return fmt.Errorf("the copy's body differs from the sent message's:\ncopy: %q\nsent: %q", copyBody, sentBody)
	}
	return nil
}

// splitMessage reads a raw message as its header and its body.
func splitMessage(raw []byte) (textproto.MIMEHeader, []byte, error) {
	r := bufio.NewReader(bytes.NewReader(raw))
	h, err := textproto.NewReader(r).ReadMIMEHeader()
	if err != nil {
		return nil, nil, fmt.Errorf("header: %w", err)
	}
	body, err := io.ReadAll(r)
	if err != nil {
		return nil, nil, fmt.Errorf("body: %w", err)
	}
	return h, body, nil
}

// sentCopyJSON is what email.send tells the model of a sent email and its
// copy.
type sentCopyJSON struct {
	Sent          bool   `json:"sent"`
	SentCopy      string `json:"sentCopy"`
	SentCopyError string `json:"sentCopyError"`
}

func (w *emailToolsWorld) sentCopyResult() (sentCopyJSON, error) {
	content, err := w.result(email.ToolSend)
	if err != nil {
		return sentCopyJSON{}, err
	}
	var res sentCopyJSON
	if err := json.Unmarshal([]byte(content), &res); err != nil {
		return sentCopyJSON{}, fmt.Errorf("the model is told %q, not a sending result: %w", content, err)
	}
	if !res.Sent {
		return sentCopyJSON{}, fmt.Errorf("the model is told %q, not that the email was sent", content)
	}
	return res, nil
}

// failedCopy is the reason the model is told the copy failed.
func (w *emailToolsWorld) failedCopy() (string, error) {
	res, err := w.sentCopyResult()
	if err != nil {
		return "", err
	}
	if err := sameValue("sentCopy", res.SentCopy, "failed"); err != nil {
		return "", err
	}
	if strings.TrimSpace(res.SentCopyError) == "" {
		return "", errors.New("the model is told the copy failed, without a reason")
	}
	return res.SentCopyError, nil
}

func (w *emailToolsWorld) journalEntry(tool string) (ports.JournalEntry, error) {
	if err := w.exchanged(); err != nil {
		return ports.JournalEntry{}, err
	}
	var found []ports.JournalEntry
	for _, e := range w.journal.Entries() {
		if e.Tool == tool {
			found = append(found, e)
		}
	}
	if len(found) != 1 {
		return ports.JournalEntry{}, fmt.Errorf("%d journal entries for %s, expected 1", len(found), tool)
	}
	return found[0], nil
}

func (w *emailToolsWorld) expectWarnings(tool string, outcome ports.Outcome, want []string) error {
	e, err := w.journalEntry(tool)
	if err != nil {
		return err
	}
	if e.Outcome != outcome {
		return fmt.Errorf("the journal records %s with the outcome %q, expected %q", tool, e.Outcome, outcome)
	}
	got, err := journalWarnings(e)
	if err != nil {
		return err
	}
	if !slices.Equal(got, want) {
		return fmt.Errorf("the journal records %s with the warnings %q, expected %q", tool, got, want)
	}
	return nil
}

var argsDigestRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// expectDigest checks the entry keeps a SHA-256 digest of the arguments and
// that nothing in it — digest, detail or any other field — holds the given
// values.
func (w *emailToolsWorld) expectDigest(tool string, values []string) error {
	e, err := w.journalEntry(tool)
	if err != nil {
		return err
	}
	if !argsDigestRe.MatchString(e.ArgsDigest) {
		return fmt.Errorf("the journal keeps the arguments of %s as %q, not a sha256: digest", tool, e.ArgsDigest)
	}
	entry := fmt.Sprintf("%+v %s", e, e.Detail)
	var errs []error
	for _, v := range values {
		if strings.Contains(entry, v) {
			errs = append(errs, fmt.Errorf("the journal entry of %s holds %q", tool, v))
		}
	}
	return errors.Join(errs...)
}

// Fake IMAP server: what it is asked to write.

// imapFolders is the fake server's state for the Sent folder: the
// mailboxes marked with a special use, the mailboxes each user has besides
// INBOX, whether it refuses to store, and the writes it received.
type imapFolders struct {
	mu         sync.Mutex
	specialUse map[string]imap.MailboxAttr // nil: SPECIAL-USE not advertised
	names      map[string][]string         // per username, besides INBOX
	refuse     bool
	appends    []imapAppend
	creates    []string
}

// imapAppend is one APPEND the server received.
type imapAppend struct {
	user, mailbox string
	flags         []imap.Flag
	data          []byte
	refused       bool
}

// caps is what the server advertises: SPECIAL-USE once a mailbox is marked.
func (f *imapFolders) caps() imap.CapSet {
	f.mu.Lock()
	defer f.mu.Unlock()
	caps := imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapIMAP4rev2: {}}
	if f.specialUse != nil {
		caps[imap.CapSpecialUse] = struct{}{}
	}
	return caps
}

func (f *imapFolders) appended() []imapAppend {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.appends)
}

func (f *imapFolders) created() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.creates)
}

// listing is what LIST shows the user, when mailboxes are marked.
func (f *imapFolders) listing(user string) (map[string]imap.MailboxAttr, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.specialUse == nil {
		return nil, nil
	}
	names := append([]string{emailInbox}, f.names[user]...)
	slices.Sort(names)
	return maps.Clone(f.specialUse), names
}

func describeAppends(appends []imapAppend) string {
	var out []string
	for _, a := range appends {
		out = append(out, fmt.Sprintf("%s/%s", a.user, a.mailbox))
	}
	return fmt.Sprintf("%q", out)
}

// Append records the message, then stores it, or refuses with NO.
func (s *countingSession) Append(mailbox string, r imap.LiteralReader, options *imap.AppendOptions) (*imap.AppendData, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read the literal: %w", err)
	}
	var flags []imap.Flag
	if options != nil {
		flags = slices.Clone(options.Flags)
	}
	f := s.folders
	f.mu.Lock()
	refuse := f.refuse
	f.appends = append(f.appends, imapAppend{user: s.user, mailbox: mailbox, flags: flags, data: data, refused: refuse})
	f.mu.Unlock()
	if refuse {
		return nil, &imap.Error{Type: imap.StatusResponseTypeNo, Text: "Over quota"}
	}
	return s.SessionIMAP4rev2.Append(mailbox, bytes.NewReader(data), options) //nolint:wrapcheck // the server maps its own errors
}

// Create records the mailbox asked for, then creates it.
func (s *countingSession) Create(mailbox string, options *imap.CreateOptions) error {
	f := s.folders
	f.mu.Lock()
	f.creates = append(f.creates, mailbox)
	f.mu.Unlock()
	return s.SessionIMAP4rev2.Create(mailbox, options) //nolint:wrapcheck // the server maps its own errors
}

// List shows the special-use attributes of the marked mailboxes, when the
// client asks for them; imapmemserver keeps none.
func (s *countingSession) List(w *imapserver.ListWriter, ref string, patterns []string, options *imap.ListOptions) error {
	marked, names := s.folders.listing(s.user)
	if marked == nil || len(patterns) == 0 {
		return s.SessionIMAP4rev2.List(w, ref, patterns, options) //nolint:wrapcheck // the server maps its own errors
	}
	if options == nil {
		options = &imap.ListOptions{}
	}
	for _, name := range names {
		if !slices.ContainsFunc(patterns, func(p string) bool { return imapserver.MatchList(name, '/', ref, p) }) {
			continue
		}
		attr, ok := marked[name]
		if options.SelectSpecialUse && !ok {
			continue
		}
		data := imap.ListData{Mailbox: name, Delim: '/'}
		if ok && (options.ReturnSpecialUse || options.SelectSpecialUse) {
			data.Attrs = []imap.MailboxAttr{attr}
		}
		if err := w.WriteList(&data); err != nil {
			return fmt.Errorf("list: %w", err)
		}
	}
	return nil
}
