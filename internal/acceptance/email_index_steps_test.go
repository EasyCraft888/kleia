package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"
	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/modules/builtin"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/email"
	imapadapter "github.com/easycraft/kleia/internal/modules/email/imap"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
	"github.com/easycraft/kleia/internal/registry"
)

// Email indexing steps (E24-3, ADR 0068): the knowledge indexer as the
// composition root wires it — real SQLite index, the email module's
// KnowledgeFeed among its feeds, the scopes of the settings — over the real
// IMAP adapter against an in-memory IMAP server on loopback TLS, one user
// per account, with the deterministic fake embedder. The search is
// knowledge.search, wrapped by the real security core, in the default scope.

// mailIndexDims are the dimensions of the fake embedder's vectors.
const mailIndexDims = 64

type emailIndexWorld struct {
	server   *emailWorld // the fake IMAP server, shared by the accounts
	accounts map[string]*mailAccount
	// others are the accounts of a kind the indexer cannot list yet
	// (gmail, outlook, apple_mail, outlook_classic), as config.yaml holds
	// them.
	others map[string]ports.AccountConfig
	// secrets are what Kleia reads; truth always holds the right
	// passwords, for the scenario's own look at the server.
	secrets, truth fakeSecrets

	dir      string
	index    *sqlite.Knowledge
	embedder *mailEmbedder
	ix       *knowledge.Indexer

	mu     sync.Mutex
	scopes []ports.KnowledgeScope
	// bodies are the bodies the scenario wrote, by subject.
	bodies map[string]string

	// people are the contacts of the scenario (E28-6), nil for none: a
	// feed of the indexer, and the resolver of the email rules naming a
	// contact or a group.
	people *peopleWorld
	// ignored are the taint sources the user's settings ignore; searched
	// is the last search's result, as the security core marked it.
	ignored  []ports.TaintSource
	searched command.Result
}

// mailAccount is an IMAP account of the scenario and its user on the fake
// server.
type mailAccount struct {
	id, username string
	user         *imapmemserver.User
	folders      []string
}

// mailEmbedder is the fake embedder; it can stop the pass that asks it for
// its stopAt-th document embedding, as a shutdown would.
type mailEmbedder struct {
	*embeddertest.Embedder
	mu       sync.Mutex
	requests int
	stopAt   int // 0: never
	stop     context.CancelFunc
}

func (e *mailEmbedder) Embed(ctx context.Context, p ports.EmbedPurpose, texts []string) ([][]float32, error) {
	if p == ports.EmbedDocument {
		e.mu.Lock()
		e.requests++
		stop := e.stopAt > 0 && e.requests == e.stopAt && e.stop != nil
		e.mu.Unlock()
		if stop {
			e.stop()
			return nil, fmt.Errorf("fake: stopped: %w", context.Canceled)
		}
	}
	return e.Embedder.Embed(ctx, p, texts) //nolint:wrapcheck // the fake's own errors
}

// documents are the texts embedded as documents, every pass of the
// scenario included.
func (e *mailEmbedder) documents() []string {
	var out []string
	for _, c := range e.Calls() {
		if c.Purpose == ports.EmbedDocument {
			out = append(out, c.Texts...)
		}
	}
	return out
}

// unindexable is the mailbox of an account kind the scenario does not
// reach (Gmail, Outlook, a mail app): it has no IDLister, and every read
// fails.
type unindexable struct{}

var errNotReached = errors.New("fake: this mailbox is not reached by the email indexing scenarios")

func (unindexable) List(context.Context, email.Query) ([]email.Summary, error) {
	return nil, errNotReached
}

func (unindexable) Search(context.Context, email.SearchQuery) ([]email.Summary, error) {
	return nil, errNotReached
}

func (unindexable) Get(context.Context, email.MessageID) (email.Message, error) {
	return email.Message{}, errNotReached
}

func (unindexable) Headers(context.Context, email.MessageID) (email.Headers, error) {
	return email.Headers{}, errNotReached
}

var eiw *emailIndexWorld

