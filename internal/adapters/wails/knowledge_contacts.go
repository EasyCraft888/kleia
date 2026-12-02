package wails

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/ports"
)

// The contacts of the semantic search section (E28-6, ADR 0081): the
// contact sources of a scope, and the contacts and groups an email rule
// may name. Everything is read through contacts.Directory, outside the
// core, as the settings read the folders of an email account.

// MaxContactLookup bounds the contacts a lookup of the scope editor lists.
const MaxContactLookup = 20

// KnowledgeContactAccountView is a contacts account offered to a contact
// source: its id and its kind.
type KnowledgeContactAccountView struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

// KnowledgeContactPickView is a contact or a group an email rule may name:
// its kind ("contact" or "group"), its reference, its name, its account,
// and for a contact its email addresses.
type KnowledgeContactPickView struct {
	Kind      string   `json:"kind"`
	Ref       string   `json:"ref"`
	Name      string   `json:"name"`
	Account   string   `json:"account"`
	Addresses []string `json:"addresses"`
}

// Pick kinds.
const (
	pickContact = "contact"
	pickGroup   = "group"
)

// ContactAccounts lists the enabled contacts accounts, sorted by id; none
// when no contacts account is on.
func (service *KnowledgeService) ContactAccounts() ([]KnowledgeContactAccountView, error) {
	out := []KnowledgeContactAccountView{}
	if service.dependencies.Contacts == nil {
		return out, nil
	}
	all, err := service.dependencies.Contacts.Accounts()
	if errors.Is(err, contacts.ErrNoAccount) {
		return out, nil
	}
	if err != nil {
		return nil, fail(contactsCode("", err))
	}
	for _, account := range all {
		out = append(out, KnowledgeContactAccountView{ID: account.ID, Kind: account.Kind})
	}
	return out, nil
}

// ContactGroups lists the groups of a contacts account, read from its
// source, as picks. Its failures carry the contacts codes
// (contacts.auth_failed, contacts.unreachable…).
func (service *KnowledgeService) ContactGroups(ctx context.Context, account string) ([]KnowledgeContactPickView, error) {
	if service.dependencies.Contacts == nil {
		return nil, fail(errcode.New(errcode.ContactsNoAccount))
	}
	groups, err := service.dependencies.Contacts.Groups(ctx, account)
	if err != nil {
		return nil, fail(contactsCode(account, err))
	}
	out := make([]KnowledgeContactPickView, 0, len(groups))
	for _, group := range groups {
		out = append(out, groupPick(group))
	}
	return out, nil
}

// AddContactSource adds a contact source to the scope id (ADR 0081): the
// contacts of an account, with its group rules. The same source twice is
// added once.
func (service *KnowledgeService) AddContactSource(id string, source ports.KnowledgeScopeSource) error {
	return service.addSource(ports.KnowledgeContact, id, source)
}

// ReplaceContactSource replaces the contact source old of the scope id
// with next, in place (knowledge.source_not_found without old).
func (service *KnowledgeService) ReplaceContactSource(id string, old, next ports.KnowledgeScopeSource) error {
	return service.replaceSource(ports.KnowledgeContact, id, old, next)
}

// RemoveContactSource removes the contact source from the scope id;
// the next pass forgets its contacts unless another source keeps them.
func (service *KnowledgeService) RemoveContactSource(id string, source ports.KnowledgeScopeSource) error {
	return service.removeSource(ports.KnowledgeContact, id, source)
}

// ContactLookup lists the contacts whose name, address, phone or
// organization match text (contacts.MatchText), at most
// MaxContactLookup, then the groups whose name holds it, of every enabled
// account: what an email rule may name. An account that fails is left
// out; empty text lists nothing.
func (service *KnowledgeService) ContactLookup(ctx context.Context, text string) ([]KnowledgeContactPickView, error) {
	out := []KnowledgeContactPickView{}
	text = strings.TrimSpace(text)
	if service.dependencies.Contacts == nil || text == "" {
		return out, nil
	}
	listing, err := service.dependencies.Contacts.List(ctx, contacts.ListQuery{Text: text, Limit: MaxContactLookup, Groups: true})
	if errors.Is(err, contacts.ErrNoAccount) {
		return out, nil
	}
	if err != nil {
		return nil, fail(contactsCode("", err))
	}
	for _, listed := range listing.Contacts {
		out = append(out, contactPick(listed))
	}
	folded := contacts.Fold(text)
	for _, group := range listing.Groups {
		if strings.Contains(contacts.Fold(group.Name), folded) {
			out = append(out, groupPick(group))
		}
	}
	return out, nil
}

// The status of a contact label (E28-6): the rule's contact or group was
// read, no longer exists, or could not be read (offline, sign-in
// failed…); "" for a rule on another dimension.
const (
	LabelFound      = "found"
	LabelGone       = "gone"
	LabelUnreadable = "unreadable"
)

