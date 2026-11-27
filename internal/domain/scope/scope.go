// Package scope is the model of the named search scopes (ADR 0064): the
// validation of the scopes of the settings, the files the indexer walks for
// them, and the filter a search of a scope applies to the index.
//
// A chunk is indexed once, whatever the number of scopes that include its
// source: a scope is a filter at search time. Only the user edits scopes;
// the model never reads them.
package scope

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// The default scope a configuration written before scopes is read into.
const (
	DefaultID   = "default"
	DefaultName = "Default"
)

// Default returns the default scope holding the files and folders paths,
// as file sources: the scope a configuration written before scopes (one
// knowledge.sources list) is read as.
func Default(paths []string) ports.KnowledgeScope {
	s := ports.KnowledgeScope{ID: DefaultID, Name: DefaultName}
	for _, p := range paths {
		s.Sources = append(s.Sources, ports.KnowledgeScopeSource{Kind: ports.KnowledgeFile, Ref: p})
	}
	return s
}

// dimensions are the rule dimensions each kind accepts (ADR 0064), to
// include and to exclude on.
var dimensions = map[string]struct{ include, exclude []string }{
	ports.KnowledgeFile: {exclude: []string{ports.RulePath}},
	ports.KnowledgeNote: {include: []string{ports.RuleFolder}, exclude: []string{ports.RuleFolder}},
	ports.KnowledgeEmail: {
		include: []string{ports.RuleFolder, ports.RuleSince, ports.RuleSender, ports.RuleContact, ports.RuleContactGroup},
		exclude: []string{ports.RuleFolder, ports.RuleSender, ports.RuleContact, ports.RuleContactGroup},
	},
	ports.KnowledgeContact:      {include: []string{ports.RuleGroup}, exclude: []string{ports.RuleGroup}},
	ports.KnowledgeEvent:        {include: []string{ports.RuleFolder, ports.RuleSince}, exclude: []string{ports.RuleFolder}},
	ports.KnowledgeConversation: {include: []string{ports.RuleSince}},
	ports.KnowledgeMemory:       {},
}

// Accepts tells whether a source of kind accepts rules on dimension, to
// include (or, with exclude, to exclude).
func Accepts(kind, dimension string, exclude bool) bool {
	d := dimensions[kind]
	if exclude {
		return slices.Contains(d.exclude, dimension)
	}
	return slices.Contains(d.include, dimension)
}

// referenced are the kinds whose source names a reference: a path for a
// file, an account for an email, a contact or an event. The others
// (Kleia's notes, conversations, memory) have one source each, with no
// reference.
var referenced = []string{ports.KnowledgeFile, ports.KnowledgeEmail, ports.KnowledgeContact, ports.KnowledgeEvent}

// Validate checks the scopes of k and returns the first problem as an
// error code (knowledge.*), nil when they are valid: unique non-empty ids,
// non-empty names, a default scope among them, known kinds, references
// and rules each kind accepts, with values of the right syntax (a path
// inside its source, a YYYY-MM-DD date, an address or an @domain, a
// contact or group reference, a group of the contact source's own
// account). It
// never checks that an email account exists: see ValidateAccounts.
func Validate(k ports.KnowledgeSettings) error {
	ids := map[string]bool{}
	for _, s := range k.Scopes {
		switch {
		case strings.TrimSpace(s.ID) == "" || ids[s.ID]:
			return coded(errcode.KnowledgeInvalidScope, "id", s.ID)
		case strings.TrimSpace(s.Name) == "":
			return coded(errcode.KnowledgeInvalidScopeName, "id", s.ID)
		}
		ids[s.ID] = true
		for _, src := range s.Sources {
			if err := validSource(src); err != nil {
				return err
			}
		}
	}
	if !ids[k.DefaultScope] {
		return coded(errcode.KnowledgeDefaultScopeMissing, "id", k.DefaultScope)
	}
	return nil
}

func validSource(src ports.KnowledgeScopeSource) error {
	if !ports.KnownKnowledgeKind(src.Kind) {
		return coded(errcode.KnowledgeUnknownKind, "kind", src.Kind)
	}
	switch {
	case src.Kind == ports.KnowledgeFile && !absolute(src.Ref):
		return coded(errcode.KnowledgeInvalidSource, "path", src.Ref)
	case slices.Contains(referenced, src.Kind) && strings.TrimSpace(src.Ref) == "",
		!slices.Contains(referenced, src.Kind) && src.Ref != "":
		return coded(errcode.KnowledgeInvalidSourceRef, "kind", src.Kind, "ref", src.Ref)
	}
	for _, r := range src.Include {
		if err := validRule(src, r, false); err != nil {
			return err
		}
	}
	for _, r := range src.Exclude {
		if err := validRule(src, r, true); err != nil {
			return err
		}
	}
	return nil
}

