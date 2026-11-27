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

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the contacts tools (E28-5, ADR 0081): contacts.Tools wrapped by
// the real security core (policy with the contacts defaults and the
// contamination settings, Command), the approvals and the journal being
// commandtest's doubles. Each account is an in-memory ContactBook and
// ContactEditor (toolBook) behind the module's factories, as any kind is:
// the accounts are google ones, and "an account that cannot be written" a
// microsoft one whose OpenEditor is not wired.

type contactsToolsWorld struct {
	order    []string
	accounts map[string]*contactsToolAccount
	ignored  []ports.TaintSource

	approver  *commandtest.Approver
	onApprove func()

	tool string
	res  command.Result
}

type contactsToolAccount struct {
	id, stamp, kind string
	// modelStamp is the stamp of the references the model holds.
	modelStamp string
	book       *toolBook
}

func initContactsTools(sc *godog.ScenarioContext) {
	var w *contactsToolsWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &contactsToolsWorld{accounts: map[string]*contactsToolAccount{}}
		w.approver = &commandtest.Approver{Log: &commandtest.Log{}, Decide: func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			if w.onApprove != nil {
				w.onApprove()
			}
			return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce}, nil
		}}
		return ctx, nil
	})

	// The accounts.
	step(sc, `^the contacts account "([^"]+)" holds the contacts:$`, func(id string, table *godog.Table) error {
		return w.addContacts(id, table)
	})
	step(sc, `^the contacts account "([^"]+)" does not answer$`, func(id string) {
		w.account(id).book.down = true
	})
	step(sc, `^the contacts account "([^"]+)" cannot be written$`, func(id string) {
		w.account(id).kind = contacts.KindMicrosoft
	})
	step(sc, `^the contact "([^"]+)" of "([^"]+)" has the notes "([^"]+)"$`, func(name, id, notes string) error {
		c := w.account(id).book.byName(name)
		if c == nil {
			return fmt.Errorf("no contact %q", name)
		}
		c.Notes = notes
		return nil
	})
	step(sc, `^the user's contamination settings ignore the contacts$`, func() {
		w.ignored = append(w.ignored, ports.SourceContacts)
	})
	step(sc, `^the contact "([^"]+)" of "([^"]+)" changes while the approval is open$`, func(name, id string) {
		w.onApprove = func() {
			b := w.accounts[id].book
			b.mu.Lock()
			defer b.mu.Unlock()
			if c := b.byName(name); c != nil {
				c.Nickname = "changed elsewhere"
				c.Version = "v2"
			}
		}
	})
	step(sc, `^the contacts account "([^"]+)" was removed and added again since the model read "([^"]+)"$`, func(id, _ string) {
		w.account(id).stamp = "bbbbbbbbbbbbbbbb"
	})

	// What the model does.
	step(sc, `^the model calls "(contacts\.[a-z]+)" with (\{.*\})$`, func(ctx context.Context, tool, args string) error {
		return w.call(ctx, tool, args)
	})
	step(sc, `^the model calls "(contacts\.[a-z]+)" on the contact "([^"]+)"(?: with (\{.*\}))?$`, func(ctx context.Context, tool, name, args string) error {
		ref, err := w.ref(name)
		if err != nil {
			return err
		}
		return w.callWith(ctx, tool, args, "id", ref)
	})
	step(sc, `^the model calls "(contacts\.[a-z]+)" on the group "([^"]+)" of "([^"]+)"$`, func(ctx context.Context, tool, group, id string) error {
		acc := w.account(id)
		return w.callWith(ctx, tool, "", "group", contacts.GroupRef(acc.id, acc.modelStamp, "grp-"+group))
	})

	// Outcomes.
	step(sc, `^the contacts call succeeds$`, func() error { return w.status(command.StatusSuccess) })
	step(sc, `^the contacts call succeeds, without approval$`, func() error {
		return errors.Join(w.status(command.StatusSuccess), w.noApproval())
	})
	step(sc, `^the contacts call is refused as invalid arguments$`, func() error { return w.status(command.StatusInvalidArgs) })
	step(sc, `^the contacts call is refused as invalid arguments, with the code "([^"]+)"$`, func(code string) error {
		return errors.Join(w.status(command.StatusInvalidArgs), w.code(code, ""))
	})
	step(sc, `^the contacts call fails with the code "([^"]+)"$`, func(code string) error {
		return errors.Join(w.status(command.StatusFailed), w.code(code, ""))
	})
	step(sc, `^the contacts call fails with the code "([^"]+)" naming the account "([^"]+)"$`, func(code, account string) error {
		return errors.Join(w.status(command.StatusFailed), w.code(code, account))
	})
	step(sc, `^no contacts approval was asked$`, func() error { return w.noApproval() })
	step(sc, `^a contacts approval was asked for "([^"]+)", showing:$`, func(tool string, table *godog.Table) error {
		req, err := w.request(tool)
		if err != nil {
			return err
		}
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if got := req.Details[r["detail"]]; got != r["value"] {
				return fmt.Errorf("detail %s = %q, want %q (details %v)", r["detail"], got, r["value"], req.Details)
			}
		}
		if req.View != contacts.ViewContact {
			return fmt.Errorf("view %q", req.View)
		}
		return nil
	})
	step(sc, `^the contacts approval names the account "([^"]+)"$`, func(id string) error {
		req, err := w.request(w.tool)
		if err != nil {
			return err
		}
		var args struct {
			Account string `json:"account"`
		}
		if err := json.Unmarshal(req.Args, &args); err != nil || args.Account != id {
			return fmt.Errorf("approved arguments %s", req.Args)
		}
		return nil
	})
	step(sc, `^the contacts approval may be granted for the session$`, func() error {
		req, err := w.request(w.tool)
		if err != nil {
			return err
		}
		if !slices.Contains(req.Scopes, ports.ScopeSession) {
			return fmt.Errorf("scopes offered %v", req.Scopes)
		}
		return nil
	})
	step(sc, `^the contacts result taints the conversation as "([^"]+)"$`, func(src string) error {
		if !w.res.Untrusted || !w.res.Contaminates || src != string(ports.SourceContacts) {
			return fmt.Errorf("untrusted %v, contaminates %v", w.res.Untrusted, w.res.Contaminates)
		}
		return nil
	})
	step(sc, `^the contacts result is external content that does not taint the conversation$`, func() error {
		if !w.res.Untrusted || w.res.Contaminates {
			return fmt.Errorf("untrusted %v, contaminates %v", w.res.Untrusted, w.res.Contaminates)
		}
		return nil
	})

	// What the model sees.
	step(sc, `^the model sees the contacts, in order:$`, func(table *godog.Table) error {
		out, err := w.listing()
		if err != nil {
			return err
		}
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		if len(rows) != len(out.Contacts) {
			return fmt.Errorf("%d contacts, want %d: %+v", len(out.Contacts), len(rows), out.Contacts)
		}
		for i, r := range rows {
			c := out.Contacts[i]
			if c.Name != r["name"] || c.Account != r["account"] || !strings.HasPrefix(c.ID, c.Account+".") {
				return fmt.Errorf("contact %d = %+v, want %v", i, c, r)
			}
		}
		return nil
	})
	step(sc, `^the model sees the contacts group "([^"]+)" of "([^"]+)"$`, func(name, account string) error {
		out, err := w.listing()
		if err != nil {
			return err
		}
		for _, g := range out.Groups {
			if g.Name == name && g.Account == account && strings.HasPrefix(g.ID, account+".") {
				return nil
			}
		}
		return fmt.Errorf("groups %+v", out.Groups)
	})
	step(sc, `^the model sees (\d+) contacts, and the limits (\{.*\})$`, func(n int, limits string) error {
		out, err := w.listing()
		if err != nil {
			return err
		}
		got, _ := json.Marshal(out.Limits)
		var a, b any
		_ = json.Unmarshal(got, &a)
		_ = json.Unmarshal([]byte(limits), &b)
		if len(out.Contacts) != n || fmt.Sprint(a) != fmt.Sprint(b) {
			return fmt.Errorf("%d contacts, limits %s", len(out.Contacts), got)
		}
		return nil
	})
	step(sc, `^the model sees the contacts account error "([^"]+)" with the code "([^"]+)"$`, func(account, code string) error {
		out, err := w.listing()
		if err != nil {
			return err
		}
		if len(out.Errors) != 1 || out.Errors[0].Account != account || out.Errors[0].Error != code {
			return fmt.Errorf("errors %+v", out.Errors)
		}
		return nil
	})
	step(sc, `^the model reads the contact "([^"]+)" with the notes "([^"]+)"$`, func(name, notes string) error {
		var out struct {
			Contact struct{ Name, Notes string }
		}
		if err := json.Unmarshal([]byte(w.res.Output.Text), &out); err != nil {
			return fmt.Errorf("output %q: %w", w.res.Output.Text, err)
		}
		if out.Contact.Name != name || out.Contact.Notes != notes {
			return fmt.Errorf("read %+v", out.Contact)
		}
		return nil
	})

	// What the accounts hold.
	step(sc, `^the account "([^"]+)" holds the contact "([^"]+)" with the email "([^"]+)"$`, func(id, name, email string) error {
		b := w.account(id).book
		b.mu.Lock()
		defer b.mu.Unlock()
		c := b.byName(name)
		if c == nil || len(c.Emails) != 1 || c.Emails[0].Address != email {
			return fmt.Errorf("contact %+v", c)
		}
		return nil
	})
	step(sc, `^the account "([^"]+)" holds no contact "([^"]+)"$`, func(id, name string) error {
		b := w.account(id).book
		b.mu.Lock()
		defer b.mu.Unlock()
		if c := b.byName(name); c != nil {
			return fmt.Errorf("contact %+v", c)
		}
		return nil
	})
	step(sc, `^the account "([^"]+)" updated "([^"]+)" at the version it showed$`, func(id, name string) error {
		req, err := w.request(w.tool)
		if err != nil {
			return err
		}
		var args struct{ Version string }
		_ = json.Unmarshal(req.Args, &args)
		b := w.account(id).book
		b.mu.Lock()
		defer b.mu.Unlock()
		c := b.byName(name)
		if c == nil || args.Version == "" || !slices.Equal(b.writes, []string{"update " + string(c.ID) + " at " + args.Version}) {
			return fmt.Errorf("writes %v, version %q", b.writes, args.Version)
		}
		return nil
	})
	step(sc, `^the account "([^"]+)" holds the contact "([^"]+)" with the job title "([^"]+)" and no phone$`, func(id, name, title string) error {
		b := w.account(id).book
		b.mu.Lock()
		defer b.mu.Unlock()
		c := b.byName(name)
		if c == nil || c.JobTitle != title || len(c.Phones) != 0 || c.Organization == "" {
			return fmt.Errorf("contact %+v", c)
		}
		return nil
	})
	step(sc, `^the account "([^"]+)" holds the contact "([^"]+)" with no job title$`, func(id, name string) error {
		b := w.account(id).book
		b.mu.Lock()
		defer b.mu.Unlock()
		c := b.byName(name)
		if c == nil || c.JobTitle != "" || len(b.writes) != 0 {
			return fmt.Errorf("contact %+v, writes %v", c, b.writes)
		}
		return nil
	})
}

