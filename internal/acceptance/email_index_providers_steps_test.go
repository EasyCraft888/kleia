package acceptance_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/modules/builtin"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/gmail"
	"github.com/easycraft/kleia/internal/modules/email/oauth"
	"github.com/easycraft/kleia/internal/modules/email/outlook"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
	"github.com/easycraft/kleia/internal/registry"
)

// Email indexing on Gmail and Outlook (E24-8, ADR 0068): the knowledge
// indexer as the composition root wires it — real SQLite index, the email
// module's KnowledgeFeed, the scopes of the settings — over the real Gmail
// and Outlook adapters, each against a fake API on loopback (plain HTTP,
// one per account), handed a fixed access token: signing in is E10-7's and
// E10-8's, not this feature's. The deterministic fake embedder embeds. The
// search is knowledge.search, wrapped by the real security core, in a named
// scope.
//
// The fakes answer in pages of two, so that every listing follows the
// provider's paging; they refuse what they do not know rather than guess,
// and refuse every request that would change a mailbox.

// folderLister is what the settings ask an account's mailbox for: the
// names of its folders or labels, as the user sees them (ADR 0068, the
// FolderLister capability; E24-7 names it email.FolderLister).
type folderLister interface {
	Folders(ctx context.Context) ([]string, error)
}

type providerIndexWorld struct {
	gmails  map[string]*gmailAPI // by account id
	graphs  map[string]*graphAPI // by account id
	configs map[string]ports.AccountConfig

	dir      string
	index    *sqlite.Knowledge
	embedder *mailEmbedder
	ix       *knowledge.Indexer

	mu     sync.Mutex
	scopes []ports.KnowledgeScope
	// bodies are the bodies the scenario wrote, by subject, without their
	// final full stop.
	bodies map[string]string
	// refs are the index references of the mails, by subject, after the
	// last pass a Given made.
	refs map[string]string
	// offered are the folders each account offered the settings, or why
	// it offered none.
	offered  map[string][]string
	unlisted map[string]error
}

var piw *providerIndexWorld