func initEmailIndex(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		eiw = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if eiw == nil {
			return ctx, nil
		}
		err := eiw.server.close()
		if eiw.index != nil {
			err = errors.Join(err, eiw.index.Close())
		}
		return ctx, errors.Join(err, os.RemoveAll(eiw.dir))
	})
	world := func() (*emailIndexWorld, error) {
		if eiw != nil {
			return eiw, nil
		}
		dir, err := os.MkdirTemp("", "kleia-email-index-")
		if err != nil {
			return nil, fmt.Errorf("temporary folder: %w", err)
		}
		w := &emailIndexWorld{
			server:   &emailWorld{mem: imapmemserver.New(), secrets: fakeSecrets{}},
			accounts: map[string]*mailAccount{}, others: map[string]ports.AccountConfig{},
			secrets: fakeSecrets{}, truth: fakeSecrets{}, dir: dir, bodies: map[string]string{},
			embedder: &mailEmbedder{Embedder: embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: mailIndexDims})},
		}
		eiw = w
		if err := w.server.start(implicitTLS); err != nil {
			return nil, err
		}
		return w, nil
	}
	existing := func() (*emailIndexWorld, error) {
		if eiw == nil {
			return nil, errors.New("no mail: the Background declares it")
		}
		return eiw, nil
	}

	// The mailboxes.
	step(sc, `^the IMAP account "([^"]+)" of "([^"]+)" holds the mails:$`, func(id, username string, table *godog.Table) error {
		w, err := world()
		if err != nil {
			return err
		}
		acc, err := w.addAccount(id, username)
		if err != nil {
			return err
		}
		return w.appendTable(acc, "", table)
	})
	step(sc, `^the INBOX of "([^"]+)" also holds the mails:$`, func(id string, table *godog.Table) error {
		w, err := existing()
		if err != nil {
			return err
		}
		acc, err := w.account(id)
		if err != nil {
			return err
		}
		return w.appendTable(acc, emailInbox, table)
	})
	step(sc, `^the INBOX of "([^"]+)" also holds the message "([^"]+\.eml)"$`, func(id, name string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		acc, err := w.account(id)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(filepath.Join(emailFixtures, name))
		if err != nil {
			return fmt.Errorf("fixture: %w", err)
		}
		return acc.append(emailInbox, raw, time.Time{})
	})
	step(sc, `^the mail "([^"]+)" was deleted from the INBOX of "([^"]+)"$`, func(subject, id string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		acc, err := w.account(id)
		if err != nil {
			return err
		}
		return acc.delete(subject)
	})
	step(sc, `^the server of "([^"]+)" now refuses its login$`, func(id string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		if _, err := w.account(id); err != nil {
			return err
		}
		w.secrets[accountPassword(id)] = emailWrongPassword
		return nil
	})
	step(sc, `^the email accounts "([^"]+)" \(Apple Mail\) and "([^"]+)" \(classic Outlook\) are configured$`,
		func(mac, desk string) error {
			w, err := existing()
			if err != nil {
				return err
			}
			w.others[mac] = accountConfig(email.KindAppleMail, map[string]any{"appAccount": "mail-account-1", "address": mac + "@icloud.test"})
			w.others[desk] = accountConfig(email.KindOutlookClassic, map[string]any{"appAccount": "0A1B2C", "address": desk + "@office.test"})
			return nil
		})

	// The scope.
	step(sc, `^the default scope holds the mail of the account "([^"]+)" with the rules:$`, func(id string, table *godog.Table) error {
		w, err := existing()
		if err != nil {
			return err
		}
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		src := ports.KnowledgeScopeSource{Kind: ports.KnowledgeEmail, Ref: id}
		for _, r := range rows {
			rule := ports.KnowledgeRule{Dimension: r["dimension"], Value: r["value"]}
			switch r["rule"] {
			case "include":
				src.Include = append(src.Include, rule)
			case "exclude":
				src.Exclude = append(src.Exclude, rule)
			default:
				return fmt.Errorf("unknown rule %q", r["rule"])
			}
		}
		return w.addSources(src)
	})
	step(sc, `^the default scope also holds the mail of the accounts? (.+)$`, func(names string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		ids := quotedNames.FindAllStringSubmatch(names, -1)
		if len(ids) == 0 {
			return fmt.Errorf("no account named in %q", names)
		}
		var srcs []ports.KnowledgeScopeSource
		for _, m := range ids {
			srcs = append(srcs, ports.KnowledgeScopeSource{Kind: ports.KnowledgeEmail, Ref: m[1]})
		}
		return w.addSources(srcs...)
	})

	// The settings service (on the E16-8 settings world): an email source
	// added on an account the settings do not declare is refused at save.
	step(sc, `^the user adds the mail of the account "([^"]+)" to the scope "([^"]+)"$`, func(account, name string) error {
		if ksv == nil {
			return errors.New("no settings: the Background declares them")
		}
		for _, s := range ksv.store.Current().Knowledge.Scopes {
			if s.Name == name {
				ksv.err = ksv.service.AddEmailSource(s.ID, ports.KnowledgeScopeSource{Kind: ports.KnowledgeEmail, Ref: account})
				return nil
			}
		}
		return fmt.Errorf("no scope %q", name)
	})

	// The passes.
	step(sc, `^the indexer (?:indexes|indexed) the mail$`, func(ctx context.Context) error {
		w, err := existing()
		if err != nil {
			return err
		}
		return w.pass(ctx)
	})
	step(sc, `^the indexing pass was stopped while it embedded its second mail$`, func(ctx context.Context) error {
		w, err := existing()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		w.embedder.mu.Lock()
		w.embedder.requests, w.embedder.stopAt, w.embedder.stop = 0, 2, cancel
		w.embedder.mu.Unlock()
		err = w.pass(ctx)
		w.embedder.mu.Lock()
		w.embedder.stopAt, w.embedder.stop = 0, nil
		w.embedder.mu.Unlock()
		if err != nil {
			return err
		}
		if n := len(w.embedder.documents()); n != 1 {
			return fmt.Errorf("the stopped pass embedded %d chunks, want the first mail only", n)
		}
		return nil
	})
	step(sc, `^Kleia restarts and the indexer indexes the mail$`, func(ctx context.Context) error {
		w, err := existing()
		if err != nil {
			return err
		}
		if w.index != nil {
			if err := w.index.Close(); err != nil {
				return fmt.Errorf("close the index: %w", err)
			}
		}
		w.index, w.ix = nil, nil
		return w.pass(ctx)
	})

	// What the index holds.
	step(sc, `^the index holds exactly the mails:$`, func(ctx context.Context, table *godog.Table) error {
		w, err := existing()
		if err != nil {
			return err
		}
		got, err := w.indexedSubjects(ctx)
		if err != nil {
			return err
		}
		var want []string
		for _, row := range table.Rows {
			want = append(want, row.Cells[0].Value)
		}
		slices.Sort(want)
		if !slices.Equal(got, want) {
			return fmt.Errorf("the index holds the mails %q, want %q", got, want)
		}
		return nil
	})
	step(sc, `^the index holds no mail$`, func(ctx context.Context) error {
		w, err := existing()
		if err != nil {
			return err
		}
		got, err := w.indexedSubjects(ctx)
		if err != nil {
			return err
		}
		if len(got) != 0 {
			return fmt.Errorf("the index holds the mails %q", got)
		}
		return nil
	})
	step(sc, `^a knowledge search for "([^"]+)" finds the mail "([^"]+)"$`, func(ctx context.Context, q, subject string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		results, err := w.search(ctx, q)
		if err != nil {
			return err
		}
		var found []string
		for _, r := range results {
			if r.Kind != ports.KnowledgeEmail {
				continue
			}
			s, err := w.subjectOf(ctx, r.Source)
			if err != nil {
				return err
			}
			if s == subject && strings.Contains(strings.ToLower(r.Text), strings.ToLower(q)) {
				return nil
			}
			found = append(found, s)
		}
		return fmt.Errorf("the search for %q found the mails %q, not %q with the word", q, found, subject)
	})
	step(sc, `^a knowledge search for "([^"]+)" finds no mail$`, func(ctx context.Context, q string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		results, err := w.search(ctx, q)
		if err != nil {
			return err
		}
		// The vector search always ranks the nearest chunks: a mail that
		// holds the word is what the search must not find.
		for _, r := range results {
			if r.Kind == ports.KnowledgeEmail && strings.Contains(strings.ToLower(r.Text), strings.ToLower(q)) {
				return fmt.Errorf("the search for %q found the mail %s: %q", q, r.Source, r.Text)
			}
		}
		return nil
	})

	// What the embedder received.
	step(sc, `^the embedder never received any of the texts:$`, func(table *godog.Table) error {
		w, err := existing()
		if err != nil {
			return err
		}
		docs := w.embedder.documents()
		if len(docs) == 0 {
			return errors.New("the embedder received no document at all")
		}
		for _, row := range table.Rows {
			text := row.Cells[0].Value
			for _, d := range docs {
				if strings.Contains(d, text) {
					return fmt.Errorf("the embedder received %q in %q", text, d)
				}
			}
		}
		return nil
	})
	step(sc, `^the embedder received the text "([^"]+)" exactly once$`, func(text string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		if n := countContaining(w.embedder.documents(), text); n != 1 {
			return fmt.Errorf("the embedder received %q %d times, want once", text, n)
		}
		return nil
	})
	step(sc, `^the embedder received each of these mails exactly once:$`, func(table *godog.Table) error {
		w, err := existing()
		if err != nil {
			return err
		}
		docs := w.embedder.documents()
		for _, row := range table.Rows {
			subject := row.Cells[0].Value
			body, ok := w.bodies[subject]
			if !ok {
				return fmt.Errorf("the scenario wrote no mail %q", subject)
			}
			if n := countContaining(docs, body); n != 1 {
				return fmt.Errorf("the mail %q was embedded %d times, want once", subject, n)
			}
		}
		return nil
	})

	// The progress.
	step(sc, `^the pass ended idle, with no failure$`, func() error {
		w, err := existing()
		if err != nil {
			return err
		}
		if p := w.ix.Progress(); p.State != knowledge.Idle || p.Error != "" || len(p.Failures) != 0 {
			return fmt.Errorf("progress %+v", p)
		}
		return nil
	})
	step(sc, `^the pass ended idle, with the failures:$`, func(table *godog.Table) error {
		w, err := existing()
		if err != nil {
			return err
		}
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		p := w.ix.Progress()
		if p.State != knowledge.Idle || p.Error != "" {
			return fmt.Errorf("the pass did not end idle: %+v", p)
		}
		var got, want []string
		for _, f := range p.Failures {
			got = append(got, fmt.Sprintf("%s %s %s", f.Kind, f.Account, f.Code))
		}
		for _, r := range rows {
			want = append(want, fmt.Sprintf("%s %s %s", r["kind"], r["account"], r["code"]))
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			return fmt.Errorf("failures %q, want %q", got, want)
		}
		return nil
	})
}

