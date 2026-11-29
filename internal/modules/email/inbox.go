package email

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// Deps are what the email use cases need. Openers are injected by the
// composition root: this package imports no adapter.
type Deps struct {
	// Settings returns the current settings; they are reread on every call.
	Settings func() ports.Settings
	// Open opens the mailbox of an account, by account kind (imap_smtp).
	Open map[string]func(Account) (Mailbox, error)
	// OpenSender opens the sending side of an account, by account kind.
	OpenSender map[string]func(Account) (Sender, error)
	// Check checks one side of an account for the connection test of the
	// settings, by account kind.
	Check map[string]CheckFunc
	// OpenSentFolder opens the Sent folder of an account's mailbox, by
	// account kind, with the fallback name used when the server marks no
	// mailbox \Sent (ADR 0024).
	OpenSentFolder map[string]func(acc Account, fallback string) (SentFolder, error)
	// Connect signs an account in from the settings, by account kind (ADR
	// 0028): it returns the identities the provider reports.
	Connect map[string]ConnectFunc
	// Available tells whether a kind can be used on this computer, by
	// account kind (a mail app, ADR 0029); a kind absent is available. It
	// never reaches the app.
	Available map[string]func() bool
	// Guard is the path guard of the files tools (files.Deps.Guard): the
	// allowed folders of the running call and the protected zones, through
	// which email.send reads its attachments (ADR 0085). Nil: a call with
	// attachments is refused.
	Guard func(context.Context) (*fsguard.Guard, error)
	// Downloaded reports whether a file came from the Internet, as the
	// files tools tell it (files.Deps.Downloaded): email.send marks such an
	// attachment downloaded in attachmentFiles, for the approval view only
	// (ADR 0085). Nil: no file is.
	Downloaded func(path string) bool
}

// KindAvailable is the availability of the kinds of d: whether the
// settings offer a kind for a new account. It never reaches an app.
func KindAvailable(d Deps) func(kind string) bool {
	return d.available
}

func (d Deps) available(kind string) bool {
	f := d.Available[kind]
	return f == nil || f()
}

// Errors of the use cases.
var (
	// ErrNoAccount: no enabled email account is configured.
	ErrNoAccount = errors.New("email: no email account is configured")
	// ErrUnknownAccount: the account named is not an enabled account.
	ErrUnknownAccount = errors.New("email: unknown account")
	// ErrInvalidRef: a message reference is not "<account>:<message id>".
	ErrInvalidRef = errors.New("email: invalid message reference")
)

// Ref is the reference of a message across accounts (ADR 0019):
// "<account>.<stamp>:<id>" for an account added from the settings, which
// carries a stamp, "<account>:<id>" for one written by hand.
func Ref(account, stamp string, id MessageID) string {
	if stamp != "" {
		account += "." + stamp
	}
	return account + ":" + string(id)
}

// ParseRef splits a reference on its first ":", then the part before it on
// its first ".": the message id is the provider's, opaque, and may hold
// both; it is never parsed here.
func ParseRef(ref string) (account, stamp string, id MessageID, err error) {
	head, rest, ok := strings.Cut(ref, ":")
	if !ok || head == "" || rest == "" {
		return "", "", "", ErrInvalidRef
	}
	account, stamp, stamped := strings.Cut(head, ".")
	if account == "" || (stamped && stamp == "") {
		return "", "", "", ErrInvalidRef
	}
	return account, stamp, MessageID(rest), nil
}

// InboxQuery selects the messages Inbox.List returns.
type InboxQuery struct {
	// Account narrows the listing to one account; empty means all of them.
	Account string
	// Mailbox is the folder; empty means the inbox.
	Mailbox string
	// Limit bounds the whole page, with the bounds of Query.Limit.
	Limit int
}

// Listed is a message as listed across accounts.
type Listed struct {
	Account string
	// Stamp is the account's stamp, part of the message's reference.
	Stamp string
	Summary
}

// Ref is the message's reference across accounts.
func (l Listed) Ref() string { return Ref(l.Account, l.Stamp, l.ID) }

// AccountError is the failure of one account during a listing.
type AccountError struct {
	Account string
	Err     error
}