func initEmailIndexProviders(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		piw = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if piw == nil {
			return ctx, nil
		}
		for _, g := range piw.gmails {
			g.srv.Close()
		}
		for _, g := range piw.graphs {
			g.srv.Close()
		}
		var err error
		if piw.index != nil {
			err = piw.index.Close()
		}
		return ctx, errors.Join(err, os.RemoveAll(piw.dir))
	})
	world := func() (*providerIndexWorld, error) {
		if piw != nil {
			return piw, nil
		}
		dir, err := os.MkdirTemp("", "kleia-email-providers-")
		if err != nil {
			return nil, fmt.Errorf("temporary folder: %w", err)
		}
		piw = &providerIndexWorld{
			gmails: map[string]*gmailAPI{}, graphs: map[string]*graphAPI{}, configs: map[string]ports.AccountConfig{},
			dir: dir, bodies: map[string]string{}, refs: map[string]string{},
			offered: map[string][]string{}, unlisted: map[string]error{},
			embedder: &mailEmbedder{Embedder: embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: mailIndexDims})},
		}
		return piw, nil
	}
	existing := func() (*providerIndexWorld, error) {
		if piw == nil {
			return nil, errors.New("no mailbox: the Background declares them")
		}
		return piw, nil
	}

	// The mailboxes.
	step(sc, `^the Gmail mailbox "([^"]+)" of "([^"]+)" holds the mails:$`, func(id, address string, table *godog.Table) error {
		w, err := world()
		if err != nil {
			return err
		}
		if _, ok := w.configs[id]; ok {
			return fmt.Errorf("the account %q is declared twice", id)
		}
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		g := newGmailAPI("token-" + id)
		for _, r := range rows {
			date, err := time.Parse(time.RFC3339, r["date"])
			if err != nil {
				return fmt.Errorf("date %q: %w", r["date"], err)
			}
			g.hold(names(r["labels"]), r["from"], address, r["subject"], r["body"], date)
			w.bodies[r["subject"]] = strings.TrimSuffix(r["body"], ".")
		}
		w.gmails[id] = g
		w.configs[id] = accountConfig(email.KindGmail, map[string]any{"address": address})
		return nil
	})
	step(sc, `^the Outlook mailbox "([^"]+)" of "([^"]+)" holds the mails:$`, func(id, address string, table *godog.Table) error {
		w, err := world()
		if err != nil {
			return err
		}
		if _, ok := w.configs[id]; ok {
			return fmt.Errorf("the account %q is declared twice", id)
		}
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		g := newGraphAPI("token-" + id)
		for _, r := range rows {
			date, err := time.Parse(time.RFC3339, r["date"])
			if err != nil {
				return fmt.Errorf("date %q: %w", r["date"], err)
			}
			g.hold(r["folder"], r["from"], address, r["subject"], r["body"], date)
			w.bodies[r["subject"]] = strings.TrimSuffix(r["body"], ".")
		}
		w.graphs[id] = g
		w.configs[id] = accountConfig(email.KindOutlook, map[string]any{"clientId": "client-1", "address": address})
		return nil
	})
	step(sc, `^the label "([^"]+)" was removed from the Gmail mail "([^"]+)"$`, func(label, subject string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		for _, g := range w.gmails {
			if ok, err := g.unlabel(subject, label); ok || err != nil {
				return err
			}
		}
		return fmt.Errorf("no Gmail mail %q", subject)
	})
	step(sc, `^the (Gmail|Outlook) mail "([^"]+)" was deleted$`, func(provider, subject string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		if provider == "Gmail" {
			for _, g := range w.gmails {
				if g.delete(subject) {
					return nil
				}
			}
		} else {
			for _, g := range w.graphs {
				if g.delete(subject) {
					return nil
				}
			}
		}
		return fmt.Errorf("no %s mail %q", provider, subject)
	})
	step(sc, `^the Outlook mail "([^"]+)" was moved to the folder "([^"]+)"$`, func(subject, folder string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		for _, g := range w.graphs {
			if ok, err := g.move(subject, folder); ok || err != nil {
				return err
			}
		}
		return fmt.Errorf("no Outlook mail %q", subject)
	})

	// The scopes.
	step(sc, `^the scope "([^"]+)" keeps the mail of "([^"]+)" with the rules:$`, func(name, account string, table *godog.Table) error {
		w, err := existing()
		if err != nil {
			return err
		}
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		src := ports.KnowledgeScopeSource{Kind: ports.KnowledgeEmail, Ref: account}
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
		return w.keep(name, src)
	})

	// The passes.
	step(sc, `^the indexer runs a pass over the mail$`, func(ctx context.Context) error {
		w, err := existing()
		if err != nil {
			return err
		}
		return w.pass(ctx)
	})
	step(sc, `^the indexer ran a pass over the mail$`, func(ctx context.Context) error {
		w, err := existing()
		if err != nil {
			return err
		}
		if err := w.pass(ctx); err != nil {
			return err
		}
		refs, err := w.indexedRefs(ctx)
		if err != nil {
			return err
		}
		w.refs = map[string]string{}
		for subject, rs := range refs {
			w.refs[subject] = rs[0]
		}
		return nil
	})

	// The settings.
	step(sc, `^the settings ask the accounts "([^"]+)" and "([^"]+)" for their folders$`, func(ctx context.Context, first, second string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		for _, id := range []string{first, second} {
			mb, err := w.mailbox(id)
			if err != nil {
				return err
			}
			lister, ok := mb.(folderLister)
			if !ok {
				w.unlisted[id] = fmt.Errorf("the %s mailbox of %q lists no folder: it has no Folders(ctx) ([]string, error)", w.configs[id].Kind, id)
				continue
			}
			folders, err := lister.Folders(ctx)
			if err != nil {
				w.unlisted[id] = fmt.Errorf("the folders of %q: %w", id, err)
				continue
			}
			w.offered[id] = folders
		}
		return nil
	})

	// What the index holds.
	step(sc, `^the index holds exactly these mails, with their folders:$`, func(ctx context.Context, table *godog.Table) error {
		w, err := existing()
		if err != nil {
			return err
		}
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		refs, err := w.indexedRefs(ctx)
		if err != nil {
			return err
		}
		var got, want []string
		for subject, rs := range refs {
			for _, ref := range rs {
				folders, err := w.foldersOf(ctx, ref, subject)
				if err != nil {
					return err
				}
				got = append(got, subject+" ["+strings.Join(folders, ", ")+"]")
			}
		}
		for _, r := range rows {
			folders := names(r["folders"])
			slices.Sort(folders)
			want = append(want, r["subject"]+" ["+strings.Join(folders, ", ")+"]")
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			return fmt.Errorf("the index holds the mails %q, want %q (progress %+v)", got, want, w.progress())
		}
		return nil
	})
	step(sc, `^the mail "([^"]+)" kept its reference in the index$`, func(ctx context.Context, subject string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		before, ok := w.refs[subject]
		if !ok {
			return fmt.Errorf("the mail %q was not indexed before it changed", subject)
		}
		refs, err := w.indexedRefs(ctx)
		if err != nil {
			return err
		}
		if now := refs[subject]; len(now) != 1 || now[0] != before {
			return fmt.Errorf("the mail %q is indexed under %q, it was under %q", subject, now, before)
		}
		return nil
	})
	step(sc, `^a knowledge search for "([^"]+)" in the scope "([^"]+)" finds the mail "([^"]+)"$`, func(ctx context.Context, q, name, subject string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		results, err := w.search(ctx, q, name)
		if err != nil {
			return err
		}
		var found []string
		for _, r := range results {
			if r.Kind != ports.KnowledgeEmail {
				continue
			}
			s, err := w.subjectOf(r.Source)
			if err != nil {
				return err
			}
			if s == subject && strings.Contains(strings.ToLower(r.Text), strings.ToLower(q)) {
				return nil
			}
			found = append(found, s)
		}
		return fmt.Errorf("the search for %q in %q found the mails %q, not %q with the word", q, name, found, subject)
	})
	step(sc, `^a knowledge search for "([^"]+)" in the scope "([^"]+)" does not find the mail "([^"]+)"$`, func(ctx context.Context, q, name, subject string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		results, err := w.search(ctx, q, name)
		if err != nil {
			return err
		}
		for _, r := range results {
			if r.Kind != ports.KnowledgeEmail {
				continue
			}
			s, err := w.subjectOf(r.Source)
			if err != nil {
				return err
			}
			if s == subject {
				return fmt.Errorf("the search for %q in %q found the mail %q: %q", q, name, subject, r.Text)
			}
		}
		return nil
	})

	// What the embedder received.
	step(sc, `^the embedder embedded the mail "([^"]+)" (once|twice)$`, func(subject, times string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		body, ok := w.bodies[subject]
		if !ok {
			return fmt.Errorf("the scenario wrote no mail %q", subject)
		}
		want := map[string]int{"once": 1, "twice": 2}[times]
		if n := countContaining(w.embedder.documents(), body); n != want {
			return fmt.Errorf("the mail %q was embedded %d times, want %d (progress %+v)", subject, n, want, w.progress())
		}
		return nil
	})
	step(sc, `^the embedder never embedded any of the mails:$`, func(table *godog.Table) error {
		w, err := existing()
		if err != nil {
			return err
		}
		docs := w.embedder.documents()
		if len(docs) == 0 {
			return fmt.Errorf("the embedder received no document at all (progress %+v)", w.progress())
		}
		for _, row := range table.Rows {
			subject := row.Cells[0].Value
			body, ok := w.bodies[subject]
			if !ok {
				return fmt.Errorf("the scenario wrote no mail %q", subject)
			}
			if n := countContaining(docs, body); n != 0 {
				return fmt.Errorf("the mail %q was embedded %d times", subject, n)
			}
		}
		return nil
	})

	// The progress.
	step(sc, `^the pass reported no failure for any account$`, func() error {
		w, err := existing()
		if err != nil {
			return err
		}
		if p := w.progress(); p.State != knowledge.Idle || p.Error != "" || len(p.Failures) != 0 {
			return fmt.Errorf("progress %+v", p)
		}
		return nil
	})

	// The folders offered.
	step(sc, `^the account "([^"]+)" offers, among its folders:$`, func(id string, table *godog.Table) error {
		w, err := existing()
		if err != nil {
			return err
		}
		if err := w.unlisted[id]; err != nil {
			return err
		}
		got, ok := w.offered[id]
		if !ok {
			return fmt.Errorf("the settings did not ask %q for its folders", id)
		}
		var missing []string
		for _, row := range table.Rows {
			if !slices.Contains(got, row.Cells[0].Value) {
				missing = append(missing, row.Cells[0].Value)
			}
		}
		if len(missing) > 0 {
			return fmt.Errorf("the account %q offers the folders %q, without %q", id, got, missing)
		}
		return nil
	})
}

