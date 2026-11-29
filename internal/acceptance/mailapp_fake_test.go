package acceptance_test

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// appleMailFake is Apple Mail as the scenarios fake it (E10-9, ADR 0029):
// whether it is installed, whether macOS lets Kleia control it, its
// accounts and their inboxes. Kleia reaches it only through the automation
// bridge of mailapp_seam_test.go, which turns every script run into one of
// the operations below and records it with its JSON arguments. No real
// mail app runs, no Apple event is sent.
//
// The operations answer as the embedded scripts do: messages newest first,
// a search over the searchWindow most recent messages of the mailbox, a
// reply to the original found by its Message-ID inside that window. None
// of them changes a message (no read mark, no move, no deletion): only the
// scenario does, through the steps.
//
// The same fake stands for classic Outlook on Windows (E10-12): the
// scenario installs one mail app or the other (kind), and the bridge runs
// that app's scripts only, on the same operations.
type appleMailFake struct {
	mu        sync.Mutex
	kind      string // the account kind of the app installed: apple_mail or outlook_classic
	installed bool   // the app is on this computer (the bridge's detection)
	denied    bool   // the OS (Apple Mail, OSA error -1743) or the app (Outlook's programmatic-access warning) refuses Kleia the control of it
	accounts  []*appleAccount
	nextID    int

	runs []appleRun      // every script the bridge ran, in order
	sent []appleOutgoing // what Mail sent: new messages and replies
	// given are the files a send script was given to attach, as the app
	// read them when the script ran (E46-2).
	given []attachedCopy
}

// appleSearchWindow is how many of the most recent messages of a mailbox a
// search scans (ADR 0029).
const appleSearchWindow = 500

// appleAccount is an account of Apple Mail: id() is its stable UUID, name
// what the app shows.
type appleAccount struct {
	id, name string
	address  string
	inbox    []*appleMessage
	removed  bool // the user removed the account from Mail
}

// appleMessage is a message of a Mail mailbox. id is the app's own message
// id; messageID and references are its RFC 5322 headers.
type appleMessage struct {
	id         int
	from       string
	subject    string
	date       time.Time
	read       bool // readStatus
	text       string
	messageID  string
	references string
}

// appleRun is one run of an embedded script: its name and the JSON it was
// given as its only argument.
type appleRun struct {
	script string
	in     json.RawMessage
}

// appleOutgoing is a message Apple Mail sent. replyTo is the Message-ID of
// the original for a reply made with the app's own reply, empty for a new
// message; openingWindow is the reply's openingWindow option.
type appleOutgoing struct {
	account       string // the Mail account id
	to, cc, bcc   []string
	subject, text string
	replyTo       string
	openingWindow bool
}

// appleSearch is what a search filters on, every criterion optional.
type appleSearch struct {
	text, from    string
	since, before time.Time
	unread        bool
}

// What Apple Mail answers when it cannot do what it is asked. The seam
// maps them as the real bridge maps the app's errors.
var (
	errAppleDenied      = errors.New("fake Apple Mail: Kleia is not allowed to send Apple events to Mail (-1743)")
	errAppleUnavailable = errors.New("fake Apple Mail: Mail is not installed on this Mac")
	errAppleAccountGone = errors.New("fake Apple Mail: no account with this id")
	errAppleNotFound    = errors.New("fake Apple Mail: no such message")
	errAppleInvalid     = errors.New("fake Apple Mail: invalid argument")
)

func newAppleMailFake() *appleMailFake { return &appleMailFake{nextID: 1000} }

// The scenario's side.

// install puts the mail app of kind on this computer, with its accounts:
// their id is the column "id" (Apple Mail) or "store id" (classic Outlook).
func (m *appleMailFake) install(kind string, rows []map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.kind != "" && m.kind != kind {
		return fmt.Errorf("the scenario already installed the %s app", m.kind)
	}
	m.kind, m.installed = kind, true
	for _, r := range rows {
		id := cmp.Or(r["id"], r["store id"])
		if id == "" || r["address"] == "" {
			return fmt.Errorf("an account of the mail app needs an id and an address: %v", r)
		}
		m.accounts = append(m.accounts, &appleAccount{id: id, name: r["name"], address: r["address"]})
	}
	return nil
}