// contactLabelTimeout bounds each read of ContactLabels, so a source that
// does not answer leaves its rules unreadable instead of holding the editor.
const contactLabelTimeout = 5 * time.Second

// KnowledgeContactLabelView is what the scope editor shows of a rule
// naming a contact or a group: its name when found, and its status.
type KnowledgeContactLabelView struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// ContactLabels are the labels of the contacts and groups the rules name,
// in order. Only a reference that no longer resolves (account removed or
// replaced, contact or group deleted) is LabelGone; a read that fails or
// times out is LabelUnreadable, and its account is not asked again.
func (service *KnowledgeService) ContactLabels(ctx context.Context, rules []KnowledgeRuleView) []KnowledgeContactLabelView {
	out := make([]KnowledgeContactLabelView, len(rules))
	labels := labeler{directory: service.dependencies.Contacts, groups: map[string][]contacts.AccountGroup{}, failed: map[string]bool{}}
	for i, rule := range rules {
		switch rule.Dimension {
		case ports.RuleContact:
			out[i] = labels.contact(ctx, rule.Value)
		case ports.RuleContactGroup, ports.RuleGroup:
			out[i] = labels.group(ctx, rule.Value)
		}
	}
	return out
}

// labeler reads the labels of ContactLabels: the groups of an account
// once, and nothing more of an account that failed.
type labeler struct {
	directory *contacts.Directory
	groups    map[string][]contacts.AccountGroup
	failed    map[string]bool
}

func (labeler labeler) contact(ctx context.Context, reference string) KnowledgeContactLabelView {
	if labeler.directory == nil {
		return KnowledgeContactLabelView{Status: LabelUnreadable}
	}
	account, _, err := labeler.directory.Resolve(reference)
	if err != nil {
		return KnowledgeContactLabelView{Status: labelStatus(err)}
	}
	if labeler.failed[account.ID] {
		return KnowledgeContactLabelView{Status: LabelUnreadable}
	}
	bounded, cancel := context.WithTimeout(ctx, contactLabelTimeout)
	defer cancel()
	got, err := labeler.directory.Get(bounded, reference)
	if err != nil {
		status := labelStatus(err)
		if status == LabelUnreadable {
			labeler.failed[account.ID] = true
		}
		return KnowledgeContactLabelView{Status: status}
	}
	return KnowledgeContactLabelView{Name: contacts.Name(got.Contact), Status: LabelFound}
}

func (labeler labeler) group(ctx context.Context, reference string) KnowledgeContactLabelView {
	if labeler.directory == nil {
		return KnowledgeContactLabelView{Status: LabelUnreadable}
	}
	account, _, err := labeler.directory.ResolveGroup(reference)
	if err != nil {
		return KnowledgeContactLabelView{Status: labelStatus(err)}
	}
	if labeler.failed[account.ID] {
		return KnowledgeContactLabelView{Status: LabelUnreadable}
	}
	groups, ok := labeler.groups[account.ID]
	if !ok {
		bounded, cancel := context.WithTimeout(ctx, contactLabelTimeout)
		groups, err = labeler.directory.Groups(bounded, account.ID)
		cancel()
		if err != nil {
			labeler.failed[account.ID] = true
			return KnowledgeContactLabelView{Status: LabelUnreadable}
		}
		labeler.groups[account.ID] = groups
	}
	if index := slices.IndexFunc(groups, func(group contacts.AccountGroup) bool { return group.Ref() == reference }); index >= 0 {
		return KnowledgeContactLabelView{Name: groups[index].Name, Status: LabelFound}
	}
	return KnowledgeContactLabelView{Status: LabelGone}
}

// labelStatus is LabelGone for a reference that no longer resolves, and
// LabelUnreadable for any other failure.
func labelStatus(err error) string {
	for _, gone := range []error{contacts.ErrContactNotFound, contacts.ErrUnknownAccount, contacts.ErrNoAccount, contacts.ErrInvalidRef} {
		if errors.Is(err, gone) {
			return LabelGone
		}
	}
	return LabelUnreadable
}

func contactPick(listed contacts.Listed) KnowledgeContactPickView {
	view := KnowledgeContactPickView{Kind: pickContact, Ref: listed.Ref(), Name: contacts.Name(listed.Contact), Account: listed.Account, Addresses: []string{}}
	for _, email := range listed.Emails {
		view.Addresses = append(view.Addresses, email.Address)
	}
	return view
}

func groupPick(group contacts.AccountGroup) KnowledgeContactPickView {
	return KnowledgeContactPickView{Kind: pickGroup, Ref: group.Ref(), Name: group.Name, Account: group.Account, Addresses: []string{}}
}

// contactsCode is a failure of the contacts as its code.
func contactsCode(account string, err error) error {
	return contacts.AccountError{Account: account, Err: err}.Code() //nolint:wrapcheck // the code is the error
}