// keep adds a source to a scope, created if needed; the first scope is the
// default one. The settings refuse a scope Validate refuses.
func (w *providerIndexWorld) keep(name string, src ports.KnowledgeScopeSource) error {
	k := w.knowledge()
	i := slices.IndexFunc(k.Scopes, func(s ports.KnowledgeScope) bool { return s.Name == name })
	if i < 0 {
		k.Scopes = append(k.Scopes, ports.KnowledgeScope{ID: "scope-" + strings.ToLower(name), Name: name})
		i = len(k.Scopes) - 1
		if i == 0 {
			k.DefaultScope = k.Scopes[0].ID
		}
	}
	k.Scopes[i].Sources = append(k.Scopes[i].Sources, src)
	if err := scope.Validate(k); err != nil {
		return fmt.Errorf("the settings refuse the scope: %w", err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.scopes = k.Scopes
	return nil
}

func (w *providerIndexWorld) knowledge() ports.KnowledgeSettings {
	w.mu.Lock()
	defer w.mu.Unlock()
	scopes := make([]ports.KnowledgeScope, len(w.scopes))
	for i, s := range w.scopes {
		scopes[i] = ports.KnowledgeScope{ID: s.ID, Name: s.Name, Sources: slices.Clone(s.Sources)}
	}
	def := ""
	if len(scopes) > 0 {
		def = scopes[0].ID
	}
	return ports.KnowledgeSettings{Scopes: scopes, DefaultScope: def}
}

func (w *providerIndexWorld) settings() ports.Settings {
	return ports.Settings{
		Modules: map[string]ports.ModuleConfig{
			email.ID: {Enabled: true, Config: json.RawMessage(`{}`), Accounts: w.configs},
		},
		Knowledge: w.knowledge(),
	}
}

// emailDeps are the email module's dependencies as cmd/assistant wires
// them, each adapter on its account's fake API, with a fixed access token.
func (w *providerIndexWorld) emailDeps() email.Deps {
	return email.Deps{
		Settings: w.settings,
		Open: map[string]func(email.Account) (email.Mailbox, error){
			email.KindGmail: func(acc email.Account) (email.Mailbox, error) {
				id, err := w.accountOf(acc.Address)
				if err != nil {
					return nil, err
				}
				g := w.gmails[id]
				return gmail.New(acc, fixedToken{access: g.token, scopes: []string{oauth.ScopeGmailRead}},
					gmail.WithBaseURL(g.base()), gmail.WithHTTPClient(g.srv.Client()))
			},
			email.KindOutlook: func(acc email.Account) (email.Mailbox, error) {
				id, err := w.accountOf(acc.Address)
				if err != nil {
					return nil, err
				}
				g := w.graphs[id]
				return outlook.New(acc, fixedToken{access: g.token, scopes: []string{oauth.ScopeMailRead}},
					outlook.WithBaseURL(g.base()), outlook.WithHTTPClient(g.srv.Client()))
			},
		},
	}
}

// mailbox opens an account's mailbox as the email module does.
func (w *providerIndexWorld) mailbox(id string) (email.Mailbox, error) {
	cfg, ok := w.configs[id]
	if !ok {
		return nil, fmt.Errorf("no account %q", id)
	}
	var c struct {
		Address string `json:"address"`
	}
	if err := json.Unmarshal(cfg.Config, &c); err != nil {
		return nil, fmt.Errorf("account %q: %w", id, err)
	}
	return w.emailDeps().Open[cfg.Kind](email.Account{Address: c.Address, OAuth: &email.OAuthAccount{ClientID: "client-1"}})
}

func (w *providerIndexWorld) accountOf(address string) (string, error) {
	for id, cfg := range w.configs {
		var c struct {
			Address string `json:"address"`
		}
		if json.Unmarshal(cfg.Config, &c) == nil && c.Address == address {
			return id, nil
		}
	}
	return "", fmt.Errorf("no account of %q", address)
}

// fixedToken hands out one access token, never renewed.
type fixedToken struct {
	access string
	scopes []string
}

func (t fixedToken) Token(context.Context) (oauth.Token, error) {
	return oauth.Token{Access: t.access, Scopes: t.scopes}, nil
}

func (w *providerIndexWorld) pass(ctx context.Context) error {
	if w.index == nil {
		idx, err := sqlite.OpenKnowledge(ctx, filepath.Join(w.dir, "knowledge.db"), nil)
		if err != nil {
			return fmt.Errorf("open the index: %w", err)
		}
		w.index = idx
	}
	if w.ix == nil {
		w.ix = knowledge.New(knowledge.Deps{
			Index:    w.index,
			Embedder: func() (ports.Embedder, error) { return w.embedder, nil },
			Sources:  func() []scope.FileSource { return scope.FileSources(w.knowledge()) },
			Scopes:   func() []ports.KnowledgeScope { return w.knowledge().Scopes },
			Feeds:    []ports.KnowledgeFeed{email.NewFeed(w.emailDeps())},
			Code:     embedder.Code,
		})
	}
	_ = w.ix.Run(ctx) // a failure is in the progress
	return nil
}

func (w *providerIndexWorld) progress() knowledge.Progress {
	if w.ix == nil {
		return knowledge.Progress{}
	}
	return w.ix.Progress()
}

// indexedRefs are the references of the indexed mails, by subject.
func (w *providerIndexWorld) indexedRefs(ctx context.Context) (map[string][]string, error) {
	if w.index == nil {
		return nil, errors.New("no pass made: there is no index")
	}
	sources, err := w.index.Sources(ctx)
	if err != nil {
		return nil, fmt.Errorf("indexed sources: %w", err)
	}
	out := map[string][]string{}
	for _, s := range sources {
		if s.Kind != ports.KnowledgeEmail {
			continue
		}
		subject, err := w.subjectOf(s.Ref)
		if err != nil {
			return nil, err
		}
		out[subject] = append(out[subject], s.Ref)
	}
	return out, nil
}

// subjectOf is the subject of the mail an index reference names
// (email.read's reference, ADR 0019), as its provider knows it.
func (w *providerIndexWorld) subjectOf(ref string) (string, error) {
	id, _, msg, err := email.ParseRef(ref)
	if err != nil {
		return "", fmt.Errorf("the reference %q is not an email reference: %w", ref, err)
	}
	var subject string
	var ok bool
	switch {
	case w.gmails[id] != nil:
		subject, ok = w.gmails[id].subject(string(msg))
	case w.graphs[id] != nil:
		subject, ok = w.graphs[id].subject(string(msg))
	default:
		return "", fmt.Errorf("the reference %q names no account of the scenario", ref)
	}
	if !ok {
		return "", fmt.Errorf("the reference %q names no mail of its mailbox", ref)
	}
	return subject, nil
}

// foldersOf are the folders the index holds for a mail, sorted.
func (w *providerIndexWorld) foldersOf(ctx context.Context, ref, subject string) ([]string, error) {
	hits, err := w.index.Search(ctx, ports.KnowledgeQuery{
		Text: w.bodies[subject], Limit: ports.KnowledgeMaxResults,
		Filter: &ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{Kind: ports.KnowledgeEmail, Refs: []string{ref}}}},
	})
	if err != nil {
		return nil, fmt.Errorf("the chunks of %q: %w", subject, err)
	}
	if len(hits) == 0 {
		return nil, fmt.Errorf("the index holds no chunk of %q with its body", subject)
	}
	folders := slices.Clone(hits[0].Meta.Folders)
	slices.Sort(folders)
	return folders, nil
}

