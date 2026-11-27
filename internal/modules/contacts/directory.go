package contacts

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
)

// Bounds of the tools (ADR 0081, § Limits).
const (
	// MaxList is the most contacts contacts.list returns.
	MaxList = 200
	// MaxSearch is the most contacts contacts.search returns.
	MaxSearch = 50
	// LookupTimeout bounds the one read a write makes before its approval
	// (ADR 0081, § Tools and preparation).
	LookupTimeout = 15 * time.Second
)

// Errors of the use cases and the tools (E28-5).
var (
	// ErrNoAccount: no contacts account is turned on.
	ErrNoAccount = errors.New("contacts: no contacts are turned on")
	// ErrAccountRequired: several writable accounts are turned on and a
	// creation names none.
	ErrAccountRequired = errors.New("contacts: name the account")
	// ErrInvalidQuery: a limit, a group, a field or an account the use
	// cases refuse; its text, the module's own, says why.
	ErrInvalidQuery = errors.New("contacts: invalid request")
)

// Code is the code an error of the port, of the connect step or of the
// use cases gives the interface, naming the account it concerns
// (ErrorCode, plus contacts.no_account and contacts.account_required). It
// returns nil for an error without a contacts code.
func Code(account string, err error) *errcode.Error {
	switch {
	case errors.Is(err, ErrNoAccount):
		return errcode.Wrap(errcode.ContactsNoAccount, err)
	case errors.Is(err, ErrAccountRequired):
		return errcode.Wrap(errcode.ContactsAccountRequired, err)
	}
	return ErrorCode(account, err)
}

// Listed is a contact as read across accounts.
type Listed struct {
	Account string
	// Stamp is the account's stamp, part of the contact's reference.
	Stamp string
	Contact
}

// Ref is the contact's reference across accounts (Ref).
func (l Listed) Ref() string { return Ref(l.Account, l.Stamp, l.ID) }

// GroupRefs are the references of the contact's groups.
func (l Listed) GroupRefs() []string {
	out := make([]string, 0, len(l.Groups))
	for _, g := range l.Groups {
		out = append(out, GroupRef(l.Account, l.Stamp, g))
	}
	return out
}

// AccountGroup is one group of an account.
type AccountGroup struct {
	Account, Stamp string
	Group
}

// Ref is the group's reference across accounts (GroupRef).
func (g AccountGroup) Ref() string { return GroupRef(g.Account, g.Stamp, g.ID) }

// AccountError is the failure of one account during a read.
type AccountError struct {
	Account string
	Err     error
}

// Code is the failure's code, naming the account: a contacts code, else
// a deadline (unreachable), a cancellation or an internal error.
func (e AccountError) Code() *errcode.Error {
	if coded := Code(e.Account, e.Err); coded != nil {
		return coded
	}
	switch {
	case errors.Is(e.Err, context.DeadlineExceeded):
		return errcode.Wrap(errcode.ContactsUnreachable, e.Err, "account", e.Account)
	case errors.Is(e.Err, context.Canceled):
		return errcode.Wrap(errcode.Cancelled, e.Err)
	}
	return errcode.Wrap(errcode.Internal, e.Err)
}

// ListQuery selects the contacts Directory.List returns.
type ListQuery struct {
	// Account narrows the read to this account; empty reads every enabled
	// one.
	Account string
	// Group narrows the read to the contacts of this group, by its
	// reference (GroupRef): its account only.
	Group string
	// Text keeps the contacts MatchText matches; empty keeps them all.
	Text string
	// Limit bounds the contacts in all; 0 is none (each account still
	// reads at most MaxRead).
	Limit int
	// Groups also reads the groups of each account asked.
	Groups bool
}

// Listing is a read across accounts: the contacts sorted by name, the
// groups of the accounts that answered (when asked), and the accounts that
// failed.
type Listing struct {
	Contacts []Listed
	// Groups are the groups of the accounts read, in account order.
	Groups []AccountGroup
	Errors []AccountError
	// Truncated: more contacts matched than Limit, or an account read
	// MaxRead contacts.
	Truncated bool
	Limit     int
	asked     int // number of accounts asked
}

// AllFailed tells whether no account asked answered.
func (l Listing) AllFailed() bool { return l.asked > 0 && len(l.Errors) == l.asked }

