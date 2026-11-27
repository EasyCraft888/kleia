package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the contacts in the search scope (E28-6, ADR 0081), on the
// email indexing world (email_index_steps_test.go): its indexer gets the
// contacts module's feed, over in-memory contacts (toolBook) behind the
// module's factories, and the email rules naming a contact or a group are
// resolved through the contacts directory, as cmd/assistant wires it.

// peopleStamp is the stamp of the scenario's contacts accounts.
const peopleStamp = "aaaaaaaaaaaaaaaa"

// peopleWorld are the contacts accounts of a scenario.
type peopleWorld struct {
	mu       sync.Mutex
	accounts map[string]*toolBook
	off      map[string]bool // accounts turned off: gone from the settings
	resolved *knowledge.ContactRules
	// before is the number of document texts embedded before the last
	// pass.
	before int
}

// rules resolves the email rules naming a contact or a group over the
// directory; nil for a scenario without contacts.
func (p *peopleWorld) rules() *knowledge.ContactRules {
	if p == nil {
		return nil
	}
	return p.resolved
}

func (p *peopleWorld) book(id string) (*toolBook, error) {
	b, ok := p.accounts[id]
	if !ok {
		return nil, fmt.Errorf("no contacts source %q", id)
	}
	return b, nil
}

// deps are the contacts module's dependencies as cmd/assistant wires them,
// the accounts google ones over their in-memory books.
func (p *peopleWorld) deps() contacts.Deps {
	open := func(acc contacts.Account) (contacts.ContactBook, error) {
		p.mu.Lock()
		defer p.mu.Unlock()
		b, ok := p.accounts[acc.ID]
		if !ok {
			return nil, contacts.ErrUnknownAccount
		}
		return b, nil
	}
	return contacts.Deps{
		Settings: func() ports.Settings {
			p.mu.Lock()
			defer p.mu.Unlock()
			accounts := map[string]ports.AccountConfig{}
			for id := range p.accounts {
				if !p.off[id] {
					cfg := fmt.Sprintf(`{"mailAccount":%q,"address":"%s@example.test"}`, id, id)
					accounts[id] = ports.AccountConfig{Kind: contacts.KindGoogle, Stamp: peopleStamp, Config: json.RawMessage(cfg)}
				}
			}
			return ports.Settings{Modules: map[string]ports.ModuleConfig{contacts.ID: {Accounts: accounts}}}
		},
		Open: map[string]func(contacts.Account) (contacts.ContactBook, error){contacts.KindGoogle: open},
	}
}

// peopleResolver is cmd/assistant's resolver: the directory's addresses.
type peopleResolver struct{ dir *contacts.Directory }

func (r peopleResolver) Addresses(ctx context.Context, ref string) ([]string, error) {
	return r.dir.Addresses(ctx, ref) //nolint:wrapcheck // read as "does not resolve"
}

func (r peopleResolver) GroupAddresses(ctx context.Context, ref string) ([]string, error) {
	addresses, _, err := r.dir.GroupAddresses(ctx, ref)
	return addresses, err //nolint:wrapcheck // read as "does not resolve"
}