// search calls knowledge.search through the security core, in a scope, as
// the model would in a conversation of that scope.
func (w *providerIndexWorld) search(ctx context.Context, q, name string) ([]knowledge.Result, error) {
	if w.index == nil {
		return nil, errors.New("no pass made: there is no index to search")
	}
	k := w.knowledge()
	i := slices.IndexFunc(k.Scopes, func(s ports.KnowledgeScope) bool { return s.Name == name })
	if i < 0 {
		return nil, fmt.Errorf("no scope %q", name)
	}
	in := k.Scopes[i]
	p, err := policy.WithDefaults(nil, knowledge.Defaults()...)
	if err != nil {
		return nil, fmt.Errorf("policy: %w", err)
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
		Scope:    func(context.Context) (ports.KnowledgeScope, error) { return in, nil },
	}))
	if err != nil {
		return nil, fmt.Errorf("wrap: %w", err)
	}
	tools := registry.New()
	if err := builtin.New(tools, builtin.Module{Manifest: knowledge.Manifest(), Commands: []*command.Command{cmd}}).
		Apply(ports.Settings{}); err != nil {
		return nil, fmt.Errorf("modules: %w", err)
	}
	args, _ := json.Marshal(map[string]any{"query": q, "limit": 20})
	res, err := tools.Execute(ctx, command.Invocation{Conversation: "conversation"},
		ports.ToolCall{ID: "k-1", Name: knowledge.SearchName, Args: args})
	if err != nil {
		return nil, fmt.Errorf("knowledge.search: %w", err)
	}
	if res.Status != command.StatusSuccess {
		return nil, fmt.Errorf("knowledge.search: status %s (%s)", res.Status, res.Note)
	}
	if len(res.Output.Data) == 0 {
		return nil, nil // "No passage matches"
	}
	var data knowledge.Results
	if err := json.Unmarshal(res.Output.Data, &data); err != nil {
		return nil, fmt.Errorf("data %s: %w", res.Output.Data, err)
	}
	return data.Results, nil
}

// pageSize is how many items a fake API gives per page, whatever the
// caller asks: a provider may always answer with fewer items and a link
// to the next page.
const pageSize = 2

// gmailAPI is the Gmail API of one account (REST v1 under
// /gmail/v1/users/me, and its batch endpoint /batch/gmail/v1): labels.list,
// messages.list (labelIds, q with after:/before:, maxResults, pageToken,
// includeSpamTrash) and messages.get (full, metadata, minimal). Label ids
// are not label names: a user label "Work" is "Label_1".
type gmailAPI struct {
	mu       sync.Mutex
	srv      *httptest.Server
	token    string
	labels   []gmailLabel
	messages []*gmailMail
	next     int
	changes  []string // requests that would have changed the mailbox
}

