package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/cucumber/godog"
	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/ports"
)

// Email index changes steps (E24-4, ADR 0068 § Sync): on the E24-3 world
// (email_index_steps_test.go), the mailbox and the rules change between two
// passes. "The last pass" is the pass of the scenario's When: what the fake
// embedder received is counted from the start of that step.

// lastPassStep is the When of the email index scenarios.
const lastPassStep = "the indexer indexes the mail"

// lastPassFrom is the number of document texts the embedder had received
// when the last pass started; -1 before it.
var lastPassFrom = -1

func initEmailIndexChanges(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		lastPassFrom = -1
		return ctx, nil
	})
	sc.StepContext().Before(func(ctx context.Context, st *godog.Step) (context.Context, error) {
		if st.Text == lastPassStep && eiw != nil {
			lastPassFrom = len(eiw.embedder.documents())
		}
		return ctx, nil
	})
	existing := func() (*emailIndexWorld, error) {
		if eiw == nil {
			return nil, errors.New("no mail: the Background declares it")
		}
		return eiw, nil
	}

	// The mailbox changes, as another mail client or the server makes them.
	step(sc, `^the mail "([^"]+)" was moved from the INBOX of "([^"]+)" to its folder "([^"]+)"$`, func(subject, id, folder string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		acc, err := w.account(id)
		if err != nil {
			return err
		}
		return acc.move(subject, folder)
	})
	step(sc, `^the IMAP server of "([^"]+)" marks its folder "([^"]+)" as its (Trash|Junk) mailbox$`, func(id, folder, use string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		acc, err := w.account(id)
		if err != nil {
			return err
		}
		return w.markSpecialUse(acc, folder, map[string]imap.MailboxAttr{"Trash": imap.MailboxAttrTrash, "Junk": imap.MailboxAttrJunk}[use])
	})
	step(sc, `^the server of "([^"]+)" re-created its INBOX, renewing the UIDVALIDITY of its mail$`, func(id string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		acc, err := w.account(id)
		if err != nil {
			return err
		}
		return acc.renewInbox()
	})

	// The settings changes, as the user makes them.
	step(sc, `^the account "([^"]+)" was removed from the settings$`, func(id string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		if _, err := w.account(id); err != nil {
			return err
		}
		delete(w.accounts, id)
		return nil
	})
	step(sc, `^the user changes the rules of the mail of "([^"]+)" in the default scope to:$`, func(id string, table *godog.Table) error {
		w, err := existing()
		if err != nil {
			return err
		}
		src, err := emailSource(id, table)
		if err != nil {
			return err
		}
		return w.editScopes(func(k *ports.KnowledgeSettings) error {
			s := &k.Scopes[slices.IndexFunc(k.Scopes, func(s ports.KnowledgeScope) bool { return s.ID == k.DefaultScope })]
			i := slices.IndexFunc(s.Sources, func(x ports.KnowledgeScopeSource) bool { return x.Kind == ports.KnowledgeEmail && x.Ref == id })
			if i < 0 {
				return fmt.Errorf("the default scope holds no mail of %q", id)
			}
			s.Sources[i] = src
			return nil
		})
	})
	step(sc, `^the scope "([^"]+)" holds the mail of the account "([^"]+)" with the rules:$`, func(name, id string, table *godog.Table) error {
		w, err := existing()
		if err != nil {
			return err
		}
		src, err := emailSource(id, table)
		if err != nil {
			return err
		}
		return w.editScopes(func(k *ports.KnowledgeSettings) error {
			k.Scopes = append(k.Scopes, ports.KnowledgeScope{
				ID: strings.ToLower(name), Name: name, Sources: []ports.KnowledgeScopeSource{src},
			})
			return nil
		})
	})
	step(sc, `^the user removes the mail of the account "([^"]+)" from the scope "([^"]+)"$`, func(id, name string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		return w.editScopes(func(k *ports.KnowledgeSettings) error {
			i := slices.IndexFunc(k.Scopes, func(s ports.KnowledgeScope) bool { return s.Name == name })
			if i < 0 {
				return fmt.Errorf("no scope %q", name)
			}
			before := len(k.Scopes[i].Sources)
			k.Scopes[i].Sources = slices.DeleteFunc(k.Scopes[i].Sources, func(x ports.KnowledgeScopeSource) bool {
				return x.Kind == ports.KnowledgeEmail && x.Ref == id
			})
			if len(k.Scopes[i].Sources) == before {
				return fmt.Errorf("the scope %q holds no mail of %q", name, id)
			}
			return nil
		})
	})

	// The search.
	step(sc, `^a knowledge search for "([^"]+)" finds the mail "([^"]+)" under a single reference$`, func(ctx context.Context, q, subject string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		results, err := w.search(ctx, q)
		if err != nil {
			return err
		}
		var refs []string
		for _, r := range results {
			if r.Kind != ports.KnowledgeEmail || slices.Contains(refs, r.Source) {
				continue
			}
			s, err := w.subjectOf(ctx, r.Source)
			if err != nil {
				return fmt.Errorf("the search for %q found a stale reference: %w", q, err)
			}
			if s == subject {
				refs = append(refs, r.Source)
			}
		}
		if len(refs) != 1 {
			return fmt.Errorf("the search for %q found the mail %q under the references %q, want one", q, subject, refs)
		}
		return nil
	})

	step(sc, `^a knowledge search for "([^"]+)" no longer finds the mail "([^"]+)"$`, func(ctx context.Context, q, subject string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		results, err := w.search(ctx, q)
		if err != nil {
			return err
		}
		for _, r := range results {
			if r.Kind != ports.KnowledgeEmail {
				continue
			}
			if strings.Contains(strings.ToLower(r.Text), strings.ToLower(q)) {
				return fmt.Errorf("the search for %q still found %s: %q", q, r.Source, r.Text)
			}
			s, err := w.subjectOf(ctx, r.Source)
			if err != nil {
				return fmt.Errorf("the search for %q found a stale reference: %w", q, err)
			}
			if s == subject {
				return fmt.Errorf("the search for %q still found the mail %q at %s", q, subject, r.Source)
			}
		}
		return nil
	})

	// What the embedder received at the last pass.
	step(sc, `^the last pass embedded only the mails:$`, func(table *godog.Table) error {
		w, docs, err := lastPassDocuments(existing)
		if err != nil {
			return err
		}
		var want []string
		for _, row := range table.Rows {
			want = append(want, row.Cells[0].Value)
		}
		for subject, body := range w.bodies {
			n := countContaining(docs, body)
			switch {
			case slices.Contains(want, subject) && n != 1:
				return fmt.Errorf("the last pass embedded the mail %q %d times, want once", subject, n)
			case !slices.Contains(want, subject) && n != 0:
				return fmt.Errorf("the last pass embedded the mail %q %d times, want never", subject, n)
			}
		}
		for _, subject := range want {
			if _, ok := w.bodies[subject]; !ok {
				return fmt.Errorf("the scenario wrote no mail %q", subject)
			}
		}
		return nil
	})
	step(sc, `^the last pass embedded no mail$`, func() error {
		_, docs, err := lastPassDocuments(existing)
		if err != nil {
			return err
		}
		if len(docs) != 0 {
			return fmt.Errorf("the last pass embedded %q", docs)
		}
		return nil
	})
}

