package acceptance_test

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"
	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// Email attachments steps (E24-6, ADR 0068 § Attachments), on the email
// index world (email_index_steps_test.go): the same in-memory IMAP server,
// restarted with sessions that record every part a client fetches; the
// same real indexer, SQLite index and fake embedder, given the document
// analysis router of indexed_documents_steps_test.go over its fake modules
// (indexReader), and the settings parsed from config.yaml keys by the real
// yamlconfig. The steps only drive the mailbox, the settings, the pass,
// knowledge.search and the progress; never the feed's port.

// attachmentMailDate is the date of every mail these steps write: the
// email source of the scenarios has no since rule, so it is only data.
var attachmentMailDate = time.Date(2026, 3, 15, 9, 0, 0, 0, time.UTC)

// attachmentRef ends the reference of an indexed attachment: "#<rank>".
var attachmentRef = regexp.MustCompile(`#(\d+)$`)

// mailAttachment is an attachment the scenario wrote: its mail, its rank
// in the mail (1-based) and its MIME part path on the server.
type mailAttachment struct {
	subject string
	rank    int
	part    []int
}

// emailAttachmentsWorld is what the scenarios add to the email index world.
type emailAttachmentsWorld struct {
	docs    *indexedDocuments
	fetches *fetchLog
	// knowledge are the knowledge settings parsed from config.yaml, the
	// scopes left to the email index world.
	knowledge   ports.KnowledgeSettings
	attachments map[string]mailAttachment // by file name
}

var eaw *emailAttachmentsWorld

// fetchLog records the body sections the fake server was asked for.
type fetchLog struct {
	mu      sync.Mutex
	fetches []fetched
}

type fetched struct {
	mailbox string
	uids    imap.UIDSet // nil: a fetch by sequence numbers
	parts   [][]int     // the part paths whose bytes are sent
}

func (l *fetchLog) add(f fetched) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fetches = append(l.fetches, f)
}

// asked says whether a fetch sent the bytes of the part at path of the
// message uid of mailbox: a section of that part, of one of its parents,
// or of the whole message. A fetch by sequence numbers is counted, the
// adapter fetches by UID.
func (l *fetchLog) asked(mailbox string, uid imap.UID, path []int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, f := range l.fetches {
		if f.mailbox != mailbox || (f.uids != nil && !f.uids.Contains(uid)) {
			continue
		}
		for _, p := range f.parts {
			if len(p) <= len(path) && slices.Equal(p, path[:len(p)]) {
				return true
			}
		}
	}
	return false
}

// recordingSession records the parts a client fetches.
type recordingSession struct {
	*countingSession
	log      *fetchLog
	selected string
}

func (s *recordingSession) Select(mailbox string, options *imap.SelectOptions) (*imap.SelectData, error) {
	data, err := s.countingSession.Select(mailbox, options)
	if err == nil {
		s.selected = mailbox
	}
	return data, err //nolint:wrapcheck // the server maps its own errors
}

func (s *recordingSession) Fetch(w *imapserver.FetchWriter, numSet imap.NumSet, options *imap.FetchOptions) error {
	f := fetched{mailbox: s.selected}
	if uids, ok := numSet.(imap.UIDSet); ok {
		f.uids = uids
	}
	for _, b := range options.BodySection {
		// HEADER, HEADER.FIELDS and MIME sections hold headers, not the
		// bytes of the part.
		if b.Specifier == imap.PartSpecifierNone || b.Specifier == imap.PartSpecifierText {
			f.parts = append(f.parts, slices.Clone(b.Part))
		}
	}
	for _, b := range options.BinarySection {
		f.parts = append(f.parts, slices.Clone(b.Part))
	}
	s.log.add(f)
	return s.countingSession.Fetch(w, numSet, options) //nolint:wrapcheck // the server maps its own errors
}

// recordFetches restarts the fake server of the email index world, on a new
// port and the same mailboxes, with sessions that record what is fetched.
func recordFetches(w *emailWorld, l *fetchLog) error {
	if err := w.close(); err != nil {
		return err
	}
	tc, err := testCertificate()
	if err != nil {
		return err
	}
	opts := &imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			sess, ok := w.mem.NewSession().(imapserver.SessionIMAP4rev2)
			if !ok {
				return nil, nil, errors.New("imapmemserver session without IMAP4rev2")
			}
			counting := &countingSession{SessionIMAP4rev2: sess, logins: &w.logins, folders: &w.folders}
			return &recordingSession{countingSession: counting, log: l}, nil, nil
		},
		Caps:   w.folders.caps(),
		Logger: log.New(discard{}, "", 0),
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	ln = tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{tc.cert}, MinVersion: tls.VersionTLS12})
	w.listener = ln
	srv := imapserver.New(opts)
	w.server = srv
	go func() { _ = srv.Serve(ln) }()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return fmt.Errorf("listener address %v", ln.Addr())
	}
	w.account.Host, w.account.Port = addr.IP.String(), addr.Port
	return nil
}