type gmailLabel struct{ id, name, kind string }

type gmailMail struct {
	id                string
	labels            []string // label ids
	from, to, subject string
	body              string
	date              time.Time
}

func newGmailAPI(token string) *gmailAPI {
	g := &gmailAPI{token: token}
	for _, l := range []string{"INBOX", "SENT", "DRAFT", "SPAM", "TRASH", "UNREAD", "STARRED", "IMPORTANT"} {
		g.labels = append(g.labels, gmailLabel{id: l, name: l, kind: "system"})
	}
	g.srv = httptest.NewServer(http.HandlerFunc(g.serve))
	return g
}

func (g *gmailAPI) base() string { return g.srv.URL + "/gmail/v1/users/me" }

// labelID is the id of a label name, created as a user label if new.
func (g *gmailAPI) labelID(name string) string {
	for _, l := range g.labels {
		if l.name == name {
			return l.id
		}
	}
	id := "Label_" + strconv.Itoa(len(g.labels)+1)
	g.labels = append(g.labels, gmailLabel{id: id, name: name, kind: "user"})
	return id
}

func (g *gmailAPI) hold(labels []string, from, to, subject, body string, date time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.next++
	m := &gmailMail{id: fmt.Sprintf("18c%013x", g.next), from: from, to: to, subject: subject, body: body, date: date}
	for _, l := range labels {
		m.labels = append(m.labels, g.labelID(l))
	}
	g.messages = append(g.messages, m)
}

func (g *gmailAPI) find(subject string) *gmailMail {
	for _, m := range g.messages {
		if m.subject == subject {
			return m
		}
	}
	return nil
}

func (g *gmailAPI) unlabel(subject, label string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	m := g.find(subject)
	if m == nil {
		return false, nil
	}
	id := ""
	for _, l := range g.labels {
		if l.name == label {
			id = l.id
		}
	}
	if !slices.Contains(m.labels, id) {
		return true, fmt.Errorf("the mail %q is not under the label %q", subject, label)
	}
	m.labels = slices.DeleteFunc(m.labels, func(l string) bool { return l == id })
	return true, nil
}

func (g *gmailAPI) delete(subject string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := len(g.messages)
	g.messages = slices.DeleteFunc(g.messages, func(m *gmailMail) bool { return m.subject == subject })
	return len(g.messages) < n
}

func (g *gmailAPI) subject(id string) (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, m := range g.messages {
		if m.id == id {
			return m.subject, true
		}
	}
	return "", false
}

func (g *gmailAPI) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+g.token {
		apiError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Request had invalid authentication credentials.")
		return
	}
	if r.Method == http.MethodPost && (r.URL.Path == "/batch/gmail/v1" || r.URL.Path == "/batch") {
		g.batch(w, r)
		return
	}
	path, found := strings.CutPrefix(r.URL.Path, gmailPrefix)
	if !found {
		apiError(w, http.StatusNotFound, "NOT_FOUND", "fake Gmail: no such endpoint")
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	parts := strings.Split(path, "/")
	switch {
	case r.Method == http.MethodGet && path == "labels":
		out := make([]map[string]string, 0, len(g.labels))
		for _, l := range g.labels {
			out = append(out, map[string]string{"id": l.id, "name": l.name, "type": l.kind})
		}
		writeJSON(w, http.StatusOK, map[string]any{"labels": out})
	case r.Method == http.MethodGet && path == "messages":
		g.list(w, r)
	case r.Method == http.MethodGet && len(parts) == 2 && parts[0] == "messages":
		g.get(w, r, parts[1])
	default:
		g.changes = append(g.changes, r.Method+" "+r.URL.Path)
		apiError(w, http.StatusForbidden, "PERMISSION_DENIED", "fake Gmail: Kleia never changes a mailbox")
	}
}

// list answers messages.list: the messages under every label of labelIds
// that match q, newest first, a page at a time.
func (g *gmailAPI) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	for _, id := range q["labelIds"] {
		if !slices.ContainsFunc(g.labels, func(l gmailLabel) bool { return l.id == id }) {
			apiError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "Invalid label: "+id)
			return
		}
	}
	match, err := gmailWindow(q.Get("q"))
	if err != nil {
		apiError(w, http.StatusBadRequest, "INVALID_ARGUMENT", err.Error())
		return
	}
	spamTrash := q.Get("includeSpamTrash") == "true"
	var found []*gmailMail
	for _, m := range g.messages {
		under := !slices.ContainsFunc(q["labelIds"], func(id string) bool { return !slices.Contains(m.labels, id) })
		hidden := !spamTrash && (slices.Contains(m.labels, "SPAM") || slices.Contains(m.labels, "TRASH"))
		if under && !hidden && match(m.date) {
			found = append(found, m)
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].date.After(found[j].date) })
	limit := 100
	if n, err := strconv.Atoi(q.Get("maxResults")); err == nil && n > 0 {
		limit = min(n, 500)
	}
	start := 0
	if t := q.Get("pageToken"); t != "" {
		if start, err = strconv.Atoi(t); err != nil || start < 0 || start > len(found) {
			apiError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "Invalid pageToken")
			return
		}
	}
	end := min(start+min(limit, pageSize), len(found))
	body := map[string]any{"resultSizeEstimate": len(found)}
	if end > start {
		refs := make([]map[string]string, 0, end-start)
		for _, m := range found[start:end] {
			refs = append(refs, map[string]string{"id": m.id, "threadId": m.id})
		}
		body["messages"] = refs
	}
	if end < len(found) {
		body["nextPageToken"] = strconv.Itoa(end)
	}
	writeJSON(w, http.StatusOK, body)
}