// Directory reads the contacts of every enabled contacts account (ADR
// 0081): the tools, the contacts panel and the resolver of the scope
// rules naming a contact or a group use it. It goes through the factories
// of Deps only, whatever the kind.
type Directory struct {
	d Deps
}

// NewDirectory creates the use case on d.
func NewDirectory(d Deps) *Directory { return &Directory{d: d} }

// Accounts are the enabled accounts of the settings, sorted by id;
// ErrNoAccount when there is none.
func (x *Directory) Accounts() ([]Account, error) {
	if x.d.Settings == nil {
		return nil, ErrNoAccount
	}
	all := Accounts(x.d.Settings())
	if len(all) == 0 {
		return nil, ErrNoAccount
	}
	return all, nil
}

// Account is the enabled account named.
func (x *Directory) Account(name string) (Account, error) {
	all, err := x.Accounts()
	if err != nil {
		return Account{}, err
	}
	ids := make([]string, 0, len(all))
	for _, acc := range all {
		if acc.ID == name {
			return acc, nil
		}
		ids = append(ids, acc.ID)
	}
	return Account{}, fmt.Errorf("%w %q; the accounts are: %s", ErrUnknownAccount, name, strings.Join(ids, ", "))
}

// Resolve is the enabled account a contact reference names, its stamp
// checked (ADR 0019), and the contact's id in it.
func (x *Directory) Resolve(ref string) (Account, ContactID, error) {
	name, stamp, id, err := ParseRef(ref)
	if err != nil {
		return Account{}, "", err
	}
	acc, err := x.stamped(name, stamp)
	return acc, id, err
}

// ResolveGroup is the enabled account a group reference names, its stamp
// checked, and the group's id in it.
func (x *Directory) ResolveGroup(ref string) (Account, string, error) {
	name, stamp, group, err := ParseGroupRef(ref)
	if err != nil {
		return Account{}, "", err
	}
	acc, err := x.stamped(name, stamp)
	return acc, group, err
}

func (x *Directory) stamped(name, stamp string) (Account, error) {
	acc, err := x.Account(name)
	if err != nil {
		return Account{}, err
	}
	if acc.Stamp != stamp {
		return Account{}, fmt.Errorf("%w %q: the reference is from an earlier account of that name", ErrUnknownAccount, name)
	}
	return acc, nil
}

// Writable tells whether the kind of acc has a writing side, without
// opening it: what a write checks before its approval.
func (x *Directory) Writable(acc Account) bool { return x.d.OpenEditor[acc.Kind] != nil }

// Get reads one contact by its reference.
func (x *Directory) Get(ctx context.Context, ref string) (Listed, error) {
	acc, id, err := x.Resolve(ref)
	if err != nil {
		return Listed{}, err
	}
	book, err := x.d.OpenBook(acc)
	if err != nil {
		return Listed{}, err
	}
	c, err := book.Get(ctx, id)
	if err != nil {
		return Listed{}, err //nolint:wrapcheck // the port's errors, wrapped by the adapter
	}
	return Listed{Account: acc.ID, Stamp: acc.Stamp, Contact: c}, nil
}

// Groups reads the groups of one account.
func (x *Directory) Groups(ctx context.Context, account string) ([]AccountGroup, error) {
	acc, err := x.Account(account)
	if err != nil {
		return nil, err
	}
	book, err := x.d.OpenBook(acc)
	if err != nil {
		return nil, err
	}
	groups, err := book.Groups(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the port's errors
	}
	out := make([]AccountGroup, 0, len(groups))
	for _, g := range groups {
		out = append(out, AccountGroup{Account: acc.ID, Stamp: acc.Stamp, Group: g})
	}
	return out, nil
}