// quotedNames finds the quoted names of a step.
var quotedNames = regexp.MustCompile(`"([^"]+)"`)

func countContaining(texts []string, s string) int {
	n := 0
	for _, t := range texts {
		n += strings.Count(t, s)
	}
	return n
}

func accountConfig(kind string, cfg map[string]any) ports.AccountConfig {
	raw, _ := json.Marshal(cfg)
	return ports.AccountConfig{Kind: kind, Config: raw}
}

// The mailboxes, on the fake server.

func (w *emailIndexWorld) addAccount(id, username string) (*mailAccount, error) {
	if _, ok := w.accounts[id]; ok {
		return nil, fmt.Errorf("the account %q is declared twice", id)
	}
	user := imapmemserver.NewUser(username, emailPassword)
	if err := user.Create(emailInbox, nil); err != nil {
		return nil, fmt.Errorf("inbox of %s: %w", id, err)
	}
	w.server.mem.AddUser(user)
	acc := &mailAccount{id: id, username: username, user: user, folders: []string{emailInbox}}
	w.accounts[id] = acc
	w.secrets[accountPassword(id)] = emailPassword
	w.truth[accountPassword(id)] = emailPassword
	return acc, nil
}

func (w *emailIndexWorld) account(id string) (*mailAccount, error) {
	acc, ok := w.accounts[id]
	if !ok {
		return nil, fmt.Errorf("no IMAP account %q", id)
	}
	return acc, nil
}