// SearchLimit tells that an account's search scanned only its most recent
// matches, and that this window was full (LimitedSearch).
type SearchLimit struct {
	Account        string
	SearchedRecent int
}

// Page is a listing across accounts: the messages, newest first, the
// accounts that failed, and the accounts whose search was limited.
type Page struct {
	Messages []Listed
	Errors   []AccountError
	Limits   []SearchLimit
	asked    int // number of accounts asked
}

// AllFailed tells whether no account asked answered.
func (p Page) AllFailed() bool {
	return p.asked > 0 && len(p.Errors) == p.asked
}

// Inbox reads the mail of every enabled account.
type Inbox struct {
	deps Deps
}

// NewInbox creates the use case.
func NewInbox(d Deps) *Inbox {
	return &Inbox{deps: d}
}

// account is an enabled account, ready to open.
type account struct {
	id    string
	kind  string
	stamp string
	acc   Account // the mailbox
	smtp  Account // the sending side
	sent  sentCopy
}

// accounts resolves the enabled accounts from the current settings, sorted
// by id, through module.Resolve: an invalid account is left out.
func (in *Inbox) accounts() ([]account, error) {
	var settings ports.Settings
	if in.deps.Settings != nil {
		settings = in.deps.Settings()
	}
	st := module.Resolve([]module.Module{Module{}}, settings)[0]
	if !st.Enabled {
		return nil, ErrNoAccount
	}
	var out []account
	for _, a := range st.Accounts {
		if !a.Enabled() {
			continue
		}
		ends, err := decodeAccount(a.Kind, a.ID, a.Config)
		if err != nil {
			continue
		}
		out = append(out, account{id: a.ID, kind: a.Kind, stamp: a.Stamp, acc: ends.imap, smtp: ends.smtp, sent: ends.sent})
	}
	if len(out) == 0 {
		return nil, ErrNoAccount
	}
	return out, nil
}

// pick narrows the accounts to the one named, if any.
func pick(all []account, name string) ([]account, error) {
	if name == "" {
		return all, nil
	}
	ids := make([]string, 0, len(all))
	for _, a := range all {
		if a.id == name {
			return []account{a}, nil
		}
		ids = append(ids, a.id)
	}
	return nil, fmt.Errorf("%w %q; the accounts are: %s", ErrUnknownAccount, name, strings.Join(ids, ", "))
}

func (in *Inbox) open(a account) (Mailbox, error) {
	if !in.deps.available(a.kind) {
		return nil, ErrAppUnavailable
	}
	open := in.deps.Open[a.kind]
	if open == nil {
		return nil, fmt.Errorf("%w: no opener for the kind %s", ErrInvalidAccount, a.kind)
	}
	return open(a.acc)
}

// List lists the newest messages of the accounts: each is asked for at most
// the limit, the answers are merged newest first and cut to the limit. An
// account that fails is reported in the page, beside the others' messages.
func (in *Inbox) List(ctx context.Context, q InboxQuery) (Page, error) {
	return in.collect(q.Account, q.Limit, func(mb Mailbox, limit int) ([]Summary, int, error) {
		found, err := mb.List(ctx, Query{Mailbox: q.Mailbox, Limit: limit})
		return found, 0, err //nolint:wrapcheck // the port's errors, wrapped by the adapter
	})
}

// Search searches the accounts, merged like List. At least one criterion is
// required.
func (in *Inbox) Search(ctx context.Context, accountID string, q SearchQuery) (Page, error) {
	if q.Empty() {
		return Page{}, fmt.Errorf("%w: no criterion", ErrInvalidQuery)
	}
	return in.collect(accountID, q.Limit, func(mb Mailbox, limit int) ([]Summary, int, error) {
		own := q // one copy per account: the accounts are asked in parallel
		own.Limit = limit
		if l, ok := mb.(LimitedSearch); ok {
			return l.SearchLimited(ctx, own) //nolint:wrapcheck // the port's errors, wrapped by the adapter
		}
		found, err := mb.Search(ctx, own)
		return found, 0, err //nolint:wrapcheck // the port's errors, wrapped by the adapter
	})
}