// parseKnowledge is the knowledge settings of this config.yaml, as Kleia
// reads them.
func parseKnowledge(yaml string) (ports.KnowledgeSettings, error) {
	s, problems := yamlconfig.Parse([]byte("version: 1\n" + yaml))
	if len(problems) != 0 {
		return ports.KnowledgeSettings{}, fmt.Errorf("the settings refuse %q: %s", yaml, strings.Join(problems, "; "))
	}
	return s.Knowledge, nil
}

// withAttachmentLimits gives the indexer the settings of the email
// attachments, which it reads itself at each pass, as cmd/assistant wires
// them: knowledge.email_attachments, parsed by yamlconfig.
func withAttachmentLimits(d *knowledge.Deps, settings func() ports.Settings) {
	d.AttachmentLimits = func() ports.KnowledgeAttachmentLimits { return settings().Knowledge.EmailAttachments }
}

func initEmailAttachments(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		eaw = nil
		return ctx, nil
	})
	world := func() (*emailIndexWorld, *emailAttachmentsWorld, error) {
		if eiw == nil {
			return nil, nil, errors.New("no mail: the Background declares it")
		}
		if eaw != nil {
			return eiw, eaw, nil
		}
		k, err := parseKnowledge("")
		if err != nil {
			return nil, nil, err
		}
		a := &emailAttachmentsWorld{
			docs:      &indexedDocuments{modules: map[string]*indexReader{}},
			fetches:   &fetchLog{},
			knowledge: k, attachments: map[string]mailAttachment{},
		}
		if err := recordFetches(eiw.server, a.fetches); err != nil {
			return nil, nil, err
		}
		eaw = a
		return eiw, a, nil
	}
	appendMail := func(id, subject, from, body string, files []attachmentFile) error {
		w, a, err := world()
		if err != nil {
			return err
		}
		acc, err := w.account(id)
		if err != nil {
			return err
		}
		for i, f := range files {
			if _, ok := a.attachments[f.name]; ok {
				return fmt.Errorf("the attachment %q is written twice", f.name)
			}
			// Part 1 is the text of the mail, then each attachment.
			a.attachments[f.name] = mailAttachment{subject: subject, rank: i + 1, part: []int{i + 2}}
		}
		raw, err := mailWithAttachments(from, acc.username, subject, body, files)
		if err != nil {
			return err
		}
		return acc.append(emailInbox, raw, attachmentMailDate)
	}
	pass := func(ctx context.Context) error {
		w, a, err := world()
		if err != nil {
			return err
		}
		return a.pass(ctx, w)
	}

	// The document analysis.
	step(sc, `^the document analysis reads PDF and Office attachments with the module "([^"]+)", on this computer$`, func(id string) error {
		_, a, err := world()
		if err != nil {
			return err
		}
		a.docs.module(id, false)
		a.docs.settings.Routes = map[ports.DocumentType][]string{ports.DocumentPDF: {id}, ports.DocumentOffice: {id}}
		return nil
	})
	step(sc, `^the document analysis reads PDF attachments only with the module "([^"]+)", on another computer, never consented to$`, func(id string) error {
		_, a, err := world()
		if err != nil {
			return err
		}
		a.docs.module(id, true)
		a.docs.settings.Routes[ports.DocumentPDF] = []string{id}
		delete(a.docs.settings.ConsentedAt, id)
		return nil
	})

	// The settings, as config.yaml holds them.
	step(sc, `^email attachments are limited to (\d+) MiB and to the types "([^"]+)"$`, func(mib int, types string) error {
		_, a, err := world()
		if err != nil {
			return err
		}
		var list []string
		for t := range strings.SplitSeq(types, ",") {
			list = append(list, strconv.Quote(strings.TrimSpace(t)))
		}
		k, err := parseKnowledge(fmt.Sprintf("knowledge:\n  email_attachments:\n    max_mib: %d\n    types: [%s]\n",
			mib, strings.Join(list, ", ")))
		if err != nil {
			return err
		}
		a.knowledge = k
		return nil
	})

	// The mailbox.
	step(sc, `^the INBOX of "([^"]+)" also holds the mail "([^"]+)" from "([^"]+)", saying "([^"]+)", with the attachments:$`,
		func(id, subject, from, body string, table *godog.Table) error {
			rows, err := tableRows(table)
			if err != nil {
				return err
			}
			files := make([]attachmentFile, 0, len(rows))
			for _, r := range rows {
				data, err := fakeDocument(r["file"], []string{r["text"]})
				if err != nil {
					return err
				}
				if size := r["size"]; size != "" {
					mib, err := strconv.Atoi(strings.TrimSuffix(size, " MiB"))
					if err != nil {
						return fmt.Errorf("size %q: %w", size, err)
					}
					data = paddedPDF(data, mib<<20)
				}
				files = append(files, attachmentFile{name: r["file"], data: data})
			}
			return appendMail(id, subject, from, body, files)
		})
	step(sc, `^the INBOX of "([^"]+)" also holds the mail "([^"]+)" from "([^"]+)", saying "([^"]+)", with the PDF "([^"]+)" protected by a password$`,
		func(id, subject, from, body, file string) error {
			data := []byte("%PDF-1.7\n" + pdfFile + file + "\n" + pdfEncrypted + "\n%%EOF\n")
			return appendMail(id, subject, from, body, []attachmentFile{{name: file, data: data}})
		})

	// The passes.
	step(sc, `^the indexer indexes the mail and its attachments$`, pass)
	step(sc, `^the indexer indexed the mail and the attachment "([^"]+)" of "([^"]+)"$`, func(ctx context.Context, file, subject string) error {
		if err := pass(ctx); err != nil {
			return err
		}
		w, a, err := world()
		if err != nil {
			return err
		}
		at, err := a.attachment(file, subject)
		if err != nil {
			return err
		}
		refs, err := a.indexedAttachments(ctx, w)
		if err != nil {
			return err
		}
		for _, ref := range refs {
			if ok, err := a.names(ctx, w, ref, at); err != nil || ok {
				return err
			}
		}
		return fmt.Errorf("the pass did not index %s of %q: attachments %q, progress %+v", file, subject, refs, w.ix.Progress())
	})

	// What the search finds.
	step(sc, `^a knowledge search for "([^"]+)" finds the attachment (\d+) of the mail "([^"]+)", of the account "([^"]+)"$`,
		func(ctx context.Context, q string, rank int, subject, account string) error {
			w, a, err := world()
			if err != nil {
				return err
			}
			results, err := w.search(ctx, q)
			if err != nil {
				return err
			}
			at := mailAttachment{subject: subject, rank: rank}
			for _, r := range results {
				if r.Kind != ports.KnowledgeEmail || !strings.Contains(strings.ToLower(r.Text), strings.ToLower(q)) {
					continue
				}
				ok, err := a.names(ctx, w, r.Source, at)
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
				if r.Account != account {
					return fmt.Errorf("the attachment %s is of the account %q, want %q", r.Source, r.Account, account)
				}
				return nil
			}
			return fmt.Errorf("the search for %q found no attachment %d of %q with the word: %+v", q, rank, subject, results)
		})
	step(sc, `^a knowledge search for "([^"]+)" finds the text of the mail "([^"]+)"$`, func(ctx context.Context, q, subject string) error {
		w, _, err := world()
		if err != nil {
			return err
		}
		results, err := w.search(ctx, q)
		if err != nil {
			return err
		}
		for _, r := range results {
			if r.Kind != ports.KnowledgeEmail || attachmentRef.MatchString(r.Source) ||
				!strings.Contains(strings.ToLower(r.Text), strings.ToLower(q)) {
				continue
			}
			s, err := w.subjectOf(ctx, r.Source)
			if err != nil {
				return err
			}
			if s == subject {
				return nil
			}
		}
		return fmt.Errorf("the search for %q did not find the text of the mail %q: %+v", q, subject, results)
	})

	// What the index holds.
	step(sc, `^the index holds no attachment$`, func(ctx context.Context) error {
		w, a, err := world()
		if err != nil {
			return err
		}
		refs, err := a.indexedAttachments(ctx, w)
		if err != nil {
			return err
		}
		if len(refs) != 0 {
			return fmt.Errorf("the index holds the attachments %q", refs)
		}
		return nil
	})

	// What the server sent.
	step(sc, `^the server was never asked for the attachments? (.+) of the mail "([^"]+)"$`, func(files, subject string) error {
		w, a, err := world()
		if err != nil {
			return err
		}
		names := quotedNames.FindAllStringSubmatch(files, -1)
		if len(names) == 0 {
			return fmt.Errorf("no attachment named in %q", files)
		}
		uid, err := w.uidOf(subject)
		if err != nil {
			return err
		}
		for _, m := range names {
			at, err := a.attachment(m[1], subject)
			if err != nil {
				return err
			}
			if a.fetches.asked(emailInbox, uid, at.part) {
				return fmt.Errorf("the server sent the part %v (%s) of %q", at.part, m[1], subject)
			}
		}
		return nil
	})

	// What the modules received.
	step(sc, `^the module "([^"]+)" received no attachment$`, func(id string) error {
		_, a, err := world()
		if err != nil {
			return err
		}
		m, ok := a.docs.modules[id]
		if !ok {
			return fmt.Errorf("no module %q in the scenario", id)
		}
		if _, total := m.read(""); total != 0 {
			return fmt.Errorf("the module %s received %d attachments", id, total)
		}
		return nil
	})

	// The progress.
	step(sc, `^the progress of the account "([^"]+)" counts (\d+) attachments? skipped$`, func(account string, want int) error {
		w, _, err := world()
		if err != nil {
			return err
		}
		if w.ix == nil {
			return errors.New("no pass made")
		}
		got, err := skippedAttachments(w.ix.Progress(), account)
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("the account %s counts %d attachments skipped, want %d (progress %+v)", account, got, want, w.ix.Progress())
		}
		return nil
	})
	step(sc, `^the indexer lists the attachment "([^"]+)" of the mail "([^"]+)" as not indexed, as ([a-z_]+)$`,
		func(ctx context.Context, file, subject, reason string) error {
			w, a, err := world()
			if err != nil {
				return err
			}
			at, err := a.attachment(file, subject)
			if err != nil {
				return err
			}
			got := notIndexed(w.ix.Progress())
			for _, f := range got {
				ok, err := a.names(ctx, w, f.Ref, at)
				if err != nil {
					return err
				}
				if ok && strings.Contains(f.Code, reason) {
					return nil
				}
			}
			return fmt.Errorf("the attachment %s of %q is not listed as not indexed with a code naming %q: %+v", file, subject, reason, got)
		})
}