func validRule(src ports.KnowledgeScopeSource, r ports.KnowledgeRule, exclude bool) error {
	if !Accepts(src.Kind, r.Dimension, exclude) {
		return coded(errcode.KnowledgeInvalidRule, "kind", src.Kind, "dimension", r.Dimension)
	}
	ok := strings.TrimSpace(r.Value) != ""
	switch r.Dimension {
	case ports.RulePath:
		ok = absolute(r.Value) && within(filepath.Clean(r.Value), src.Ref) && filepath.Clean(r.Value) != filepath.Clean(src.Ref)
	case ports.RuleSince:
		_, err := time.Parse(time.DateOnly, r.Value)
		ok = err == nil
	case ports.RuleSender:
		ok = validSender(r.Value)
	case ports.RuleContact, ports.RuleContactGroup:
		_, ok = refAccount(r.Value)
	case ports.RuleGroup:
		account, valid := refAccount(r.Value)
		ok = valid && account == src.Ref
	}
	if !ok {
		return coded(errcode.KnowledgeInvalidRuleValue, "dimension", r.Dimension, "value", r.Value)
	}
	return nil
}

func absolute(p string) bool { return strings.TrimSpace(p) != "" && filepath.IsAbs(p) }

// within tells whether path is root or inside it.
func within(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// Find returns the scope id of k, and whether there is one.
func Find(k ports.KnowledgeSettings, id string) (ports.KnowledgeScope, bool) {
	i := slices.IndexFunc(k.Scopes, func(s ports.KnowledgeScope) bool { return s.ID == id })
	if i < 0 {
		return ports.KnowledgeScope{}, false
	}
	return k.Scopes[i], true
}

// Active is the default scope: the one a search runs in when its
// conversation chose none (ForConversation), until projects (E30) bring
// their own. With no default scope (an invalid configuration), it is an
// empty scope: nothing is found.
func Active(k ports.KnowledgeSettings) ports.KnowledgeScope {
	s, _ := Find(k, k.DefaultScope)
	return s
}

// ForConversation is the scope a search of a conversation runs in: the
// scope id its settings chose, while it exists; otherwise the default scope
// (Active). missing tells that the chosen scope no longer exists (deleted
// since), so the default applies instead.
func ForConversation(k ports.KnowledgeSettings, id string) (s ports.KnowledgeScope, missing bool) {
	if id == "" {
		return Active(k), false
	}
	if s, ok := Find(k, id); ok {
		return s, false
	}
	return Active(k), true
}

// FileSource is a file or folder the indexer walks, minus the files and
// folders excluded from it.
type FileSource struct {
	Root    string
	Exclude []string
}

// Excludes tells whether path is excluded from the source.
func (f FileSource) Excludes(path string) bool {
	return slices.ContainsFunc(f.Exclude, func(e string) bool { return within(path, e) })
}

// Keeps tells whether path is in the source and not excluded from it.
func (f FileSource) Keeps(path string) bool { return within(path, f.Root) && !f.Excludes(path) }

// FileSources are the file sources of every scope, in order: what the
// indexer walks. A file kept by one of them is indexed, once, whatever the
// number of scopes that include it.
func FileSources(k ports.KnowledgeSettings) []FileSource {
	var out []FileSource
	for _, s := range k.Scopes {
		out = append(out, Files(s)...)
	}
	return out
}

// Includes tells whether a scope of k includes the kind: the indexer reads
// a kind with no reference (Kleia's notes, conversations, memory) only
// while one does.
func Includes(k ports.KnowledgeSettings, kind string) bool {
	return slices.ContainsFunc(k.Scopes, func(s ports.KnowledgeScope) bool {
		return slices.ContainsFunc(s.Sources, func(src ports.KnowledgeScopeSource) bool { return src.Kind == kind })
	})
}

// Files are the file sources of one scope.
func Files(s ports.KnowledgeScope) []FileSource {
	var out []FileSource
	for _, src := range s.Sources {
		if src.Kind != ports.KnowledgeFile {
			continue
		}
		f := FileSource{Root: filepath.Clean(src.Ref)}
		for _, r := range src.Exclude {
			if r.Dimension == ports.RulePath {
				f.Exclude = append(f.Exclude, filepath.Clean(r.Value))
			}
		}
		out = append(out, f)
	}
	return out
}

// coded is a failure of the validation: the code and its parameters are
// the error, nothing wraps them.
func coded(code errcode.Code, params ...string) error {
	return errcode.New(code, params...) //nolint:wrapcheck // the code is the error
}