// is checks that the app the step names is the one the scenario installed.
func (m *appleMailFake) is(app string) error {
	kind, ok := mailApps[app]
	if !ok {
		return fmt.Errorf("no mail app %q", app)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.kind != kind {
		return fmt.Errorf("the step names %s, but the scenario installed %q", app, m.kind)
	}
	return nil
}

// mailApps are the mail apps the steps name, by their account kind.
var mailApps = map[string]string{
	"Apple Mail":      appleMailKind,
	"classic Outlook": outlookClassicKind,
}

// account finds a Mail account by its address, its name or its id, as the
// scenario names it.
func (m *appleMailFake) account(name string) (*appleAccount, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.accounts {
		if a.address == name || a.name == name || a.id == name {
			return a, nil
		}
	}
	return nil, fmt.Errorf("Apple Mail holds no account %q", name)
}

func (m *appleMailFake) hold(address string, msg *appleMessage) error {
	a, err := m.account(address)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextID++
	msg.id = m.nextID
	if msg.text == "" {
		msg.text = "Hello Alice."
	}
	if msg.messageID == "" {
		msg.messageID = fmt.Sprintf("<m%d@apple.test>", msg.id)
	}
	a.inbox = append(a.inbox, msg)
	return nil
}

// message finds a message of any account by its subject.
func (m *appleMailFake) message(subject string) (*appleMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.accounts {
		for _, msg := range a.inbox {
			if msg.subject == subject {
				return msg, nil
			}
		}
	}
	return nil, fmt.Errorf("Apple Mail holds no message %q", subject)
}

// remove deletes a message from its mailbox, as the user would in Mail.
func (m *appleMailFake) remove(subject string) error {
	msg, err := m.message(subject)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.accounts {
		a.inbox = slices.DeleteFunc(a.inbox, func(x *appleMessage) bool { return x == msg })
	}
	return nil
}

func (m *appleMailFake) set(f func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f()
}

// attachments are the files the send scripts were given to attach, as
// the app read them.
func (m *appleMailFake) attachments() []attachedCopy {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.given)
}

func (m *appleMailFake) snapshot() (runs []appleRun, sent []appleOutgoing) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.runs), slices.Clone(m.sent)
}

// Kleia's side: what the bridge does for each script.

// Record notes a script run with its JSON argument. The argument must be
// JSON: a script is never given script text (ADR 0029).
func (m *appleMailFake) Record(script string, in json.RawMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runs = append(m.runs, appleRun{script: script, in: slices.Clone(in)})
	if !json.Valid(in) {
		return fmt.Errorf("the script %s was given %q, not JSON", script, in)
	}
	return nil
}

// reachable is what every script meets first: Mail is there, and macOS
// lets Kleia control it.
func (m *appleMailFake) reachable() error {
	switch {
	case !m.installed:
		return errAppleUnavailable
	case m.denied:
		return errAppleDenied
	}
	return nil
}

func (m *appleMailFake) find(accountID string) (*appleAccount, error) {
	if err := m.reachable(); err != nil {
		return nil, err
	}
	for _, a := range m.accounts {
		if a.id == accountID && !a.removed {
			return a, nil
		}
	}
	return nil, errAppleAccountGone
}

// appleAccountInfo is an account as the accounts script reports it.
type appleAccountInfo struct {
	ID, Name  string
	Addresses []string
}

// Accounts lists the accounts of Mail (appleAccounts).
func (m *appleMailFake) Accounts() ([]appleAccountInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.reachable(); err != nil {
		return nil, err
	}
	var out []appleAccountInfo
	for _, a := range m.accounts {
		if !a.removed {
			out = append(out, appleAccountInfo{ID: a.id, Name: a.name, Addresses: []string{a.address}})
		}
	}
	return out, nil
}

// Inbox is the inbox of an account, newest first (appleList).
func (m *appleMailFake) Inbox(accountID string) ([]appleMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, err := m.find(accountID)
	if err != nil {
		return nil, err
	}
	return newestFirst(a.inbox), nil
}

// Message is one message of an account's inbox, by the app's id (appleGet,
// appleHeaders).
func (m *appleMailFake) Message(accountID string, id int) (appleMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, err := m.find(accountID)
	if err != nil {
		return appleMessage{}, err
	}
	for _, msg := range a.inbox {
		if msg.id == id {
			return *msg, nil
		}
	}
	return appleMessage{}, errAppleNotFound
}