// attachmentFile is an attachment to write: its file name and its bytes.
type attachmentFile struct {
	name string
	data []byte
}

// attachmentTypes are the media types of the attachments of the scenarios.
var attachmentTypes = map[string]string{
	".pdf":  "application/pdf",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
}

// mailWithAttachments is a multipart/mixed message: its text, then each
// attachment, base64-encoded, with a Content-Disposition: attachment.
func mailWithAttachments(from, to, subject, body string, files []attachmentFile) ([]byte, error) {
	const boundary = "kleia-attachments"
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\nTo: Alice <%s>\nSubject: %s\nDate: %s\nMIME-Version: 1.0\n"+
		"Content-Type: multipart/mixed; boundary=%q\n\n", from, to, subject, attachmentMailDate.Format(time.RFC1123Z), boundary)
	fmt.Fprintf(&b, "--%s\nContent-Type: text/plain; charset=utf-8\n\n%s\n", boundary, body)
	for _, f := range files {
		mediaType, ok := attachmentTypes[strings.ToLower(filepath.Ext(f.name))]
		if !ok {
			return nil, fmt.Errorf("%s: not an attachment of the scenarios", f.name)
		}
		fmt.Fprintf(&b, "--%s\nContent-Type: %s; name=%q\nContent-Disposition: attachment; filename=%q\n"+
			"Content-Transfer-Encoding: base64\n\n", boundary, mediaType, f.name, f.name)
		encoded := base64.StdEncoding.EncodeToString(f.data)
		for len(encoded) > 76 {
			b.WriteString(encoded[:76] + "\n")
			encoded = encoded[76:]
		}
		b.WriteString(encoded + "\n")
	}
	fmt.Fprintf(&b, "--%s--\n", boundary)
	return []byte(b.String()), nil
}