// Get reads one message by its reference. A reference whose stamp is not
// the account's names an earlier account of the same id: it is an unknown
// account (ADR 0019). The reference of an attachment of the index reads
// its mail (a knowledge.search result opens its mail), here only.
func (in *Inbox) Get(ctx context.Context, ref string) (Message, error) {
	mail, _, _ := SplitAttachmentRef(ref)
	a, id, err := in.resolve(mail)
	if err != nil {
		return Message{}, err
	}
	mb, err := in.open(a)
	if err != nil {
		return Message{}, err
	}
	return mb.Get(ctx, id) //nolint:wrapcheck // the port's errors, wrapped by the adapter
}

// Headers reads what a reply needs of one message, by its reference, and
// the id of the account it is in; the stamp is checked as by Get.
func (in *Inbox) Headers(ctx context.Context, ref string) (Headers, string, error) {
	a, id, err := in.resolve(ref)
	if err != nil {
		return Headers{}, "", err
	}
	mb, err := in.open(a)
	if err != nil {
		return Headers{}, "", err
	}
	h, err := mb.Headers(ctx, id)
	if err != nil {
		return Headers{}, "", err //nolint:wrapcheck // the port's errors, wrapped by the adapter
	}
	return h, a.id, nil
}

// resolve is the enabled account a reference names, stamp checked, and the
// message's id in it. The reference of an attachment of the index names no
// message: an invalid message id.
func (in *Inbox) resolve(ref string) (account, MessageID, error) {
	if _, _, attachment := SplitAttachmentRef(ref); attachment {
		return account{}, "", fmt.Errorf("%w: the reference of an attachment", ErrInvalidMessageID)
	}
	name, stamp, id, err := ParseRef(ref)
	if err != nil {
		return account{}, "", err
	}
	all, err := in.accounts()
	if err != nil {
		return account{}, "", err
	}
	picked, err := pick(all, name)
	if err != nil {
		return account{}, "", err
	}
	if picked[0].stamp != stamp {
		return account{}, "", fmt.Errorf("%w %q: the reference is from an earlier account of that name", ErrUnknownAccount, name)
	}
	return picked[0], id, nil
}

type answer struct {
	account string
	stamp   string
	found   []Summary
	recent  int // the search reached only this many recent matches; 0: all
	err     error
}

func (in *Inbox) collect(name string, limit int, query func(Mailbox, int) ([]Summary, int, error)) (Page, error) {
	switch {
	case limit == 0:
		limit = DefaultLimit
	case limit < 0 || limit > MaxLimit:
		return Page{}, fmt.Errorf("%w: limit %d not in 1..%d", ErrInvalidQuery, limit, MaxLimit)
	}
	all, err := in.accounts()
	if err != nil {
		return Page{}, err
	}
	picked, err := pick(all, name)
	if err != nil {
		return Page{}, err
	}
	answers := make([]answer, len(picked))
	var wg sync.WaitGroup
	for i, a := range picked {
		wg.Go(func() {
			answers[i].account, answers[i].stamp = a.id, a.stamp
			mb, err := in.open(a)
			if err != nil {
				answers[i].err = err
				return
			}
			answers[i].found, answers[i].recent, answers[i].err = query(mb, limit)
		})
	}
	wg.Wait()
	return merge(answers, limit), nil
}

// merge puts the answers newest first, cut to the limit. Answers come in
// account order, so equal dates keep that order.
func merge(answers []answer, limit int) Page {
	page := Page{Messages: []Listed{}, asked: len(answers)}
	for _, a := range answers {
		if a.err != nil {
			page.Errors = append(page.Errors, AccountError{Account: a.account, Err: a.err})
			continue
		}
		for _, s := range a.found {
			page.Messages = append(page.Messages, Listed{Account: a.account, Stamp: a.stamp, Summary: s})
		}
		if a.recent > 0 {
			page.Limits = append(page.Limits, SearchLimit{Account: a.account, SearchedRecent: a.recent})
		}
	}
	slices.SortStableFunc(page.Messages, func(x, y Listed) int {
		return cmp.Compare(y.Date.UnixNano(), x.Date.UnixNano())
	})
	if len(page.Messages) > limit {
		page.Messages = page.Messages[:limit]
	}
	return page
}