// contactRef is the reference of the contact named in the account.
func (p *peopleWorld) contactRef(account, name string) (string, error) {
	b, err := p.book(account)
	if err != nil {
		return "", err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	c := b.byName(name)
	if c == nil {
		return "", fmt.Errorf("no contact %q in %q", name, account)
	}
	return contacts.Ref(account, peopleStamp, c.ID), nil
}

// anyContactRef is the reference of the contact named, in any account.
func (p *peopleWorld) anyContactRef(name string) (string, error) {
	for id := range p.accounts {
		if ref, err := p.contactRef(id, name); err == nil {
			return ref, nil
		}
	}
	return "", fmt.Errorf("no contact %q", name)
}

// anyGroupRef is the reference of the group named, in any account.
func (p *peopleWorld) anyGroupRef(name string) (string, error) {
	for id, b := range p.accounts {
		if slices.ContainsFunc(b.groups, func(g contacts.Group) bool { return g.Name == name }) {
			return contacts.GroupRef(id, peopleStamp, "grp-"+name), nil
		}
	}
	return "", fmt.Errorf("no group %q", name)
}

// nameOf is the name of the contact an index reference names.
func (p *peopleWorld) nameOf(ref string) (string, error) {
	account, _, id, err := contacts.ParseRef(ref)
	if err != nil {
		return "", fmt.Errorf("the reference %q is not a contact reference: %w", ref, err)
	}
	b, err := p.book(account)
	if err != nil {
		return "", err
	}
	c, err := b.Get(context.Background(), id)
	if err != nil {
		return "", fmt.Errorf("the indexed contact %q: %w", ref, err)
	}
	return contacts.Name(c), nil
}

func initContactsScope(sc *godog.ScenarioContext) {
	var refused error
	existing := func() (*emailIndexWorld, error) {
		if eiw == nil {
			return nil, errors.New("no mail: the Background declares it")
		}
		return eiw, nil
	}
	people := func() (*emailIndexWorld, error) {
		w, err := existing()
		if err != nil {
			return nil, err
		}
		if w.people == nil {
			return nil, errors.New("no contacts: the Background declares them")
		}
		return w, nil
	}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		refused = nil
		return ctx, nil
	})

	// The contacts.
	step(sc, `^the contacts source "([^"]+)" holds the contacts:$`, func(id string, table *godog.Table) error {
		w, err := existing()
		if err != nil {
			return err
		}
		if w.people == nil {
			w.people = &peopleWorld{accounts: map[string]*toolBook{}, off: map[string]bool{}}
			w.people.resolved = knowledge.NewContactRules(peopleResolver{dir: contacts.NewDirectory(w.people.deps())})
		}
		b := &toolBook{}
		w.people.accounts[id] = b
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		for _, r := range rows {
			c := contacts.Contact{DisplayName: r["name"], Organization: r["organization"], JobTitle: r["job title"], Notes: r["notes"]}
			for _, e := range splitList(r["emails"]) {
				c.Emails = append(c.Emails, contacts.Email{Address: e, Label: contacts.LabelWork})
			}
			for _, ph := range splitList(r["phones"]) {
				c.Phones = append(c.Phones, contacts.Phone{Number: ph, Label: contacts.LabelMobile})
			}
			for _, g := range splitList(r["groups"]) {
				c.Groups = append(c.Groups, "grp-"+g)
				if !slices.ContainsFunc(b.groups, func(x contacts.Group) bool { return x.Name == g }) {
					b.groups = append(b.groups, contacts.Group{ID: "grp-" + g, Name: g})
				}
			}
			b.add(c)
		}
		return nil
	})
	step(sc, `^the contacts source "([^"]+)" also holds the contact "([^"]+)" of "([^"]+)"$`, func(id, name, address string) error {
		w, err := people()
		if err != nil {
			return err
		}
		b, err := w.people.book(id)
		if err != nil {
			return err
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		b.add(contacts.Contact{DisplayName: name, Emails: []contacts.Email{{Address: address, Label: contacts.LabelHome}}})
		return nil
	})
	edit := func(id, name string, change func(*contacts.Contact)) error {
		w, err := people()
		if err != nil {
			return err
		}
		b, err := w.people.book(id)
		if err != nil {
			return err
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		c := b.byName(name)
		if c == nil {
			return fmt.Errorf("no contact %q in %q", name, id)
		}
		change(c)
		c.Version = "v2"
		return nil
	}
	step(sc, `^the contact "([^"]+)" of "([^"]+)" now has the notes "([^"]+)"$`, func(name, id, notes string) error {
		return edit(id, name, func(c *contacts.Contact) { c.Notes = notes })
	})
	step(sc, `^the contact "([^"]+)" of "([^"]+)" gains the address "([^"]+)"$`, func(name, id, address string) error {
		return edit(id, name, func(c *contacts.Contact) {
			c.Emails = append(c.Emails, contacts.Email{Address: address, Label: contacts.LabelHome})
		})
	})
	step(sc, `^the contact "([^"]+)" was deleted from "([^"]+)"$`, func(name, id string) error {
		w, err := people()
		if err != nil {
			return err
		}
		b, err := w.people.book(id)
		if err != nil {
			return err
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		i := slices.IndexFunc(b.people, func(c *contacts.Contact) bool { return contacts.Name(*c) == name })
		if i < 0 {
			return fmt.Errorf("no contact %q in %q", name, id)
		}
		b.people = slices.Delete(b.people, i, i+1)
		return nil
	})
	step(sc, `^the contacts of "([^"]+)" are turned off$`, func(id string) error {
		w, err := people()
		if err != nil {
			return err
		}
		w.people.mu.Lock()
		defer w.people.mu.Unlock()
		w.people.off[id] = true
		return nil
	})
	step(sc, `^the user's contamination settings no longer count the source "([^"]+)"$`, func(src string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		w.ignored = append(w.ignored, ports.TaintSource(src))
		return nil
	})

	// The scope.
	step(sc, `^the default scope holds the contacts of "([^"]+)"$`, func(id string) error {
		w, err := people()
		if err != nil {
			return err
		}
		return w.addSources(ports.KnowledgeScopeSource{Kind: ports.KnowledgeContact, Ref: id})
	})
	step(sc, `^the default scope holds the contacts of "([^"]+)" with the rules:$`, func(id string, table *godog.Table) error {
		w, err := people()
		if err != nil {
			return err
		}
		src, err := w.people.source(ports.KnowledgeContact, id, table)
		if err != nil {
			return err
		}
		return w.addSources(src)
	})
	step(sc, `^the default scope holds the mail of the account "([^"]+)" with the contact rules:$`, func(id string, table *godog.Table) error {
		w, err := people()
		if err != nil {
			return err
		}
		src, err := w.people.source(ports.KnowledgeEmail, id, table)
		if err != nil {
			return err
		}
		return w.addSources(src)
	})
	step(sc, `^the scope "([^"]+)" holds the mail of the account "([^"]+)"$`, func(name, id string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		k := w.knowledge()
		k.Scopes = append(k.Scopes, ports.KnowledgeScope{
			ID: strings.ToLower(name), Name: name, Sources: []ports.KnowledgeScopeSource{{Kind: ports.KnowledgeEmail, Ref: id}},
		})
		if err := scope.Validate(k); err != nil {
			return fmt.Errorf("the settings refuse the scope: %w", err)
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		w.scopes = k.Scopes
		return nil
	})
	step(sc, `^a scope is saved with an? (email|contact) source of "([^"]+)" and the rule (include|exclude) on "([^"]+)" of "([^"]*)"$`,
		func(kind, account, rule, dimension, value string) {
			src := ports.KnowledgeScopeSource{Kind: kind, Ref: account}
			r := []ports.KnowledgeRule{{Dimension: dimension, Value: value}}
			if rule == "include" {
				src.Include = r
			} else {
				src.Exclude = r
			}
			refused = scope.Validate(ports.KnowledgeSettings{
				Scopes:       []ports.KnowledgeScope{{ID: scope.DefaultID, Name: scope.DefaultName, Sources: []ports.KnowledgeScopeSource{src}}},
				DefaultScope: scope.DefaultID,
			})
		})
	step(sc, `^the scope is refused with the code "([^"]+)"$`, func(code string) error {
		c, ok := errcode.As(refused)
		if !ok || string(c.Code) != code {
			return fmt.Errorf("the scope was refused with %w, want %s", refused, code)
		}
		return nil
	})

	// The passes.
	step(sc, `^the indexer (?:indexes|indexed) the contacts$`, func(ctx context.Context) error {
		w, err := people()
		if err != nil {
			return err
		}
		w.people.before = len(w.embedder.documents())
		return w.pass(ctx)
	})

	// What the index holds.
	step(sc, `^the index holds exactly the contacts:$`, func(ctx context.Context, table *godog.Table) error {
		w, err := people()
		if err != nil {
			return err
		}
		if w.index == nil {
			return errors.New("no pass made: there is no index")
		}
		sources, err := w.index.Sources(ctx)
		if err != nil {
			return fmt.Errorf("indexed sources: %w", err)
		}
		var got []string
		for _, s := range sources {
			if s.Kind != ports.KnowledgeContact {
				continue
			}
			name, err := w.people.nameOf(s.Ref)
			if err != nil {
				return err
			}
			got = append(got, name)
		}
		slices.Sort(got)
		want := firstColumn(table)
		if !slices.Equal(got, want) {
			return fmt.Errorf("the index holds the contacts %q, want %q", got, want)
		}
		return nil
	})
	step(sc, `^the last pass embedded exactly the contacts:$`, func(table *godog.Table) error {
		w, err := people()
		if err != nil {
			return err
		}
		var got []string
		for _, d := range w.embedder.documents()[w.people.before:] {
			for line := range strings.SplitSeq(d, "\n") {
				if name, ok := strings.CutPrefix(line, "Name: "); ok {
					got = append(got, name)
				}
			}
		}
		slices.Sort(got)
		if want := firstColumn(table); !slices.Equal(got, want) {
			return fmt.Errorf("the last pass embedded the contacts %q, want %q", got, want)
		}
		return nil
	})
	step(sc, `^a knowledge search for "([^"]+)" finds the contact "([^"]+)"$`, func(ctx context.Context, q, name string) error {
		w, err := people()
		if err != nil {
			return err
		}
		results, err := w.search(ctx, q)
		if err != nil {
			return err
		}
		var found []string
		for _, r := range results {
			if r.Kind != ports.KnowledgeContact {
				continue
			}
			got, err := w.people.nameOf(r.Source)
			if err != nil {
				return err
			}
			if got == name && strings.Contains(strings.ToLower(r.Text), strings.ToLower(q)) {
				return nil
			}
			found = append(found, got)
		}
		return fmt.Errorf("the search for %q found the contacts %q, not %q with the word", q, found, name)
	})
	step(sc, `^a knowledge search for "([^"]+)" finds no contact$`, func(ctx context.Context, q string) error {
		w, err := people()
		if err != nil {
			return err
		}
		results, err := w.search(ctx, q)
		if err != nil {
			return err
		}
		for _, r := range results {
			if r.Kind == ports.KnowledgeContact && strings.Contains(strings.ToLower(r.Text), strings.ToLower(q)) {
				return fmt.Errorf("the search for %q found the contact %s: %q", q, r.Source, r.Text)
			}
		}
		return nil
	})
	step(sc, `^the search result taints the conversation as "([^"]+)"$`, func(src string) error {
		w, err := existing()
		if err != nil {
			return err
		}
		res := w.searched
		if !res.Untrusted || !res.Contaminates || !slices.Contains(res.Output.Sources, ports.TaintSource(src)) {
			return fmt.Errorf("untrusted %v, contaminates %v, sources %v", res.Untrusted, res.Contaminates, res.Output.Sources)
		}
		return nil
	})
}

// source is a source of the kind on the account, with the rules of the
// table: a contact, a contact_group or a group named, the others as they
// are.
func (p *peopleWorld) source(kind, account string, table *godog.Table) (ports.KnowledgeScopeSource, error) {
	rows, err := tableRows(table)
	if err != nil {
		return ports.KnowledgeScopeSource{}, err
	}
	src := ports.KnowledgeScopeSource{Kind: kind, Ref: account}
	for _, r := range rows {
		value := r["value"]
		switch r["dimension"] {
		case ports.RuleContact:
			value, err = p.anyContactRef(value)
		case ports.RuleContactGroup, ports.RuleGroup:
			value, err = p.anyGroupRef(value)
		}
		if err != nil {
			return src, err
		}
		rule := ports.KnowledgeRule{Dimension: r["dimension"], Value: value}
		switch r["rule"] {
		case "include":
			src.Include = append(src.Include, rule)
		case "exclude":
			src.Exclude = append(src.Exclude, rule)
		default:
			return src, fmt.Errorf("unknown rule %q", r["rule"])
		}
	}
	return src, nil
}

// firstColumn is the first cell of each row of a table, sorted.
func firstColumn(table *godog.Table) []string {
	var out []string
	for _, row := range table.Rows {
		out = append(out, row.Cells[0].Value)
	}
	slices.Sort(out)
	return out
}