// paddedPDF is a fake PDF padded with comment lines to size bytes.
func paddedPDF(data []byte, size int) []byte {
	const line = "%kleia-padding 0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOP\n"
	out := make([]byte, 0, size+len(line))
	out = append(out, data...)
	for len(out) < size {
		out = append(out, line...)
	}
	return out
}

// skippedAttachments is the count of skipped attachments of an account, as
// the progress publishes it to the interface (accounts[].skipped).
func skippedAttachments(p knowledge.Progress, account string) (int, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return 0, fmt.Errorf("progress: %w", err)
	}
	var data struct {
		Accounts []struct {
			Kind    string `json:"kind"`
			Account string `json:"account"`
			Skipped int    `json:"skipped"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return 0, fmt.Errorf("progress %s: %w", raw, err)
	}
	for _, a := range data.Accounts {
		if a.Kind == ports.KnowledgeEmail && a.Account == account {
			return a.Skipped, nil
		}
	}
	return 0, fmt.Errorf("the progress has no line for the account %q: %s", account, raw)
}

func (a *emailAttachmentsWorld) attachment(file, subject string) (mailAttachment, error) {
	at, ok := a.attachments[file]
	if !ok || at.subject != subject {
		return mailAttachment{}, fmt.Errorf("the scenario wrote no attachment %q in the mail %q", file, subject)
	}
	return at, nil
}

// names says whether ref is the reference of the attachment: the reference
// of its mail, which email.read opens, then "#" and its rank.
func (a *emailAttachmentsWorld) names(ctx context.Context, w *emailIndexWorld, ref string, at mailAttachment) (bool, error) {
	m := attachmentRef.FindStringSubmatch(ref)
	if m == nil || m[1] != strconv.Itoa(at.rank) {
		return false, nil
	}
	subject, err := w.subjectOf(ctx, strings.TrimSuffix(ref, m[0]))
	if err != nil {
		return false, err
	}
	return subject == at.subject, nil
}

// indexedAttachments are the references of the attachments in the index.
func (a *emailAttachmentsWorld) indexedAttachments(ctx context.Context, w *emailIndexWorld) ([]string, error) {
	if w.index == nil {
		return nil, errors.New("no pass made: there is no index")
	}
	sources, err := w.index.Sources(ctx)
	if err != nil {
		return nil, fmt.Errorf("indexed sources: %w", err)
	}
	var out []string
	for _, s := range sources {
		if s.Kind == ports.KnowledgeEmail && attachmentRef.MatchString(s.Ref) {
			out = append(out, s.Ref)
		}
	}
	return out, nil
}

// settings are the settings of the email index world, with the knowledge
// settings parsed from config.yaml around its scopes.
func (a *emailAttachmentsWorld) settings(w *emailIndexWorld) ports.Settings {
	s := w.settings()
	k := a.knowledge
	k.Scopes, k.DefaultScope = s.Knowledge.Scopes, s.Knowledge.DefaultScope
	s.Knowledge = k
	return s
}

// pass is a pass of the indexer as cmd/assistant wires it: the email feed
// over these settings, the router of the document analysis and the
// document limits.
func (a *emailAttachmentsWorld) pass(ctx context.Context, w *emailIndexWorld) error {
	if w.index == nil {
		idx, err := sqlite.OpenKnowledge(ctx, filepath.Join(w.dir, "knowledge.db"), nil)
		if err != nil {
			return fmt.Errorf("open the index: %w", err)
		}
		w.index = idx
	}
	if w.ix == nil {
		settings := func() ports.Settings { return a.settings(w) }
		deps := w.emailDeps()
		deps.Settings = settings
		d := knowledge.Deps{
			Index:    w.index,
			Embedder: func() (ports.Embedder, error) { return w.embedder, nil },
			Sources:  func() []scope.FileSource { return scope.FileSources(w.knowledge()) },
			Scopes:   func() []ports.KnowledgeScope { return w.knowledge().Scopes },
			Feeds:    []ports.KnowledgeFeed{email.NewFeed(deps)},
			Code:     embedder.Code,
		}
		if err := a.docs.wire(&d); err != nil {
			return err
		}
		withAttachmentLimits(&d, settings)
		w.ix = knowledge.New(d)
	}
	return w.pass(ctx)
}

// uidOf is the UID of the message with this subject in the inbox of one
// of the accounts.
func (w *emailIndexWorld) uidOf(subject string) (imap.UID, error) {
	var errs []error
	for _, acc := range w.accounts {
		uid, err := acc.uid(subject)
		if err == nil {
			return uid, nil
		}
		errs = append(errs, err)
	}
	return 0, errors.Join(errs...)
}

// uid is the UID of the message with this subject in the inbox.
func (a *mailAccount) uid(subject string) (imap.UID, error) {
	sess := imapmemserver.NewUserSession(a.user)
	defer func() { _ = sess.Close() }()
	if _, err := sess.Select(emailInbox, nil); err != nil {
		return 0, fmt.Errorf("select %s of %s: %w", emailInbox, a.id, err)
	}
	found, err := sess.Search(imapserver.NumKindUID, &imap.SearchCriteria{
		Header: []imap.SearchCriteriaHeaderField{{Key: "Subject", Value: subject}},
	}, &imap.SearchOptions{})
	if err != nil {
		return 0, fmt.Errorf("search %q: %w", subject, err)
	}
	uids := found.AllUIDs()
	if len(uids) != 1 {
		return 0, fmt.Errorf("%d messages %q in the account %q", len(uids), subject, a.id)
	}
	return uids[0], nil
}