// gmailWindow reads the q of a listing of ids: after: and before:, in
// seconds since 1970 or as a YYYY/MM/DD day (UTC here). Anything else is
// refused: the fake does not guess.
func gmailWindow(q string) (func(time.Time) bool, error) {
	var preds []func(time.Time) bool
	for _, term := range strings.Fields(q) {
		op, value, ok := strings.Cut(term, ":")
		if !ok || (op != "after" && op != "before") {
			return nil, fmt.Errorf("fake Gmail: unsupported term %q in a listing of ids", term)
		}
		var at time.Time
		inclusive := false
		if n, err := strconv.ParseInt(value, 10, 64); err == nil {
			at = time.Unix(n, 0)
		} else if d, err := time.Parse("2006/01/02", value); err == nil {
			at, inclusive = d, op == "after"
		} else {
			return nil, fmt.Errorf("fake Gmail: %s: wants seconds since 1970 or YYYY/MM/DD, got %q", op, value)
		}
		if op == "after" {
			preds = append(preds, func(t time.Time) bool { return t.After(at) || (inclusive && t.Equal(at)) })
		} else {
			preds = append(preds, func(t time.Time) bool { return t.Before(at) })
		}
	}
	return func(t time.Time) bool {
		for _, p := range preds {
			if !p(t) {
				return false
			}
		}
		return true
	}, nil
}

// get answers messages.get in the full, metadata or minimal format.
func (g *gmailAPI) get(w http.ResponseWriter, r *http.Request, id string) {
	var m *gmailMail
	for _, c := range g.messages {
		if c.id == id {
			m = c
		}
	}
	if m == nil {
		apiError(w, http.StatusNotFound, "NOT_FOUND", "Requested entity was not found.")
		return
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "full"
	}
	headers := []map[string]string{
		{"name": "From", "value": m.from},
		{"name": "To", "value": m.to},
		{"name": "Subject", "value": m.subject},
		{"name": "Date", "value": m.date.Format(time.RFC1123Z)},
		{"name": "Content-Type", "value": "text/plain; charset=\"UTF-8\""},
	}
	if wanted := r.URL.Query()["metadataHeaders"]; format == "metadata" && len(wanted) > 0 {
		headers = slices.DeleteFunc(headers, func(h map[string]string) bool {
			return !slices.ContainsFunc(wanted, func(n string) bool { return strings.EqualFold(n, h["name"]) })
		})
	}
	payload := map[string]any{"partId": "", "mimeType": "text/plain", "filename": "", "headers": headers}
	if format == "full" {
		payload["body"] = map[string]any{"size": len(m.body), "data": base64.URLEncoding.EncodeToString([]byte(m.body))}
	}
	body := map[string]any{
		"id": m.id, "threadId": m.id, "labelIds": m.labels, "snippet": "",
		"internalDate": strconv.FormatInt(m.date.UnixMilli(), 10), "sizeEstimate": 1024,
	}
	if format != "minimal" {
		body["payload"] = payload
	}
	writeJSON(w, http.StatusOK, body)
}

// batch answers a batch request: a multipart/mixed body of at most 100
// application/http requests, each answered in the same order, as Google's
// batch endpoint does. A part without its own Authorization takes the
// batch's.
func (g *gmailAPI) batch(w http.ResponseWriter, r *http.Request) {
	_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || params["boundary"] == "" {
		apiError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "fake Gmail: a batch is multipart/mixed")
		return
	}
	reader := multipart.NewReader(r.Body, params["boundary"])
	var out bytes.Buffer
	mw := multipart.NewWriter(&out)
	for n := 0; ; n++ {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || n >= 100 {
			apiError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "fake Gmail: unreadable batch, or more than 100 requests")
			return
		}
		inner, err := http.ReadRequest(bufio.NewReader(part))
		if err != nil {
			apiError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "fake Gmail: unreadable request in the batch")
			return
		}
		u, err := url.Parse(inner.RequestURI)
		if err != nil {
			apiError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "fake Gmail: unreadable address in the batch")
			return
		}
		inner.URL, inner.RequestURI = u, ""
		if inner.Header.Get("Authorization") == "" {
			inner.Header.Set("Authorization", r.Header.Get("Authorization"))
		}
		rec := httptest.NewRecorder()
		g.serve(rec, inner.WithContext(r.Context()))
		h := textproto.MIMEHeader{"Content-Type": {"application/http"}}
		if id := part.Header.Get("Content-ID"); id != "" {
			h.Set("Content-ID", "response-"+strings.Trim(id, "<>"))
		}
		pw, err := mw.CreatePart(h)
		if err != nil {
			apiError(w, http.StatusInternalServerError, "INTERNAL", err.Error())
			return
		}
		_, _ = fmt.Fprintf(pw, "HTTP/1.1 %d %s\r\nContent-Type: application/json; charset=UTF-8\r\n\r\n%s",
			rec.Code, http.StatusText(rec.Code), rec.Body.Bytes())
	}
	_ = mw.Close()
	w.Header().Set("Content-Type", "multipart/mixed; boundary="+mw.Boundary())
	_, _ = w.Write(out.Bytes())
}

// graphAPI is Microsoft Graph for one account, under /v1.0/me: mailFolders
// (with $filter on displayName), mailFolders/{id}, mailFolders/{id}/
// childFolders, mailFolders/{id}/messages and messages (with $filter on
// receivedDateTime, $select, $top, $orderby), messages/{id}. A request
// with Prefer: IdType="ImmutableId" gets the immutable ids, which never
// change; any other gets ids that change when the mail moves, as Graph's
// default ids do. Lists answer a page at a time, with @odata.nextLink.
type graphAPI struct {
	mu       sync.Mutex
	srv      *httptest.Server
	token    string
	folders  []*graphFolder
	messages []*graphMail
	next     int
	changes  []string
}

