package wails

import (
	"context"
	"slices"
	"sort"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
)

// The email sources of the semantic search section (E24-7, ADR 0068): the
// accounts that can be indexed, the folders of one, and the sources of a
// scope.

// KnowledgeEmailAccountView is an email account of the settings, offered
// to an email source: its id (the account name of ADR 0019), its kind,
// and the code of the reason its mail cannot be indexed yet ("" when it
// can).
type KnowledgeEmailAccountView struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Indexable bool   `json:"indexable"`
	Reason    string `json:"reason"`
}

// KnowledgeRuleView is a rule of a source: a dimension and its value.
type KnowledgeRuleView struct {
	Dimension string `json:"dimension"`
	Value     string `json:"value"`
}

// KnowledgeEmailSourceView is an email source of a scope: the mail of an
// account, with its rules.
type KnowledgeEmailSourceView struct {
	Account string              `json:"account"`
	Include []KnowledgeRuleView `json:"include"`
	Exclude []KnowledgeRuleView `json:"exclude"`
}

// EmailAccounts lists the email accounts of the settings, by id, each
// with whether its mail can be indexed (email.IndexingSupported, decided
// by its kind alone: no mailbox is opened) or the reason code
// (email.indexing_unsupported).
func (service *KnowledgeService) EmailAccounts() ([]KnowledgeEmailAccountView, error) {
	accounts := service.dependencies.Store.Current().Modules[email.ID].Accounts
	out := make([]KnowledgeEmailAccountView, 0, len(accounts))
	for id, account := range accounts {
		view := KnowledgeEmailAccountView{ID: id, Kind: account.Kind, Indexable: email.IndexingSupported(account.Kind)}
		if !view.Indexable {
			view.Reason = string(errcode.EmailIndexingUnsupported)
		}
		out = append(out, view)
	}
	sort.Slice(out, func(first, second int) bool { return out[first].ID < out[second].ID })
	return out, nil
}

// EmailFolders lists the folders of the account named, read from its
// server, for the choice of an email source's folders. Its failures carry
// the email codes (email.auth_failed, email.indexing_unsupported…).
func (service *KnowledgeService) EmailFolders(ctx context.Context, account string) ([]string, error) {
	if service.dependencies.Folders == nil {
		return nil, fail(errcode.New(errcode.EmailIndexingUnsupported, "account", account))
	}
	folders, err := service.dependencies.Folders(ctx, account)
	if err != nil {
		return nil, fail(err)
	}
	if folders == nil {
		folders = []string{}
	}
	return folders, nil
}

// ReplaceEmailSource replaces the email source old of the scope id with
// next, in place: the edit of a source in the settings. A scope without
// old is knowledge.source_not_found; next is checked as AddEmailSource
// checks a new one.
func (service *KnowledgeService) ReplaceEmailSource(id string, old, next ports.KnowledgeScopeSource) error {
	return service.replaceSource(ports.KnowledgeEmail, id, old, next)
}

// RemoveEmailSource removes the email source from the scope id
// (knowledge.source_not_found when the scope has none such); the next
// pass, which the save starts at once, forgets its mail unless another
// source keeps it.
func (service *KnowledgeService) RemoveEmailSource(id string, source ports.KnowledgeScopeSource) error {
	return service.removeSource(ports.KnowledgeEmail, id, source)
}

// replaceSource replaces the source old of the kind in the scope id with
// next, in place (knowledge.source_not_found when the scope has no old).
func (service *KnowledgeService) replaceSource(kind, id string, old, next ports.KnowledgeScopeSource) error {
	if old.Kind != kind || next.Kind != kind {
		return fail(errcode.New(errcode.KnowledgeInvalidSourceRef, "kind", next.Kind, "ref", next.Ref))
	}
	return service.editScope(id, func(knowledgeScope *ports.KnowledgeScope) error {
		i := slices.IndexFunc(knowledgeScope.Sources, func(source ports.KnowledgeScopeSource) bool { return scope.SameSource(source, old) })
		if i < 0 {
			return errcode.New(errcode.KnowledgeSourceNotFound, "kind", old.Kind, "ref", old.Ref)
		}
		knowledgeScope.Sources[i] = next
		for index, source := range knowledgeScope.Sources {
			if index != i && scope.SameSource(source, next) {
				knowledgeScope.Sources = slices.Delete(knowledgeScope.Sources, i, i+1) // already there: once
				break
			}
		}
		return nil
	})
}

// removeSource removes the source removed, of the kind, from the scope id
// (knowledge.source_not_found when the scope has none such).
func (service *KnowledgeService) removeSource(kind, id string, removed ports.KnowledgeScopeSource) error {
	return service.editScope(id, func(knowledgeScope *ports.KnowledgeScope) error {
		i := slices.IndexFunc(knowledgeScope.Sources, func(source ports.KnowledgeScopeSource) bool {
			return removed.Kind == kind && scope.SameSource(source, removed)
		})
		if i < 0 {
			return errcode.New(errcode.KnowledgeSourceNotFound, "kind", removed.Kind, "ref", removed.Ref)
		}
		knowledgeScope.Sources = slices.Delete(knowledgeScope.Sources, i, i+1)
		return nil
	})
}

// addSource adds the source added, of the kind, to the scope id, once
// (scope.SameSource).
func (service *KnowledgeService) addSource(kind, id string, added ports.KnowledgeScopeSource) error {
	if added.Kind != kind {
		return fail(errcode.New(errcode.KnowledgeInvalidSourceRef, "kind", added.Kind, "ref", added.Ref))
	}
	return service.editScope(id, func(knowledgeScope *ports.KnowledgeScope) error {
		if !slices.ContainsFunc(knowledgeScope.Sources, func(source ports.KnowledgeScopeSource) bool { return scope.SameSource(source, added) }) {
			knowledgeScope.Sources = append(knowledgeScope.Sources, added)
		}
		return nil
	})
}

// emailViews are the email sources of a scope.
func emailViews(knowledgeScope ports.KnowledgeScope) []KnowledgeEmailSourceView {
	return accountSourceViews(knowledgeScope, ports.KnowledgeEmail)
}

// accountSourceViews are the sources of a kind whose reference is an
// account (email, contact) of a scope.
func accountSourceViews(knowledgeScope ports.KnowledgeScope, kind string) []KnowledgeEmailSourceView {
	out := []KnowledgeEmailSourceView{}
	for _, source := range knowledgeScope.Sources {
		if source.Kind == kind {
			out = append(out, KnowledgeEmailSourceView{Account: source.Ref, Include: ruleViews(source.Include), Exclude: ruleViews(source.Exclude)})
		}
	}
	return out
}

func ruleViews(rules []ports.KnowledgeRule) []KnowledgeRuleView {
	out := make([]KnowledgeRuleView, 0, len(rules))
	for _, rule := range rules {
		out = append(out, KnowledgeRuleView{Dimension: rule.Dimension, Value: rule.Value})
	}
	return out
}