// appendTable appends the mails of a table (folder, from, subject, date,
// body) to the account; folder, when given, replaces the table's column.
func (w *emailIndexWorld) appendTable(acc *mailAccount, folder string, table *godog.Table) error {
	rows, err := tableRows(table)
	if err != nil {
		return err
	}
	for _, r := range rows {
		date, err := time.Parse(time.RFC3339, r["date"])
		if err != nil {
			return fmt.Errorf("date %q: %w", r["date"], err)
		}
		f := folder
		if f == "" {
			f = r["folder"]
		}
		body := strings.ReplaceAll(r["body"], `\n`, "\n")
		w.bodies[r["subject"]] = strings.TrimSuffix(body, ".")
		raw := []byte(strings.Replace(string(rawMessage(r["from"], r["subject"], date, body, false)),
			"To: Alice <alice@example.test>", "To: Alice <"+acc.username+">", 1))
		if err := acc.append(f, raw, date); err != nil {
			return err
		}
	}
	return nil
}

// append stores a message in a folder of the account, created if needed,
// as the server would have received it: CRLF line endings, in arrival
// order.
func (a *mailAccount) append(folder string, raw []byte, received time.Time) error {
	if !slices.Contains(a.folders, folder) {
		if err := a.user.Create(folder, nil); err != nil {
			return fmt.Errorf("folder %s of %s: %w", folder, a.id, err)
		}
		a.folders = append(a.folders, folder)
	}
	raw = bytes.ReplaceAll(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), []byte("\n"), []byte("\r\n"))
	if _, err := a.user.Append(folder, bytes.NewReader(raw), &imap.AppendOptions{Time: received}); err != nil {
		return fmt.Errorf("append to %s of %s: %w", folder, a.id, err)
	}
	return nil
}