// Source is the raw message, as Mail's source property gives it.
func (msg appleMessage) Source() []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\nTo: Alice <alice@example.test>\nSubject: %s\nDate: %s\nMessage-ID: %s\n",
		msg.from, msg.subject, msg.date.Format(time.RFC1123Z), msg.messageID)
	if msg.references != "" {
		fmt.Fprintf(&b, "References: %s\n", msg.references)
	}
	fmt.Fprintf(&b, "MIME-Version: 1.0\nContent-Type: text/plain; charset=utf-8\n\n%s\n", msg.text)
	return []byte(b.String())
}

// Search keeps, among the appleSearchWindow most recent messages of the
// account's inbox, those matching every criterion, newest first
// (appleSearch).
func (m *appleMailFake) Search(accountID string, q appleSearch) ([]appleMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, err := m.find(accountID)
	if err != nil {
		return nil, err
	}
	var out []appleMessage
	for _, msg := range window(a.inbox) {
		text := strings.ToLower(msg.subject + "\n" + msg.text)
		switch {
		case q.text != "" && !strings.Contains(text, strings.ToLower(q.text)),
			q.from != "" && !strings.Contains(strings.ToLower(msg.from), strings.ToLower(q.from)),
			!q.since.IsZero() && msg.date.Before(q.since),
			!q.before.IsZero() && !msg.date.Before(q.before),
			q.unread && msg.read:
			continue
		}
		out = append(out, msg)
	}
	return out, nil
}

// Send sends a new message from the account (appleSend, no original).
func (m *appleMailFake) Send(accountID string, out appleOutgoing) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := m.find(accountID); err != nil {
		return err
	}
	out.account, out.replyTo = accountID, ""
	m.sent = append(m.sent, out)
	return nil
}

// Reply replies, with the app's own reply, to the original whose
// Message-ID is out.replyTo among the appleSearchWindow most recent
// messages of the account's inbox, then sends it (appleSend, with an
// original). Nothing is sent when the original is not found.
func (m *appleMailFake) Reply(accountID string, out appleOutgoing) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, err := m.find(accountID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(window(a.inbox), func(msg appleMessage) bool { return msg.messageID == out.replyTo }) {
		return errAppleNotFound
	}
	out.account = accountID
	m.sent = append(m.sent, out)
	return nil
}

func newestFirst(msgs []*appleMessage) []appleMessage {
	out := make([]appleMessage, 0, len(msgs))
	for _, msg := range msgs {
		out = append(out, *msg)
	}
	slices.SortStableFunc(out, func(a, b appleMessage) int { return cmp.Compare(b.date.UnixNano(), a.date.UnixNano()) })
	return out
}

func window(msgs []*appleMessage) []appleMessage {
	out := newestFirst(msgs)
	if len(out) > appleSearchWindow {
		out = out[:appleSearchWindow]
	}
	return out
}

// attachedCopy is a file a send script was given to attach (E46-2): the
// path as the script received it, and what the app found there when the
// script ran.
type attachedCopy struct {
	path    string
	content []byte
	mode    os.FileMode // the file's permissions
	dirMode os.FileMode // its folder's permissions
}

// Attach reads the files a send script was given, as the script does
// before it attaches them (send.js, send.ps1): each an absolute path to an
// existing regular file, else the script fails with invalid_argument and
// the app sends nothing. The app reads the file then, while the script
// runs: what the steps check is what it found.
func (m *appleMailFake) Attach(paths []string) error {
	copies := make([]attachedCopy, 0, len(paths))
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			return fmt.Errorf("%w: the attachment %q is not an absolute path", errAppleInvalid, p)
		}
		info, err := os.Lstat(p)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("%w: the attachment %q is not a regular file", errAppleInvalid, p)
		}
		dir, err := os.Stat(filepath.Dir(p))
		if err != nil {
			return fmt.Errorf("%w: the folder of the attachment %q: %w", errAppleInvalid, p, err)
		}
		content, err := os.ReadFile(p) // #nosec G304 -- the path Kleia gave the fake app
		if err != nil {
			return fmt.Errorf("%w: the attachment %q: %w", errAppleInvalid, p, err)
		}
		copies = append(copies, attachedCopy{path: p, content: content, mode: info.Mode().Perm(), dirMode: dir.Mode().Perm()})
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.given = append(m.given, copies...)
	return nil
}