type graphFolder struct {
	id, name, parent, wellKnown string
}

type graphMail struct {
	id                string // immutable
	n                 int    // moves so far: the default id changes with them
	folder            string // folder id
	from, to, subject string
	body              string
	date              time.Time
}

func newGraphAPI(token string) *graphAPI {
	g := &graphAPI{token: token}
	for _, f := range []struct{ name, wellKnown string }{
		{"Inbox", "inbox"}, {"Drafts", "drafts"}, {"Sent Items", "sentitems"},
		{"Deleted Items", "deleteditems"}, {"Junk Email", "junkemail"}, {"Archive", "archive"},
	} {
		g.folders = append(g.folders, &graphFolder{id: "AAMkF-" + f.wellKnown, name: f.name, wellKnown: f.wellKnown})
	}
	g.srv = httptest.NewServer(http.HandlerFunc(g.serve))
	return g
}

func (g *graphAPI) base() string { return g.srv.URL + "/v1.0/me" }

// folderAt is the folder of a path ("Projects/Kleia"), created if new.
func (g *graphAPI) folderAt(path string) *graphFolder {
	parent := ""
	var f *graphFolder
	for name := range strings.SplitSeq(path, "/") {
		i := slices.IndexFunc(g.folders, func(c *graphFolder) bool { return c.parent == parent && c.name == name })
		if i < 0 {
			f = &graphFolder{id: "AAMkF-f" + strconv.Itoa(len(g.folders)+1), name: name, parent: parent}
			g.folders = append(g.folders, f)
		} else {
			f = g.folders[i]
		}
		parent = f.id
	}
	return f
}

func (g *graphAPI) hold(folder, from, to, subject, body string, date time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.next++
	g.messages = append(g.messages, &graphMail{
		id: "AAMkI-" + strconv.Itoa(g.next), folder: g.folderAt(folder).id,
		from: from, to: to, subject: subject, body: body, date: date,
	})
}

// mutableID is the default id of a mail: it changes when the mail moves.
func (m *graphMail) mutableID() string {
	return fmt.Sprintf("AAMkV-%s-%d", strings.TrimPrefix(m.id, "AAMkI-"), m.n)
}

func (g *graphAPI) byID(id string) *graphMail {
	for _, m := range g.messages {
		if m.id == id || m.mutableID() == id {
			return m
		}
	}
	return nil
}

func (g *graphAPI) move(subject, folder string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	i := slices.IndexFunc(g.messages, func(m *graphMail) bool { return m.subject == subject })
	if i < 0 {
		return false, nil
	}
	f := slices.IndexFunc(g.folders, func(c *graphFolder) bool { return c.name == folder && c.parent == "" })
	if f < 0 {
		return true, fmt.Errorf("no Outlook folder %q", folder)
	}
	g.messages[i].folder = g.folders[f].id
	g.messages[i].n++
	return true, nil
}

func (g *graphAPI) delete(subject string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := len(g.messages)
	g.messages = slices.DeleteFunc(g.messages, func(m *graphMail) bool { return m.subject == subject })
	return len(g.messages) < n
}

func (g *graphAPI) subject(id string) (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if m := g.byID(id); m != nil {
		return m.subject, true
	}
	return "", false
}

// folder is the folder a path segment names: its id or its well-known
// name.
func (g *graphAPI) folder(ref string) *graphFolder {
	for _, f := range g.folders {
		if f.id == ref || (f.wellKnown != "" && strings.EqualFold(f.wellKnown, ref)) {
			return f
		}
	}
	return nil
}

func (g *graphAPI) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+g.token {
		graphError(w, http.StatusUnauthorized, "InvalidAuthenticationToken", "Access token is empty or invalid.")
		return
	}
	path, found := strings.CutPrefix(r.URL.Path, "/v1.0/me/")
	if !found || r.Method != http.MethodGet {
		g.mu.Lock()
		g.changes = append(g.changes, r.Method+" "+r.URL.Path)
		g.mu.Unlock()
		graphError(w, http.StatusForbidden, "ErrorAccessDenied", "fake Graph: Kleia never changes a mailbox")
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	immutable := prefers(r, `IdType="ImmutableId"`)
	parts := strings.Split(path, "/")
	switch {
	case path == "mailFolders":
		g.listFolders(w, r, "")
	case len(parts) == 2 && parts[0] == "mailFolders":
		f := g.folder(parts[1])
		if f == nil {
			graphError(w, http.StatusNotFound, "ErrorItemNotFound", "The specified object was not found in the store.")
			return
		}
		writeJSON(w, http.StatusOK, selected(g.folderResource(f), r.URL.Query().Get("$select")))
	case len(parts) == 3 && parts[0] == "mailFolders" && parts[2] == "childFolders":
		f := g.folder(parts[1])
		if f == nil {
			graphError(w, http.StatusNotFound, "ErrorItemNotFound", "The specified object was not found in the store.")
			return
		}
		g.listFolders(w, r, f.id)
	case len(parts) == 3 && parts[0] == "mailFolders" && parts[2] == "messages":
		f := g.folder(parts[1])
		if f == nil {
			graphError(w, http.StatusNotFound, "ErrorItemNotFound", "The specified object was not found in the store.")
			return
		}
		g.listMessages(w, r, f.id, immutable)
	case path == "messages":
		g.listMessages(w, r, "", immutable)
	case len(parts) == 2 && parts[0] == "messages":
		m := g.byID(parts[1])
		if m == nil {
			graphError(w, http.StatusNotFound, "ErrorItemNotFound", "The specified object was not found in the store.")
			return
		}
		writeJSON(w, http.StatusOK, selected(g.messageResource(m, immutable), r.URL.Query().Get("$select")))
	case len(parts) == 3 && parts[0] == "messages" && parts[2] == "attachments":
		// The mail of these scenarios has no attachment (E24-6).
		if g.byID(parts[1]) == nil {
			graphError(w, http.StatusNotFound, "ErrorItemNotFound", "The specified object was not found in the store.")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"value": []any{}})
	default:
		graphError(w, http.StatusBadRequest, "BadRequest", "fake Graph: unsupported request "+path)
	}
}