func (w *contactsToolsWorld) account(id string) *contactsToolAccount {
	if acc, ok := w.accounts[id]; ok {
		return acc
	}
	acc := &contactsToolAccount{id: id, kind: contacts.KindGoogle, stamp: "aaaaaaaaaaaaaaaa", modelStamp: "aaaaaaaaaaaaaaaa", book: &toolBook{}}
	w.accounts[id] = acc
	w.order = append(w.order, id)
	return acc
}

func (w *contactsToolsWorld) addContacts(id string, table *godog.Table) error {
	b := w.account(id).book
	rows, err := tableRows(table)
	if err != nil {
		return err
	}
	split := func(s string) []string {
		var out []string
		for p := range strings.SplitSeq(s, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	for _, r := range rows {
		c := contacts.Contact{DisplayName: r["name"], Organization: r["organization"]}
		for _, e := range split(r["emails"]) {
			c.Emails = append(c.Emails, contacts.Email{Address: e, Label: contacts.LabelOther})
		}
		for _, p := range split(r["phones"]) {
			c.Phones = append(c.Phones, contacts.Phone{Number: p, Label: contacts.LabelMobile})
		}
		for _, g := range split(r["groups"]) {
			c.Groups = append(c.Groups, "grp-"+g)
			if !slices.ContainsFunc(b.groups, func(x contacts.Group) bool { return x.Name == g }) {
				b.groups = append(b.groups, contacts.Group{ID: "grp-" + g, Name: g})
			}
		}
		b.add(c)
	}
	return nil
}

// ref is the reference the model holds of a contact.
func (w *contactsToolsWorld) ref(name string) (string, error) {
	for _, id := range w.order {
		acc := w.accounts[id]
		acc.book.mu.Lock()
		c := acc.book.byName(name)
		acc.book.mu.Unlock()
		if c != nil {
			return contacts.Ref(acc.id, acc.modelStamp, c.ID), nil
		}
	}
	return "", fmt.Errorf("no contact %q", name)
}

func (w *contactsToolsWorld) deps() contacts.Deps {
	accounts := map[string]ports.AccountConfig{}
	for _, acc := range w.accounts {
		cfg := fmt.Sprintf(`{"mailAccount":%q,"address":"%s@example.test"}`, acc.id, acc.id)
		if acc.kind == contacts.KindMicrosoft {
			cfg = fmt.Sprintf(`{"mailAccount":%q,"address":"%s@example.test","clientId":"app"}`, acc.id, acc.id)
		}
		accounts[acc.id] = ports.AccountConfig{Kind: acc.kind, Stamp: acc.stamp, Config: json.RawMessage(cfg)}
	}
	settings := ports.Settings{Modules: map[string]ports.ModuleConfig{contacts.ID: {Accounts: accounts}}}
	open := func(acc contacts.Account) (contacts.ContactBook, error) {
		a, ok := w.accounts[acc.ID]
		if !ok {
			return nil, contacts.ErrUnknownAccount
		}
		return a.book, nil
	}
	return contacts.Deps{
		Settings: func() ports.Settings { return settings },
		Open:     map[string]func(contacts.Account) (contacts.ContactBook, error){contacts.KindGoogle: open, contacts.KindMicrosoft: open},
		OpenEditor: map[string]func(contacts.Account) (contacts.ContactEditor, error){contacts.KindGoogle: func(acc contacts.Account) (contacts.ContactEditor, error) {
			return w.accounts[acc.ID].book, nil
		}},
	}
}

// callWith calls tool with args, key set to value.
func (w *contactsToolsWorld) callWith(ctx context.Context, tool, args, key, value string) error {
	if args == "" {
		args = "{}"
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(args), &m); err != nil {
		return err
	}
	m[key] = value
	raw, _ := json.Marshal(m)
	return w.call(ctx, tool, string(raw))
}

// call runs one call of the model through the security core.
func (w *contactsToolsWorld) call(ctx context.Context, tool, args string) error {
	p, err := policy.WithDefaults(nil, contacts.DefaultRules...)
	if err != nil {
		return err
	}
	if p, err = p.WithContamination(ports.ContaminationSettings{Ignored: w.ignored}); err != nil {
		return err
	}
	core, err := command.NewCore(command.Deps{Policy: p, Approver: w.approver, Journal: &commandtest.Journal{Log: &commandtest.Log{}}})
	if err != nil {
		return err
	}
	for _, h := range contacts.Tools(w.deps()) {
		if h.Spec().Name != tool {
			continue
		}
		cmd, err := core.Wrap(h)
		if err != nil {
			return err
		}
		w.tool = tool
		w.res, err = cmd.Execute(ctx, command.Invocation{Conversation: "conv-contacts"}, json.RawMessage(args))
		return err
	}
	return fmt.Errorf("no tool %s", tool)
}

func (w *contactsToolsWorld) status(want command.Status) error {
	if w.res.Status != want {
		return fmt.Errorf("status %s, want %s (note %q)", w.res.Status, want, w.res.Note)
	}
	return nil
}

func (w *contactsToolsWorld) code(code, account string) error {
	if w.res.Error == nil || string(w.res.Error.Code) != code || (account != "" && w.res.Error.Params["account"] != account) {
		got := "none"
		if w.res.Error != nil {
			got = fmt.Sprintf("%s %v", w.res.Error.Code, w.res.Error.Params)
		}
		return fmt.Errorf("error %s, want %s %s (note %q)", got, code, account, w.res.Note)
	}
	return nil
}

func (w *contactsToolsWorld) noApproval() error {
	if n := len(w.approver.Requests()); n != 0 {
		return fmt.Errorf("%d approval(s) asked", n)
	}
	return nil
}

func (w *contactsToolsWorld) request(tool string) (ports.ApprovalRequest, error) {
	reqs := w.approver.Requests()
	if len(reqs) != 1 || reqs[0].Tool != tool {
		return ports.ApprovalRequest{}, fmt.Errorf("approvals %+v, want one for %s (status %s, note %q)", reqs, tool, w.res.Status, w.res.Note)
	}
	return reqs[0], nil
}

type contactsToolListing struct {
	Contacts []struct{ ID, Account, Name string }
	Groups   []struct{ ID, Account, Name string }
	Errors   []struct{ Account, Error string }
	Limits   any
}

func (w *contactsToolsWorld) listing() (contactsToolListing, error) {
	var out contactsToolListing
	if err := json.Unmarshal([]byte(w.res.Output.Text), &out); err != nil {
		return out, fmt.Errorf("output %q (status %s, note %q): %w", w.res.Output.Text, w.res.Status, w.res.Note, err)
	}
	return out, nil
}

// toolBook is one account's contacts in memory: a ContactBook and a
// ContactEditor. It lists and filters as every adapter does (Select). A
// write checks the version it is given, as If-Match.
type toolBook struct {
	mu     sync.Mutex
	down   bool
	groups []contacts.Group
	people []*contacts.Contact
	writes []string
	n      int
}

func (b *toolBook) add(c contacts.Contact) contacts.ContactID {
	b.n++
	c.ID = contacts.ContactID(fmt.Sprintf("p-%d", b.n))
	c.Version = "v1"
	b.people = append(b.people, &c)
	return c.ID
}

func (b *toolBook) byName(name string) *contacts.Contact {
	for _, c := range b.people {
		if contacts.Name(*c) == name {
			return c
		}
	}
	return nil
}

func (b *toolBook) Groups(context.Context) ([]contacts.Group, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.down {
		return nil, fmt.Errorf("%w: connection refused", contacts.ErrUnreachable)
	}
	return slices.Clone(b.groups), nil
}

func (b *toolBook) List(_ context.Context, q contacts.Query) (contacts.Page, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.down {
		return contacts.Page{}, fmt.Errorf("%w: connection refused", contacts.ErrUnreachable)
	}
	all := make([]contacts.Contact, 0, len(b.people))
	for _, c := range b.people {
		all = append(all, *c)
	}
	return contacts.Select(all, q, false), nil
}

func (b *toolBook) Get(_ context.Context, id contacts.ContactID) (contacts.Contact, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.people {
		if c.ID == id {
			return *c, nil
		}
	}
	return contacts.Contact{}, contacts.ErrContactNotFound
}

func (b *toolBook) Create(_ context.Context, d contacts.Draft) (contacts.ContactID, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	id := b.add(d.Contact())
	b.writes = append(b.writes, "create "+string(id))
	return id, nil
}

func (b *toolBook) Update(_ context.Context, id contacts.ContactID, p contacts.Patch, version string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.people {
		if c.ID != id {
			continue
		}
		if c.Version != version {
			return fmt.Errorf("%w: 412", contacts.ErrContactChanged)
		}
		*c = p.Apply(*c)
		c.Version = "v2"
		b.writes = append(b.writes, "update "+string(id)+" at "+version)
		return nil
	}
	return contacts.ErrContactNotFound
}