// delete deletes the message with this subject from the inbox, as another
// mail client would: flagged \Deleted, then expunged.
func (a *mailAccount) delete(subject string) error {
	sess := imapmemserver.NewUserSession(a.user)
	defer func() { _ = sess.Close() }()
	if _, err := sess.Select(emailInbox, nil); err != nil {
		return fmt.Errorf("select %s of %s: %w", emailInbox, a.id, err)
	}
	found, err := sess.Search(imapserver.NumKindUID, &imap.SearchCriteria{
		Header: []imap.SearchCriteriaHeaderField{{Key: "Subject", Value: subject}},
	}, &imap.SearchOptions{})
	if err != nil {
		return fmt.Errorf("search %q: %w", subject, err)
	}
	uids := found.AllUIDs()
	if len(uids) == 0 {
		return fmt.Errorf("no message %q in the account %q to delete", subject, a.id)
	}
	set := imap.UIDSetNum(uids...)
	flags := &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagDeleted}}
	if err := sess.Store(nil, set, flags, nil); err != nil {
		return fmt.Errorf("flag %q deleted: %w", subject, err)
	}
	if err := sess.Expunge(nil, &set); err != nil {
		return fmt.Errorf("expunge %q: %w", subject, err)
	}
	return nil
}

// The settings, as config.yaml would hold them.

func (w *emailIndexWorld) settings() ports.Settings {
	accounts := make(map[string]ports.AccountConfig, len(w.accounts)+len(w.others))
	for id, a := range w.accounts {
		accounts[id] = accountConfig(email.KindIMAPSMTP, map[string]any{
			"username": a.username,
			"address":  a.username,
			"imap":     map[string]any{"host": "127.0.0.1", "port": w.server.account.Port, "security": "tls"},
			"smtp":     map[string]any{"host": "127.0.0.1", "port": unusedSMTPPort, "security": "tls"},
		})
	}
	for id, a := range w.others {
		accounts[id] = a
	}
	return ports.Settings{
		Modules: map[string]ports.ModuleConfig{
			email.ID: {Enabled: true, Config: json.RawMessage(`{}`), Accounts: accounts},
		},
		Knowledge: w.knowledge(),
	}
}