// List reads the contacts q selects across the enabled accounts, in
// parallel, each through its ContactBook (which filters with MatchText).
// The answers are merged by name (Fold of Name, then the account and the
// id) and cut to the limit. An account that fails is reported in the
// listing, beside the others' contacts.
func (x *Directory) List(ctx context.Context, q ListQuery) (Listing, error) {
	if q.Limit < 0 {
		return Listing{}, fmt.Errorf("%w: limit %d is negative", ErrInvalidQuery, q.Limit)
	}
	picked, group, err := x.pick(q)
	if err != nil {
		return Listing{}, err
	}
	answers := make([]listAnswer, len(picked))
	var wg sync.WaitGroup
	for i, acc := range picked {
		wg.Go(func() {
			answers[i] = x.read(ctx, acc, Query{Group: group, Text: q.Text, Limit: q.Limit}, q.Groups)
		})
	}
	wg.Wait()
	out := Listing{Contacts: []Listed{}, Limit: q.Limit, asked: len(picked)}
	for _, ans := range answers {
		if ans.err != nil {
			out.Errors = append(out.Errors, AccountError{Account: ans.account.ID, Err: ans.err})
			continue
		}
		out.Groups = append(out.Groups, ans.groups...)
		out.Contacts = append(out.Contacts, ans.contacts...)
		out.Truncated = out.Truncated || ans.truncated
	}
	slices.SortStableFunc(out.Contacts, func(a, b Listed) int {
		return cmp.Or(
			strings.Compare(Fold(Name(a.Contact)), Fold(Name(b.Contact))),
			strings.Compare(a.Account, b.Account),
			strings.Compare(string(a.ID), string(b.ID)),
		)
	})
	if q.Limit > 0 && len(out.Contacts) > q.Limit {
		out.Contacts, out.Truncated = out.Contacts[:q.Limit], true
	}
	return out, nil
}

// pick is the accounts q asks, and the group id to list in them.
func (x *Directory) pick(q ListQuery) ([]Account, string, error) {
	if q.Group != "" {
		acc, group, err := x.ResolveGroup(q.Group)
		if err != nil {
			return nil, "", err
		}
		if q.Account != "" && q.Account != acc.ID {
			return nil, "", fmt.Errorf("%w: the group %q is not in the account %s", ErrInvalidQuery, q.Group, q.Account)
		}
		return []Account{acc}, group, nil
	}
	if q.Account != "" {
		acc, err := x.Account(q.Account)
		if err != nil {
			return nil, "", err
		}
		return []Account{acc}, "", nil
	}
	all, err := x.Accounts()
	return all, "", err
}

type listAnswer struct {
	account   Account
	contacts  []Listed
	groups    []AccountGroup
	truncated bool
	err       error
}

func (x *Directory) read(ctx context.Context, acc Account, q Query, groups bool) listAnswer {
	ans := listAnswer{account: acc}
	book, err := x.d.OpenBook(acc)
	if err != nil {
		ans.err = err
		return ans
	}
	if groups {
		gs, err := book.Groups(ctx)
		if err != nil {
			ans.err = err
			return ans
		}
		for _, g := range gs {
			ans.groups = append(ans.groups, AccountGroup{Account: acc.ID, Stamp: acc.Stamp, Group: g})
		}
	}
	page, err := book.List(ctx, q)
	if err != nil {
		ans.err = err
		return ans
	}
	for _, c := range page.Contacts {
		ans.contacts = append(ans.contacts, Listed{Account: acc.ID, Stamp: acc.Stamp, Contact: c})
	}
	ans.truncated = page.Truncated
	return ans
}

// Addresses are the valid email addresses of the contact ref names,
// normalized (NormalizeAddress), each once, in the contact's order: what a scope rule
// naming a contact stands for (ADR 0081, § Indexing and scope rules).
func (x *Directory) Addresses(ctx context.Context, ref string) ([]string, error) {
	l, err := x.Get(ctx, ref)
	if err != nil {
		return nil, err
	}
	return addressesOf(nil, l.Contact), nil
}

// GroupAddresses are the email addresses of every contact of the group
// ref names, normalized, each once: what a scope rule naming a group
// stands for. The account reads at most MaxRead contacts; truncated tells
// some were left out.
func (x *Directory) GroupAddresses(ctx context.Context, ref string) (addresses []string, truncated bool, err error) {
	listing, err := x.List(ctx, ListQuery{Group: ref})
	if err != nil {
		return nil, false, err
	}
	if len(listing.Errors) > 0 {
		return nil, false, listing.Errors[0].Err
	}
	var out []string
	for _, l := range listing.Contacts {
		out = addressesOf(out, l.Contact)
	}
	return out, listing.Truncated, nil
}

// addressesOf appends to out the addresses of c not in it yet, normalized:
// only valid addresses with a local part (scope.ContactAddress), so that a
// card's "@gmail.com" never stands for a whole domain.
func addressesOf(out []string, c Contact) []string {
	for _, e := range c.Emails {
		if a := NormalizeAddress(e.Address); scope.ContactAddress(a) && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}
