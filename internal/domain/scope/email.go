package scope

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// EmailMeta is what the listing of a mailbox tells of a mail, before it is
// read: what the rules of an email source look at (ADR 0068).
type EmailMeta struct {
	// Folders are the mail's folders or labels, as the provider names
	// them.
	Folders []string
	// Sender is the address of its From header, in any case.
	Sender string
	// Date is its Date header.
	Date time.Time
}

// KeepsEmail tells whether the email source src keeps a mail of its
// account: one of the mail's folders is included (when the source
// includes folders), its sender is one of the included addresses or
// domains (when it includes senders), it is dated on or after the earliest
// since, in UTC; and none of its folders nor its sender is excluded.
// Exclusion wins over inclusion. A since keeps no mail with no date. The
// rules naming a contact or a group are resolved before (WithContacts):
// one left unresolved keeps no mail from it, excludes nothing.
func KeepsEmail(src ports.KnowledgeScopeSource, m EmailMeta) bool {
	sender := strings.ToLower(strings.TrimSpace(m.Sender))
	in := values(src.Include)
	ex := values(src.Exclude)
	switch {
	case len(in[ports.RuleFolder]) > 0 && !anyIn(m.Folders, in[ports.RuleFolder]),
		includesSenders(in) && !senderIn(sender, in[ports.RuleSender]),
		anyIn(m.Folders, ex[ports.RuleFolder]),
		senderIn(sender, ex[ports.RuleSender]):
		return false
	}
	if since, ok := earliest(in[ports.RuleSince]); ok && (m.Date.IsZero() || m.Date.Before(since)) {
		return false
	}
	return true
}

// EmailChunkMeta is the metadata the chunks of a mail of account carry:
// the folders under their compared form (Folder), the sender lowercase,
// its domain, the date in UTC.
func EmailChunkMeta(account string, m EmailMeta) ports.KnowledgeMeta {
	sender := strings.ToLower(strings.TrimSpace(m.Sender))
	out := ports.KnowledgeMeta{Account: account, Folders: folders(m.Folders), Sender: sender, SenderDomain: domainOf(sender)}
	if !m.Date.IsZero() {
		out.Date = m.Date.UTC()
	}
	return out
}

// ValidateAccounts checks the email sources a save adds or changes against
// the accounts the settings declare (knowledge.unknown_account): next is
// what is saved, saved what the file held. A source unchanged since the
// last save passes, even when its account is gone: removing an account
// never prevents saving a scope that still names it (ADR 0068 §
// Validation).
func ValidateAccounts(saved, next ports.KnowledgeSettings, accounts []string) error {
	var before []ports.KnowledgeScopeSource
	for _, s := range saved.Scopes {
		before = append(before, s.Sources...)
	}
	for _, s := range next.Scopes {
		for _, src := range s.Sources {
			if src.Kind != ports.KnowledgeEmail || slices.Contains(accounts, src.Ref) ||
				slices.ContainsFunc(before, func(b ports.KnowledgeScopeSource) bool { return SameSource(b, src) }) {
				continue
			}
			return coded(errcode.KnowledgeUnknownAccount, "account", src.Ref)
		}
	}
	return nil
}

// SameSource tells whether two sources are the same: kind, reference and
// rules, no rules and an empty rule list being the same.
func SameSource(a, b ports.KnowledgeScopeSource) bool {
	return a.Kind == b.Kind && a.Ref == b.Ref && slices.Equal(a.Include, b.Include) && slices.Equal(a.Exclude, b.Exclude)
}

// values are the values of rules, by dimension.
func values(rules []ports.KnowledgeRule) map[string][]string {
	out := map[string][]string{}
	for _, r := range rules {
		out[r.Dimension] = append(out[r.Dimension], r.Value)
	}
	return out
}

// anyIn tells whether one of the folders have is among the folders among.
func anyIn(have, among []string) bool {
	return slices.ContainsFunc(have, func(v string) bool {
		return slices.ContainsFunc(among, func(a string) bool { return Folder(a) == Folder(v) })
	})
}

// Folder is the name a mail folder is compared and stored under: INBOX,
// whose name IMAP makes case-insensitive, in capitals; any other name as
// it is.
func Folder(name string) string {
	if strings.EqualFold(name, "INBOX") {
		return "INBOX"
	}
	return name
}

// folders are names under their compared form (Folder).
func folders(names []string) []string {
	if names == nil {
		return nil
	}
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = Folder(n)
	}
	return out
}

// senderIn tells whether sender, lowercase, is one of the addresses or
// belongs to one of the domains ("@example.com") of values.
func senderIn(sender string, values []string) bool {
	if sender == "" {
		return false
	}
	domain := "@" + domainOf(sender)
	return slices.ContainsFunc(values, func(v string) bool {
		v = strings.ToLower(v)
		return v == sender || v == domain
	})
}

// earliest is the earliest date of since values (YYYY-MM-DD, start of the
// day in UTC): the values of one dimension are alternatives.
func earliest(dates []string) (time.Time, bool) {
	var out time.Time
	for _, d := range dates {
		t, err := time.Parse(time.DateOnly, d)
		if err == nil && (out.IsZero() || t.Before(out)) {
			out = t
		}
	}
	return out, !out.IsZero()
}

// domainOf is the domain of an address, "" when it has none.
func domainOf(address string) string {
	_, domain, ok := strings.Cut(address, "@")
	if !ok {
		return ""
	}
	return domain
}

// validSender tells whether v is an address (ana@example.com) or a domain
// (@example.com), in any case.
func validSender(v string) bool {
	local, domain, ok := strings.Cut(v, "@")
	if !ok || !validDomain(domain) {
		return false
	}
	if local == "" {
		return true // a domain
	}
	return !strings.ContainsFunc(local, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || r == '<' || r == '>' || r == ',' || r == ';'
	})
}

// validDomain tells whether d is dot-separated labels of letters, digits
// and inner hyphens.
func validDomain(d string) bool {
	if d == "" {
		return false
	}
	for _, label := range strings.Split(d, ".") {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") ||
			strings.ContainsFunc(label, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' }) {
			return false
		}
	}
	return true
}