// knowledge are the scopes of the scenario: the default one.
func (w *emailIndexWorld) knowledge() ports.KnowledgeSettings {
	w.mu.Lock()
	defer w.mu.Unlock()
	scopes := make([]ports.KnowledgeScope, len(w.scopes))
	for i, s := range w.scopes {
		scopes[i] = ports.KnowledgeScope{ID: s.ID, Name: s.Name, Sources: slices.Clone(s.Sources)}
	}
	if len(scopes) == 0 {
		scopes = []ports.KnowledgeScope{scope.Default(nil)}
	}
	return ports.KnowledgeSettings{Scopes: scopes, DefaultScope: scope.DefaultID}
}

// addSources adds sources to the default scope; the settings refuse a
// scope Validate refuses.
func (w *emailIndexWorld) addSources(srcs ...ports.KnowledgeScopeSource) error {
	k := w.knowledge()
	k.Scopes[0].Sources = append(k.Scopes[0].Sources, srcs...)
	if err := scope.Validate(k); err != nil {
		return fmt.Errorf("the settings refuse the scope: %w", err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.scopes = k.Scopes
	return nil
}

// openIMAP is the opener of the imap_smtp kind: the real IMAP adapter,
// trusting the fake server's certificate, reading its passwords from
// secrets.
func (w *emailIndexWorld) openIMAP(secrets fakeSecrets) func(email.Account) (email.Mailbox, error) {
	return func(acc email.Account) (email.Mailbox, error) {
		tc, err := testCertificate()
		if err != nil {
			return nil, err
		}
		mb, err := imapadapter.New(acc, secrets, imapadapter.WithRootCAs(tc.cert.Leaf))
		if err != nil {
			return nil, fmt.Errorf("new IMAP mailbox: %w", err)
		}
		return mb, nil
	}
}

// emailDeps are the email module's dependencies as cmd/assistant wires
// them; the kinds the scenarios do not reach open a mailbox with no
// IDLister.
func (w *emailIndexWorld) emailDeps() email.Deps {
	other := func(email.Account) (email.Mailbox, error) { return unindexable{}, nil }
	return email.Deps{
		Settings: w.settings,
		Open: map[string]func(email.Account) (email.Mailbox, error){
			email.KindIMAPSMTP:       w.openIMAP(w.secrets),
			email.KindGmail:          other,
			email.KindOutlook:        other,
			email.KindAppleMail:      other,
			email.KindOutlookClassic: other,
		},
	}
}

// The indexer and the search.

func (w *emailIndexWorld) pass(ctx context.Context) error {
	if w.index == nil {
		idx, err := sqlite.OpenKnowledge(ctx, filepath.Join(w.dir, "knowledge.db"), nil)
		if err != nil {
			return fmt.Errorf("open the index: %w", err)
		}
		w.index = idx
	}
	if w.ix == nil {
		feeds := []ports.KnowledgeFeed{email.NewFeed(w.emailDeps())}
		if w.people != nil {
			feeds = append(feeds, contacts.NewFeed(w.people.deps()))
		}
		w.ix = knowledge.New(knowledge.Deps{
			Index:    w.index,
			Embedder: func() (ports.Embedder, error) { return w.embedder, nil },
			Sources:  func() []scope.FileSource { return scope.FileSources(w.knowledge()) },
			Scopes:   func() []ports.KnowledgeScope { return w.knowledge().Scopes },
			Feeds:    feeds,
			Contacts: w.people.rules(),
			Code:     embedder.Code,
		})
	}
	_ = w.ix.Run(ctx) // a failure is in the progress
	return nil
}

// search calls knowledge.search through the security core, in the default
// scope, as the model would.
func (w *emailIndexWorld) search(ctx context.Context, q string) ([]knowledge.Result, error) {
	if w.index == nil {
		return nil, errors.New("no pass made: there is no index to search")
	}
	p, err := policy.WithDefaults(nil, knowledge.Defaults()...)
	if err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	if p, err = p.WithContamination(ports.ContaminationSettings{Ignored: w.ignored}); err != nil {
		return nil, fmt.Errorf("contamination: %w", err)
	}
	core, err := command.NewCore(command.Deps{
		Policy: p, Approver: &commandtest.Approver{Log: &commandtest.Log{}},
		Journal: &commandtest.Journal{Log: &commandtest.Log{}}, Timeout: agentToolTimeout,
	})
	if err != nil {
		return nil, fmt.Errorf("core: %w", err)
	}
	cmd, err := core.Wrap(knowledge.NewSearch(knowledge.SearchDeps{
		Index:    w.index,
		Embedder: func() (ports.Embedder, error) { return w.embedder, nil },
		Scope:    func(context.Context) (ports.KnowledgeScope, error) { return scope.Active(w.knowledge()), nil },
		Contacts: w.people.rules(),
	}))
	if err != nil {
		return nil, fmt.Errorf("wrap: %w", err)
	}
	tools := registry.New()
	if err := builtin.New(tools, builtin.Module{Manifest: knowledge.Manifest(), Commands: []*command.Command{cmd}}).
		Apply(ports.Settings{}); err != nil {
		return nil, fmt.Errorf("modules: %w", err)
	}
	args, _ := json.Marshal(map[string]any{"query": q, "limit": 20}) // the most knowledge.search returns
	res, err := tools.Execute(ctx, command.Invocation{Conversation: "conversation"},
		ports.ToolCall{ID: "k-1", Name: knowledge.SearchName, Args: args})
	if err != nil {
		return nil, fmt.Errorf("knowledge.search: %w", err)
	}
	if res.Status != command.StatusSuccess {
		return nil, fmt.Errorf("knowledge.search: status %s (%s)", res.Status, res.Note)
	}
	w.searched = res
	if len(res.Output.Data) == 0 {
		return nil, nil // "No passage matches"
	}
	var data knowledge.Results
	if err := json.Unmarshal(res.Output.Data, &data); err != nil {
		return nil, fmt.Errorf("data %s: %w", res.Output.Data, err)
	}
	return data.Results, nil
}

// indexedSubjects are the subjects of the indexed mails, sorted.
func (w *emailIndexWorld) indexedSubjects(ctx context.Context) ([]string, error) {
	if w.index == nil {
		return nil, errors.New("no pass made: there is no index")
	}
	sources, err := w.index.Sources(ctx)
	if err != nil {
		return nil, fmt.Errorf("indexed sources: %w", err)
	}
	var out []string
	for _, s := range sources {
		if s.Kind != ports.KnowledgeEmail {
			continue
		}
		subject, err := w.subjectOf(ctx, s.Ref)
		if err != nil {
			return nil, err
		}
		out = append(out, subject)
	}
	slices.Sort(out)
	return out, nil
}

// subjectOf reads, on the server, the subject of the mail an index
// reference names (email.read's reference, ADR 0019), with the right
// password whatever Kleia holds.
func (w *emailIndexWorld) subjectOf(ctx context.Context, ref string) (string, error) {
	id, _, msg, err := email.ParseRef(ref)
	if err != nil {
		return "", fmt.Errorf("the reference %q is not an email reference: %w", ref, err)
	}
	acc, err := w.account(id)
	if err != nil {
		return "", fmt.Errorf("the reference %q: %w", ref, err)
	}
	mb, err := w.openIMAP(w.truth)(email.Account{
		Host: "127.0.0.1", Port: w.server.account.Port, Security: email.SecurityTLS,
		Username: acc.username, Password: accountPassword(id),
	})
	if err != nil {
		return "", err
	}
	m, err := mb.Get(ctx, msg)
	if err != nil {
		return "", fmt.Errorf("read the indexed mail %q on the server: %w", ref, err)
	}
	return m.Subject, nil
}
