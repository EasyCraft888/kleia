package scope

import (
	"slices"
	"strings"
	"unicode"

	"github.com/easycraft/kleia/internal/ports"
)

// The contacts in the scopes (ADR 0081): a contact source keeps the
// contacts of an account, its rules on their groups; an email source may
// name a contact or a group, resolved to their addresses and applied as
// sender rules.

// refAccount is the account of a contact or group reference,
// "<account>[.<stamp>]:<id>" (ADR 0019), and whether the reference has that
// syntax: an account, an id, no space nor control character. The id is
// the source's, opaque, never parsed.
func refAccount(ref string) (string, bool) {
	head, id, ok := strings.Cut(ref, ":")
	if !ok || head == "" || id == "" || strings.ContainsFunc(ref, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return "", false
	}
	account, _, _ := strings.Cut(head, ".")
	return account, account != ""
}

// KeepsContact tells whether the contact source src keeps a contact in the
// groups named (their references): one of them is included, when the
// source includes groups, and none is excluded. Exclusion wins.
func KeepsContact(src ports.KnowledgeScopeSource, groups []string) bool {
	in := values(src.Include)[ports.RuleGroup]
	ex := values(src.Exclude)[ports.RuleGroup]
	return (len(in) == 0 || slices.ContainsFunc(groups, func(g string) bool { return slices.Contains(in, g) })) &&
		!slices.ContainsFunc(groups, func(g string) bool { return slices.Contains(ex, g) })
}

// ContactRule tells whether r names a contact or a group of contacts: a
// rule the core resolves to addresses before it applies it (WithContacts).
func ContactRule(r ports.KnowledgeRule) bool {
	return r.Dimension == ports.RuleContact || r.Dimension == ports.RuleContactGroup
}

// Addresses resolves a rule naming a contact or a group: the addresses it
// stands for, lowercase, and false when its reference no longer resolves
// (the contact deleted, the account off).
type Addresses func(r ports.KnowledgeRule) (addresses []string, ok bool)

// ContactAddress tells whether a, lowercase and trimmed, is an address a
// rule naming a contact or a group may stand for: a valid sender address
// with a local part, never a domain. A contact's addresses are third-party
// data (a shared CardDAV book, a .vcf): "@gmail.com" would otherwise widen
// the rule to a whole domain.
func ContactAddress(a string) bool {
	local, _, _ := strings.Cut(a, "@")
	return local != "" && validSender(a)
}

// WithContacts is the email source src with each rule naming a contact or
// a group replaced by sender rules on its valid addresses
// (ContactAddress; resolve), and the rules that did not resolve. An
// include that resolves to no valid address keeps no mail from it (the
// other senders it includes stay): it stays in the source, which tells
// the sender rules match nothing from it (KeepsEmail, Filter). An exclude
// that does not resolve excludes nothing. Any other source is returned as
// it is.
func WithContacts(src ports.KnowledgeScopeSource, resolve Addresses) (ports.KnowledgeScopeSource, []ports.KnowledgeRule) {
	if src.Kind != ports.KnowledgeEmail || !slices.ContainsFunc(src.Include, ContactRule) && !slices.ContainsFunc(src.Exclude, ContactRule) {
		return src, nil
	}
	var missing []ports.KnowledgeRule
	rewrite := func(rules []ports.KnowledgeRule, include bool) []ports.KnowledgeRule {
		out := make([]ports.KnowledgeRule, 0, len(rules))
		for _, r := range rules {
			if !ContactRule(r) {
				out = append(out, r)
				continue
			}
			addresses, ok := resolve(r)
			if !ok && !slices.Contains(missing, r) {
				missing = append(missing, r)
			}
			kept := 0
			for _, a := range addresses {
				if a = strings.ToLower(strings.TrimSpace(a)); ContactAddress(a) {
					out = append(out, ports.KnowledgeRule{Dimension: ports.RuleSender, Value: a})
					kept++
				}
			}
			if include && kept == 0 {
				out = append(out, r) // includes senders, none of them known
			}
		}
		return out
	}
	src.Include = rewrite(src.Include, true)
	src.Exclude = rewrite(src.Exclude, false)
	return src, missing
}

// includesSenders tells whether the includes of an email source, by
// dimension, restrict its senders: sender rules, or rules naming a contact
// or a group, left when they stand for no address (WithContacts) or not
// resolved yet. Those match no sender; only the sender rules do.
func includesSenders(include map[string][]string) bool {
	return len(include[ports.RuleSender])+len(include[ports.RuleContact])+len(include[ports.RuleContactGroup]) > 0
}