func (g *graphAPI) folderResource(f *graphFolder) map[string]any {
	children := 0
	for _, c := range g.folders {
		if c.parent == f.id {
			children++
		}
	}
	return map[string]any{"id": f.id, "displayName": f.name, "parentFolderId": f.parent, "childFolderCount": children}
}

func (g *graphAPI) messageResource(m *graphMail, immutable bool) map[string]any {
	id := m.mutableID()
	if immutable {
		id = m.id
	}
	return map[string]any{
		"id": id, "subject": m.subject, "receivedDateTime": m.date.UTC().Format(time.RFC3339),
		"from": recipient(m.from), "toRecipients": []map[string]any{recipient(m.to)}, "ccRecipients": []map[string]any{},
		"parentFolderId": m.folder, "isRead": true, "hasAttachments": false,
		"body":              map[string]any{"contentType": "text", "content": m.body},
		"internetMessageId": "<" + m.id + "@outlook.test>",
	}
}

// listFolders lists the folders under a parent ("" for the top), or those
// of a displayName when $filter asks so.
func (g *graphAPI) listFolders(w http.ResponseWriter, r *http.Request, parent string) {
	q := r.URL.Query()
	keep := func(*graphFolder) bool { return true }
	if f := q.Get("$filter"); f != "" {
		name, ok := strings.CutPrefix(f, "displayName eq '")
		if !ok || !strings.HasSuffix(name, "'") {
			graphError(w, http.StatusBadRequest, "BadRequest", "fake Graph: unsupported $filter on folders: "+f)
			return
		}
		name = strings.ReplaceAll(strings.TrimSuffix(name, "'"), "''", "'")
		keep = func(c *graphFolder) bool { return c.name == name }
	}
	var out []map[string]any
	for _, f := range g.folders {
		if f.parent == parent && keep(f) {
			out = append(out, selected(g.folderResource(f), q.Get("$select")))
		}
	}
	g.page(w, r, out)
}

// listMessages lists the messages of a folder ("" for every folder) within
// $filter, newest first.
func (g *graphAPI) listMessages(w http.ResponseWriter, r *http.Request, folder string, immutable bool) {
	q := r.URL.Query()
	match, err := graphWindow(q.Get("$filter"))
	if err != nil {
		graphError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	if q.Get("$search") != "" {
		graphError(w, http.StatusBadRequest, "BadRequest", "fake Graph: no $search in a listing of ids")
		return
	}
	var found []*graphMail
	for _, m := range g.messages {
		if (folder == "" || m.folder == folder) && match(m.date) {
			found = append(found, m)
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].date.After(found[j].date) })
	out := make([]map[string]any, 0, len(found))
	for _, m := range found {
		out = append(out, selected(g.messageResource(m, immutable), q.Get("$select")))
	}
	g.page(w, r, out)
}

// page answers one page of a list: at most $top items (10 by default),
// and never more than pageSize, from $skip, with @odata.nextLink to the
// rest.
func (g *graphAPI) page(w http.ResponseWriter, r *http.Request, items []map[string]any) {
	q := r.URL.Query()
	top := 10
	if n, err := strconv.Atoi(q.Get("$top")); err == nil && n > 0 {
		top = n
	}
	skip := 0
	if s := q.Get("$skip"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			graphError(w, http.StatusBadRequest, "BadRequest", "fake Graph: invalid $skip")
			return
		}
		skip = min(n, len(items))
	}
	end := min(skip+min(top, pageSize), len(items))
	body := map[string]any{"value": items[skip:end]}
	if end < len(items) {
		next := url.Values{}
		for k, v := range q {
			next[k] = v
		}
		next.Set("$skip", strconv.Itoa(end))
		body["@odata.nextLink"] = g.srv.URL + r.URL.Path + "?" + next.Encode()
	}
	writeJSON(w, http.StatusOK, body)
}

// graphWindow reads the $filter of a listing of ids: receivedDateTime
// compared (ge, gt, le, lt) to an instant, terms joined by "and". Anything
// else is refused: the fake does not guess.
func graphWindow(filter string) (func(time.Time) bool, error) {
	var preds []func(time.Time) bool
	if strings.TrimSpace(filter) != "" {
		for term := range strings.SplitSeq(filter, " and ") {
			f := strings.Fields(term)
			if len(f) != 3 || f[0] != "receivedDateTime" {
				return nil, fmt.Errorf("fake Graph: unsupported $filter term %q", term)
			}
			at, err := time.Parse(time.RFC3339, strings.Trim(f[2], "'"))
			if err != nil {
				return nil, fmt.Errorf("fake Graph: $filter wants an RFC 3339 instant, got %q", f[2])
			}
			switch f[1] {
			case "ge":
				preds = append(preds, func(t time.Time) bool { return !t.Before(at) })
			case "gt":
				preds = append(preds, func(t time.Time) bool { return t.After(at) })
			case "le":
				preds = append(preds, func(t time.Time) bool { return !t.After(at) })
			case "lt":
				preds = append(preds, func(t time.Time) bool { return t.Before(at) })
			default:
				return nil, fmt.Errorf("fake Graph: unsupported $filter operator %q", f[1])
			}
		}
	}
	return func(t time.Time) bool {
		for _, p := range preds {
			if !p(t) {
				return false
			}
		}
		return true
	}, nil
}
