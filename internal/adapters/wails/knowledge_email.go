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
func (s *KnowledgeService) EmailAccounts() ([]KnowledgeEmailAccountView, error) {
	accounts := s.deps.Store.Current().Modules[email.ID].Accounts
	out := make([]KnowledgeEmailAccountView, 0, len(accounts))
	for id, a := range accounts {
		v := KnowledgeEmailAccountView{ID: id, Kind: a.Kind, Indexable: email.IndexingSupported(a.Kind)}
		if !v.Indexable {
			v.Reason = string(errcode.EmailIndexingUnsupported)
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// EmailFolders lists the folders of the account named, read from its
// server, for the choice of an email source's folders. Its failures carry
// the email codes (email.auth_failed, email.indexing_unsupported…).
func (s *KnowledgeService) EmailFolders(ctx context.Context, account string) ([]string, error) {
	if s.deps.Folders == nil {
		return nil, fail(errcode.New(errcode.EmailIndexingUnsupported, "account", account))
	}
	folders, err := s.deps.Folders(ctx, account)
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
func (s *KnowledgeService) ReplaceEmailSource(id string, old, next ports.KnowledgeScopeSource) error {
	return s.replaceSource(ports.KnowledgeEmail, id, old, next)
}

// RemoveEmailSource removes the email source src from the scope id
// (knowledge.source_not_found when the scope has none such); the next
// pass, which the save starts at once, forgets its mail unless another
// source keeps it.
func (s *KnowledgeService) RemoveEmailSource(id string, src ports.KnowledgeScopeSource) error {
	return s.removeSource(ports.KnowledgeEmail, id, src)
}

// replaceSource replaces the source old of the kind in the scope id with
// next, in place (knowledge.source_not_found when the scope has no old).
func (s *KnowledgeService) replaceSource(kind, id string, old, next ports.KnowledgeScopeSource) error {
	if old.Kind != kind || next.Kind != kind {
		return fail(errcode.New(errcode.KnowledgeInvalidSourceRef, "kind", next.Kind, "ref", next.Ref))
	}
	return s.editScope(id, func(sc *ports.KnowledgeScope) error {
		i := slices.IndexFunc(sc.Sources, func(o ports.KnowledgeScopeSource) bool { return scope.SameSource(o, old) })
		if i < 0 {
			return errcode.New(errcode.KnowledgeSourceNotFound, "kind", old.Kind, "ref", old.Ref)
		}
		sc.Sources[i] = next
		for j, o := range sc.Sources {
			if j != i && scope.SameSource(o, next) {
				sc.Sources = slices.Delete(sc.Sources, i, i+1) // already there: once
				break
			}
		}
		return nil
	})
}

// removeSource removes the source src of the kind from the scope id
// (knowledge.source_not_found when the scope has none such).
func (s *KnowledgeService) removeSource(kind, id string, src ports.KnowledgeScopeSource) error {
	return s.editScope(id, func(sc *ports.KnowledgeScope) error {
		i := slices.IndexFunc(sc.Sources, func(o ports.KnowledgeScopeSource) bool {
			return src.Kind == kind && scope.SameSource(o, src)
		})
		if i < 0 {
			return errcode.New(errcode.KnowledgeSourceNotFound, "kind", src.Kind, "ref", src.Ref)
		}
		sc.Sources = slices.Delete(sc.Sources, i, i+1)
		return nil
	})
}

// addSource adds the source src of the kind to the scope id, once
// (scope.SameSource).
func (s *KnowledgeService) addSource(kind, id string, src ports.KnowledgeScopeSource) error {
	if src.Kind != kind {
		return fail(errcode.New(errcode.KnowledgeInvalidSourceRef, "kind", src.Kind, "ref", src.Ref))
	}
	return s.editScope(id, func(sc *ports.KnowledgeScope) error {
		if !slices.ContainsFunc(sc.Sources, func(o ports.KnowledgeScopeSource) bool { return scope.SameSource(o, src) }) {
			sc.Sources = append(sc.Sources, src)
		}
		return nil
	})
}

// emailViews are the email sources of a scope.
func emailViews(sc ports.KnowledgeScope) []KnowledgeEmailSourceView {
	return accountSourceViews(sc, ports.KnowledgeEmail)
}

// accountSourceViews are the sources of a kind whose reference is an
// account (email, contact) of a scope.
func accountSourceViews(sc ports.KnowledgeScope, kind string) []KnowledgeEmailSourceView {
	out := []KnowledgeEmailSourceView{}
	for _, src := range sc.Sources {
		if src.Kind == kind {
			out = append(out, KnowledgeEmailSourceView{Account: src.Ref, Include: ruleViews(src.Include), Exclude: ruleViews(src.Exclude)})
		}
	}
	return out
}

func ruleViews(rules []ports.KnowledgeRule) []KnowledgeRuleView {
	out := make([]KnowledgeRuleView, 0, len(rules))
	for _, r := range rules {
		out = append(out, KnowledgeRuleView{Dimension: r.Dimension, Value: r.Value})
	}
	return out
}