// lastPassDocuments are the document texts the embedder received since the
// last pass started.
func lastPassDocuments(existing func() (*emailIndexWorld, error)) (*emailIndexWorld, []string, error) {
	w, err := existing()
	if err != nil {
		return nil, nil, err
	}
	if lastPassFrom < 0 {
		return nil, nil, fmt.Errorf("no last pass: the scenario's When is %q", lastPassStep)
	}
	return w, w.embedder.documents()[lastPassFrom:], nil
}

// emailSource is the email source of the account with the rules of a
// table (rule, dimension, value).
func emailSource(id string, table *godog.Table) (ports.KnowledgeScopeSource, error) {
	rows, err := tableRows(table)
	if err != nil {
		return ports.KnowledgeScopeSource{}, err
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
			return ports.KnowledgeScopeSource{}, fmt.Errorf("unknown rule %q", r["rule"])
		}
	}
	return src, nil
}

// editScopes changes the scopes of the settings; the settings refuse
// scopes Validate refuses.
func (w *emailIndexWorld) editScopes(edit func(*ports.KnowledgeSettings) error) error {
	k := w.knowledge()
	if err := edit(&k); err != nil {
		return err
	}
	if err := scope.Validate(k); err != nil {
		return fmt.Errorf("the settings refuse the scopes: %w", err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.scopes = k.Scopes
	return nil
}

// markSpecialUse creates the folder of the account if needed and gives it
// its special use (RFC 6154). The first one restarts the fake server with
// SPECIAL-USE advertised, on a new port the settings follow. From then on
// LIST shows each account the folders it has now: a folder created later
// is not listed.
func (w *emailIndexWorld) markSpecialUse(acc *mailAccount, folder string, use imap.MailboxAttr) error {
	if !slices.Contains(acc.folders, folder) {
		if err := acc.user.Create(folder, nil); err != nil {
			return fmt.Errorf("folder %s of %s: %w", folder, acc.id, err)
		}
		acc.folders = append(acc.folders, folder)
	}
	f := &w.server.folders
	f.mu.Lock()
	first := f.specialUse == nil
	if first {
		f.specialUse = map[string]imap.MailboxAttr{}
	}
	f.specialUse[folder] = use
	f.names = map[string][]string{}
	for _, a := range w.accounts {
		f.names[a.username] = slices.DeleteFunc(slices.Clone(a.folders), func(n string) bool { return n == emailInbox })
	}
	f.mu.Unlock()
	if !first {
		return nil
	}
	if err := w.server.close(); err != nil {
		return err
	}
	return w.server.start(implicitTLS)
}

// move moves the message with this subject from the inbox to folder,
// created if needed, as another mail client would: copied (a new UID in
// folder), then flagged \Deleted and expunged from the inbox.
func (a *mailAccount) move(subject, folder string) error {
	if !slices.Contains(a.folders, folder) {
		if err := a.user.Create(folder, nil); err != nil {
			return fmt.Errorf("folder %s of %s: %w", folder, a.id, err)
		}
		a.folders = append(a.folders, folder)
	}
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
		return fmt.Errorf("no message %q in the account %q to move", subject, a.id)
	}
	if _, err := sess.Copy(imap.UIDSetNum(uids...), folder); err != nil {
		return fmt.Errorf("copy %q to %s: %w", subject, folder, err)
	}
	return a.delete(subject)
}

// renewInbox re-creates the inbox with the same mail, as a server that
// rebuilt it would: the new inbox has a new UIDVALIDITY, so every mail of
// it has a new reference.
func (a *mailAccount) renewInbox() error {
	const renewed = "kleia-renewed-inbox"
	before, err := a.user.Status(emailInbox, &imap.StatusOptions{UIDValidity: true})
	if err != nil {
		return fmt.Errorf("status of %s of %s: %w", emailInbox, a.id, err)
	}
	if err := a.user.Create(renewed, nil); err != nil {
		return fmt.Errorf("folder %s of %s: %w", renewed, a.id, err)
	}
	sess := imapmemserver.NewUserSession(a.user)
	sel, err := sess.Select(emailInbox, nil)
	if err != nil {
		_ = sess.Close()
		return fmt.Errorf("select %s of %s: %w", emailInbox, a.id, err)
	}
	if sel.NumMessages > 0 {
		if _, err := sess.Copy(imap.SeqSet{imap.SeqRange{Start: 1, Stop: 0}}, renewed); err != nil {
			_ = sess.Close()
			return fmt.Errorf("copy %s of %s: %w", emailInbox, a.id, err)
		}
	}
	if err := sess.Close(); err != nil {
		return fmt.Errorf("close the session of %s: %w", a.id, err)
	}
	if err := a.user.Delete(emailInbox); err != nil {
		return fmt.Errorf("delete %s of %s: %w", emailInbox, a.id, err)
	}
	if err := a.user.Rename(renewed, emailInbox, nil); err != nil {
		return fmt.Errorf("rename %s of %s: %w", renewed, a.id, err)
	}
	after, err := a.user.Status(emailInbox, &imap.StatusOptions{UIDValidity: true})
	if err != nil {
		return fmt.Errorf("status of %s of %s: %w", emailInbox, a.id, err)
	}
	if after.UIDValidity == before.UIDValidity {
		return fmt.Errorf("the UIDVALIDITY of %s of %s did not change", emailInbox, a.id)
	}
	return nil
}
